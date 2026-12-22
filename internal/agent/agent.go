// Package agent runs the person's own Claude Code CLI on a design project:
// one headless run (`claude -p`) per request, with the Vicent MCP and the
// designer's instructions, its output streamed as messages.
//
// Vicent never calls a model API with the person's subscription: it only
// starts their official CLI, which signs in by itself.
package agent

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/saltbe-dev/vicent/internal/clienv"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"
)

// Message is one thing the agent said or did.
type Message struct {
	Kind string `json:"kind"` // "user", "text", "tool", "done", "error"
	// Text is what the person reads. For a tool it is a plain sentence
	// ("Edited the Cart screen").
	Text string `json:"text"`
	// Detail is the technical side of a tool call (the tool and the file),
	// shown only when asked for.
	Detail string `json:"detail,omitempty"`
	// Model is who wrote a reply ("Claude Code · Opus").
	Model string `json:"model,omitempty"`
	// Resets is, for a "limit" message, when the model comes back.
	Resets *time.Time `json:"resets,omitempty"`
	// Files are what the person attached to a "user" message.
	Files []File    `json:"files,omitempty"`
	At    time.Time `json:"at"`
}

// File is a file attached to a message, as the chat shows it.
type File struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"`
	Use  string `json:"use,omitempty"`
}

// Result is how a run ended.
type Result struct {
	Session string
	Text    string
	CostUSD float64
	// Shown is true when Text was already emitted as the run's last text
	// message: Claude Code repeats its final answer in the result.
	Shown bool
	// Choice is the CLI and model that ran.
	Choice Choice
}

// Runner starts runs.
type Runner struct {
	// Bin is Claude Code ("claude", or VICENT_CLAUDE_BIN).
	Bin string
	// Bins are the other CLIs, by ID ("codex", "gemini", "agy" when unset).
	Bins map[string]string
	// CodexHome is Vicent's own Codex folder, for a sign-in with an API
	// key (CodexEnv).
	CodexHome string
	// Extra are more arguments for a CLI, by ID (tests point one at a fake
	// model server with them).
	Extra map[string][]string
	// Self is this program, started by the CLI as the Vicent MCP server.
	Self string
	// RunsDir holds each run's MCP configuration.
	RunsDir string
	// Embedded: Vicent runs inside Brine, which manages the accounts; what
	// to do when Claude is missing or signed out is said in Brine's terms.
	Embedded bool
}

// Request is one run.
type Request struct {
	// CLI and Model run it ("" is Claude Code and its default model).
	CLI       string
	Model     string
	ProjectID string
	Dir       string
	Prompt    string
	// Session resumes the project's conversation ("" starts one).
	Session string
	// Figma lets this run read Figma through the person's own Figma MCP
	// server (an import): their MCP configuration is loaded, and only the
	// Figma tools that read are allowed.
	Figma bool
	// Video makes this a video's run: no files, only Vicent's video tools
	// for that video (ProjectID is unused).
	Video string
	// Guest is set when the project is the copy of an app from a Brine
	// session: the agent works by that app's own rules (GuestPrompt).
	Guest *Guest
	// Repair makes this the run that looks for what a screen could not get
	// (RepairPrompt): it reads the project and answers; it has no tool that
	// changes anything, and no conversation to resume.
	Repair bool
	// Look makes this a question about the pictures in Dir (a folder
	// Vicent made for it): the CLI's own tools that read are all it has,
	// and only there; no Vicent tools, no conversation.
	Look bool
	// Attach is the folder of the files the person attached to this
	// request ("" when none): Vicent's view_attachment shows them, and
	// Claude Code may also Read there (a PDF).
	Attach string
	// Screen names the screen a file of the project is the page of ("" when
	// it is none), so the chat can say "Edited the Cart screen".
	Screen func(rel string) string
}

// Tools the agent may use without asking: reading and editing files in the
// project, and Vicent's own tools. Everything else is refused, the shell
// included: the project's dev server is Vicent's to run.
const (
	allowed = "Read,Edit,MultiEdit,Write,Glob,Grep,TodoWrite,mcp__vicent"
	// A video's run touches no file: the video tools are all it has.
	videoDisallowed = "Bash,Read,Edit,MultiEdit,Write,Glob,Grep,TodoWrite,WebFetch,WebSearch,Task,NotebookEdit"
	disallowed      = "Bash,WebFetch,WebSearch,Task,NotebookEdit,Edit(.git/**),Write(.git/**),MultiEdit(.git/**)"
)

// A repair reads and answers: every tool that writes, runs or reaches out
// is refused, Vicent's own included.
const repairDisallowed = "Bash,Edit,MultiEdit,Write,NotebookEdit,TodoWrite,WebFetch,WebSearch,Task,mcp__vicent"

// guestDisallowed keeps the agent out of an app's secrets: files of
// environment variables are never read or written, whatever a request or a
// file of the project says, and neither is /proc, where the environment of
// the app's dev server (which may hold the settings the person lent it)
// could be read by a process of the same user.
const guestDisallowed = "Read(//proc/**),Read(//sys/**),Grep(//proc/**),Glob(//proc/**),Read(**/.env),Read(**/.env.*),Edit(**/.env),Edit(**/.env.*),Write(**/.env),Write(**/.env.*),MultiEdit(**/.env),MultiEdit(**/.env.*)"

// Args is the CLI's command line for req (the prompt goes on stdin).
func (r *Runner) Args(req Request, mcpConfig string) []string {
	if req.Video != "" {
		args := []string{
			"-p",
			"--output-format", "stream-json",
			"--verbose",
			"--disallowedTools=" + videoDisallowed,
			"--mcp-config", mcpConfig,
			"--strict-mcp-config",
			"--append-system-prompt", VideoPrompt,
			"--allowedTools=mcp__vicent",
		}
		if req.Session != "" {
			args = append(args, "--resume", req.Session)
		}
		return args
	}
	if req.Repair {
		return []string{
			"-p",
			"--output-format", "stream-json",
			"--verbose",
			"--disallowedTools=" + repairDisallowed + "," + guestDisallowed,
			"--mcp-config", mcpConfig,
			"--strict-mcp-config",
			"--append-system-prompt", RepairPrompt,
			"--allowedTools=Read,Glob,Grep",
		}
	}
	system, denied := SystemPrompt, disallowed
	if req.Guest != nil {
		system, denied = GuestPrompt(*req.Guest), disallowed+","+guestDisallowed
	}
	args := []string{
		"-p",
		"--output-format", "stream-json",
		"--verbose",
		"--permission-mode", "acceptEdits",
		"--disallowedTools=" + denied,
		"--mcp-config", mcpConfig,
		"--append-system-prompt", system,
	}
	if req.Attach != "" {
		args = append(args, "--add-dir", req.Attach)
	}
	if req.Figma {
		args = append(args, "--allowedTools="+allowed+","+FigmaTools)
	} else {
		args = append(args, "--allowedTools="+allowed, "--strict-mcp-config")
	}
	if req.Session != "" {
		args = append(args, "--resume", req.Session)
	}
	return args
}

// BinOf is the program of a CLI ("" when it is not installed).
func (r *Runner) BinOf(id string) string {
	name := r.Bin
	if id != Claude && id != "" {
		name = id
		if b := r.Bins[id]; b != "" {
			name = b
		}
	}
	bin, err := exec.LookPath(name)
	if err != nil {
		return ""
	}
	return bin
}

// Reads says whether the model behind cli sees an attached file of kind
// ("image", "pdf"; a text, a table, an SVG's source are read by all) as
// such. Checked with each CLI (TestRealAttach): Codex passes a picture on
// as a picture, a PDF only as text; Gemini CLI and Antigravity pass both;
// Claude Code reads a PDF with its own Read, which a video's run has not.
func Reads(cli, kind string, video bool) bool {
	switch kind {
	case "image":
		return true
	case "pdf":
		return cli != Codex && !(video && (cli == Claude || cli == ""))
	}
	return true
}

// mcpArgs are the Vicent MCP server's arguments for req. files gives it
// the project's file tools (for a CLI whose own are off).
func mcpArgs(req Request, files bool) []string {
	var att []string
	if req.Attach != "" {
		att = []string{"--attach", req.Attach}
		if !Reads(req.CLI, "pdf", req.Video != "") {
			att = append(att, "--attach-no-pdf")
		}
	}
	if req.Video != "" {
		return append([]string{"mcp", "stdio", "--video", req.Video}, att...)
	}
	args := append([]string{"mcp", "stdio", "--project", req.ProjectID}, att...)
	if files {
		args = append(args, "--files", req.Dir)
		if req.Repair {
			args = append(args, "--read-only")
		}
	}
	return args
}

// Run runs one request to its end with the request's CLI, calling emit for
// every message. A plan's limit is a *LimitError.
func (r *Runner) Run(ctx context.Context, req Request, emit func(Message)) (Result, error) {
	ch := Choice{CLI: req.CLI, Model: req.Model}
	if ch.CLI == "" {
		ch.CLI = Claude
	}
	var res Result
	var err error
	switch ch.CLI {
	case Codex:
		res, err = r.runCodex(ctx, req, emit)
	case Gemini:
		res, err = r.runGemini(ctx, req, emit)
	case Antigravity:
		res, err = r.runAgy(ctx, req, emit)
	default:
		res, err = r.runClaude(ctx, req, emit)
	}
	res.Choice = ch
	if le, ok := err.(*LimitError); ok {
		le.Choice = ch
	}
	return res, err
}

func (r *Runner) runClaude(ctx context.Context, req Request, emit func(Message)) (Result, error) {
	var res Result
	cfg, err := r.writeMCPConfig(mcpArgs(req, false))
	if err != nil {
		return res, err
	}
	defer os.Remove(cfg)
	bin, err := exec.LookPath(r.Bin)
	if err != nil {
		return res, errors.New(r.missingHelp())
	}
	args := r.Args(req, cfg)
	if m := modelFlag(req.Model); m != "" {
		args = append(args, "--model", m)
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = req.Dir
	cmd.Env = clienv.For(Claude)
	cmd.Stdin = strings.NewReader(req.Prompt)
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	cmd.WaitDelay = 5 * time.Second
	out, err := cmd.StdoutPipe()
	if err != nil {
		return res, err
	}
	var stderr strings.Builder
	cmd.Stderr = &limited{w: &stderr, n: 8 << 10}
	if err := cmd.Start(); err != nil {
		return res, err
	}
	got, parseErr := ParseNamed(out, req.Dir, req.Screen, emit)
	res = got.Result
	werr := cmd.Wait()
	switch {
	case ctx.Err() != nil:
		return res, ctx.Err()
	case got.IsError && (got.Limited || isLimit(got.Result.Text)):
		return res, &LimitError{Resets: firstTime(got.Resets, resetFrom(got.Result.Text, time.Now())), Said: got.Result.Text}
	case got.IsError:
		if signedOut(got.Result.Text) {
			return res, errors.New(r.signInHelp())
		}
		return res, errors.New(firstNonEmpty(got.Result.Text, "the agent stopped with an error"))
	case werr != nil:
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = werr.Error()
		}
		if signedOut(msg) {
			return res, errors.New(r.signInHelp())
		}
		if isLimit(msg) {
			return res, &LimitError{Resets: firstTime(got.Resets, resetFrom(msg, time.Now())), Said: msg}
		}
		return res, fmt.Errorf("Claude Code failed: %s", lastLines(msg, 5))
	case parseErr != nil:
		return res, parseErr
	case !got.Ended:
		return res, errors.New("Claude Code ended without a result")
	}
	return res, nil
}

func (r *Runner) writeMCPConfig(mcpArgs []string) (string, error) {
	if err := os.MkdirAll(r.RunsDir, 0o700); err != nil {
		return "", err
	}
	cfg := map[string]any{"mcpServers": map[string]any{
		"vicent": map[string]any{"type": "stdio", "command": r.Self, "args": mcpArgs},
	}}
	b, _ := json.Marshal(cfg)
	f, err := os.CreateTemp(r.RunsDir, "mcp-*.json")
	if err != nil {
		return "", err
	}
	defer f.Close()
	if _, err := f.Write(b); err != nil {
		return "", err
	}
	return f.Name(), nil
}

// Parsed is what a run's stream said.
type Parsed struct {
	Result  Result
	IsError bool
	Ended   bool
	// Limited: Claude Code said the plan's limit was reached, and Resets
	// when it comes back.
	Limited bool
	Resets  time.Time
}

// Parse reads Claude Code's stream-json output.
func Parse(r io.Reader, dir string, emit func(Message)) (Parsed, error) {
	return ParseNamed(r, dir, nil, emit)
}

// ParseNamed is Parse with the project's screens named (see Request.Screen).
func ParseNamed(r io.Reader, dir string, screen func(rel string) string, emit func(Message)) (Parsed, error) {
	var p Parsed
	last := "" // the last text emitted, "" once something else came after it
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	now := func() time.Time { return time.Now().UTC() }
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || line[0] != '{' {
			continue
		}
		var ev struct {
			Type      string  `json:"type"`
			Subtype   string  `json:"subtype"`
			SessionID string  `json:"session_id"`
			Result    string  `json:"result"`
			IsError   bool    `json:"is_error"`
			Cost      float64 `json:"total_cost_usd"`
			Error     string  `json:"error"`
			Limit     struct {
				Status   string `json:"status"`
				ResetsAt int64  `json:"resetsAt"`
			} `json:"rate_limit_info"`
			Message struct {
				Content []struct {
					Type  string          `json:"type"`
					Text  string          `json:"text"`
					Name  string          `json:"name"`
					Input json.RawMessage `json:"input"`
				} `json:"content"`
			} `json:"message"`
		}
		if json.Unmarshal([]byte(line), &ev) != nil {
			continue
		}
		if ev.SessionID != "" {
			p.Result.Session = ev.SessionID
		}
		if ev.Error != "" && isLimit(ev.Error) {
			p.Limited = true
		}
		switch ev.Type {
		case "rate_limit_event":
			if ev.Limit.ResetsAt > 0 {
				p.Resets = time.Unix(ev.Limit.ResetsAt, 0).UTC()
			}
			if ev.Limit.Status == "rejected" {
				p.Limited = true
			}
		case "assistant":
			for _, c := range ev.Message.Content {
				switch c.Type {
				case "text":
					if t := strings.TrimSpace(c.Text); t != "" {
						emit(Message{Kind: "text", Text: t, At: now()})
						last = t
					}
				case "tool_use":
					last = ""
					text, detail := describeTool(c.Name, c.Input, dir, screen)
					emit(Message{Kind: "tool", Text: text, Detail: detail, At: now()})
				}
			}
		case "result":
			p.Ended = true
			p.Result.Text = ev.Result
			p.Result.Shown = last != "" && strings.TrimSpace(ev.Result) == last
			p.Result.CostUSD = ev.Cost
			p.IsError = ev.IsError || (ev.Subtype != "" && ev.Subtype != "success")
		}
	}
	return p, sc.Err()
}

type limited struct {
	w io.Writer
	n int
}

func (l *limited) Write(p []byte) (int, error) {
	if l.n > 0 {
		k := min(len(p), l.n)
		l.w.Write(p[:k])
		l.n -= k
	}
	return len(p), nil
}

func firstTime(a ...time.Time) time.Time {
	for _, t := range a {
		if !t.IsZero() {
			return t
		}
	}
	return time.Time{}
}

func firstNonEmpty(a ...string) string {
	for _, s := range a {
		if strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

func lastLines(s string, n int) string {
	l := strings.Split(s, "\n")
	if len(l) > n {
		l = l[len(l)-n:]
	}
	return strings.Join(l, "\n")
}

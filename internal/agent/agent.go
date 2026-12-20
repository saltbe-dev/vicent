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
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Message is one thing the agent said or did.
type Message struct {
	Kind string    `json:"kind"` // "user", "text", "tool", "done", "error"
	Text string    `json:"text"`
	At   time.Time `json:"at"`
}

// Result is how a run ended.
type Result struct {
	Session string
	Text    string
	CostUSD float64
	// Shown is true when Text was already emitted as the run's last text
	// message: Claude Code repeats its final answer in the result.
	Shown bool
}

// Runner starts runs.
type Runner struct {
	// Bin is the CLI ("claude", or VICENT_CLAUDE_BIN).
	Bin string
	// Self is this program, started by the CLI as the Vicent MCP server.
	Self string
	// RunsDir holds each run's MCP configuration.
	RunsDir string
}

// Request is one run.
type Request struct {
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
	args := []string{
		"-p",
		"--output-format", "stream-json",
		"--verbose",
		"--permission-mode", "acceptEdits",
		"--disallowedTools=" + disallowed,
		"--mcp-config", mcpConfig,
		"--append-system-prompt", SystemPrompt,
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

// Run runs one request to its end, calling emit for every message.
func (r *Runner) Run(ctx context.Context, req Request, emit func(Message)) (Result, error) {
	var res Result
	mcpArgs := []string{"mcp", "stdio", "--project", req.ProjectID}
	if req.Video != "" {
		mcpArgs = []string{"mcp", "stdio", "--video", req.Video}
	}
	cfg, err := r.writeMCPConfig(mcpArgs)
	if err != nil {
		return res, err
	}
	defer os.Remove(cfg)
	bin, err := exec.LookPath(r.Bin)
	if err != nil {
		return res, fmt.Errorf("Claude Code was not found (%s): install it and sign in, then try again", r.Bin)
	}
	cmd := exec.CommandContext(ctx, bin, r.Args(req, cfg)...)
	cmd.Dir = req.Dir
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
	got, parseErr := Parse(out, req.Dir, emit)
	res = got.Result
	werr := cmd.Wait()
	switch {
	case ctx.Err() != nil:
		return res, ctx.Err()
	case got.IsError:
		return res, errors.New(firstNonEmpty(got.Result.Text, "the agent stopped with an error"))
	case werr != nil:
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = werr.Error()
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
}

// Parse reads Claude Code's stream-json output.
func Parse(r io.Reader, dir string, emit func(Message)) (Parsed, error) {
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
			Message   struct {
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
		switch ev.Type {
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
					emit(Message{Kind: "tool", Text: describeTool(c.Name, c.Input, dir), At: now()})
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

// describeTool is one short line about a tool call.
func describeTool(name string, input json.RawMessage, dir string) string {
	var in map[string]any
	_ = json.Unmarshal(input, &in)
	str := func(k string) string {
		s, _ := in[k].(string)
		return s
	}
	rel := func(p string) string {
		if p == "" {
			return ""
		}
		if r, err := filepath.Rel(dir, p); err == nil && !strings.HasPrefix(r, "..") {
			return filepath.ToSlash(r)
		}
		return filepath.Base(p)
	}
	switch name {
	case "Read":
		return "Read " + rel(str("file_path"))
	case "Edit", "MultiEdit":
		return "Edited " + rel(str("file_path"))
	case "Write":
		return "Wrote " + rel(str("file_path"))
	case "Glob", "Grep":
		return name + " " + str("pattern")
	}
	if t, ok := strings.CutPrefix(name, "mcp__vicent__"); ok {
		if id := str("id"); id != "" {
			return t + " " + id
		}
		return t
	}
	return name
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

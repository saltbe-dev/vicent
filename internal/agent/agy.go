package agent

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Antigravity's CLI, headless: turns on stdin as stream-json events, its
// output as stream-json. The Vicent MCP server is in the folder of
// Vicent's the run starts in (.agents/mcp_config.json), allowed by a rule
// given for the run only; headless, every other tool that needs a
// permission (its shell, its writes) is refused. When a plan's limit is
// reached it retries without a word: the 429 is only in its log, which
// Vicent watches.

// agyDir is the folder a run of req starts in, with its MCP server.
func (r *Runner) agyDir(req Request) (string, error) {
	name := req.ProjectID
	if req.Video != "" {
		name = "video-" + req.Video
	}
	dir := filepath.Join(r.RunsDir, "agy", filepath.Base("/"+name))
	if req.Look {
		return req.Dir, nil // its own reading, in the pictures' folder; nothing else
	}
	if err := os.MkdirAll(filepath.Join(dir, ".agents"), 0o700); err != nil {
		return "", err
	}
	cfg := map[string]any{"mcpServers": map[string]any{"vicent": map[string]any{"command": r.Self, "args": mcpArgs(req, true)}}}
	b, _ := json.MarshalIndent(cfg, "", "  ")
	return dir, os.WriteFile(filepath.Join(dir, ".agents", "mcp_config.json"), b, 0o600)
}

// AgyArgs is the command line for req; log is its log file.
func AgyArgs(req Request, log string) []string {
	args := []string{"--input-format", "stream-json", "--output-format", "stream-json",
		"--settings", `{"permissions":{"allow":["mcp(vicent/*)"]}}`,
		"--log-file", log, "--disable-slash-commands"}
	if m := modelFlag(req.Model); m != "" {
		args = append(args, "--model", m)
	}
	if req.Session != "" {
		args = append(args, "--conversation", req.Session)
	}
	return args
}

// agyTurn is one turn, as Antigravity reads it on stdin.
func agyTurn(text string) string {
	b, _ := json.Marshal(map[string]any{"event": "user", "message": map[string]any{"role": "user", "content": text}})
	return string(b) + "\n"
}

// agyLimited is the line of its log that says the plan's limit was
// reached, or "".
func agyLimited(log []byte) string {
	for _, line := range strings.Split(string(log), "\n") {
		if agy429.MatchString(line) {
			return strings.TrimSpace(line)
		}
	}
	return ""
}

var agy429 = regexp.MustCompile(`(?i)resource_exhausted|\b(status|code|http|error)\W{0,3}429\b|\b429 too many`)

// AgyLimitWatch is how often the log is read.
var AgyLimitWatch = 2 * time.Second

func (r *Runner) runAgy(ctx context.Context, req Request, emit func(Message)) (Result, error) {
	var res Result
	if err := notHere(req, Antigravity); err != nil {
		return res, err
	}
	bin := r.BinOf(Antigravity)
	if bin == "" {
		return res, errors.New(missingHelpFor(Antigravity, r.Embedded))
	}
	dir, err := r.agyDir(req)
	if err != nil {
		return res, err
	}
	log := filepath.Join(dir, "run.log")
	_ = os.Remove(log)
	defer os.Remove(log)
	run, stop := context.WithCancel(ctx)
	defer stop()
	limited := ""
	watched := make(chan struct{})
	go func() {
		defer close(watched)
		t := time.NewTicker(AgyLimitWatch)
		defer t.Stop()
		var at int64
		for {
			select {
			case <-run.Done():
				return
			case <-t.C:
			}
			f, err := os.Open(log)
			if err != nil {
				continue
			}
			_, _ = f.Seek(at, io.SeekStart)
			b, _ := io.ReadAll(io.LimitReader(f, 4<<20))
			f.Close()
			at += int64(len(b))
			if l := agyLimited(b); l != "" {
				limited = l
				stop()
				return
			}
		}
	}()
	failed, done := "", false
	var said strings.Builder
	now := func() time.Time { return time.Now().UTC() }
	bin, args := agyCommand(bin, append(AgyArgs(req, log), r.Extra[Antigravity]...), r.Embedded, exec.LookPath)
	p := &proc{bin: bin, dir: dir, args: args, stdin: agyTurn(firstTurn(req)), cli: Antigravity}
	p.each = func(line string) {
		var ev struct {
			Event        string `json:"event"`
			Conversation string `json:"conversation_id"`
			Step         struct {
				Conversation string `json:"conversation_id"`
				State        string `json:"state"`
				Type         string `json:"step_type"`
				Text         string `json:"text_delta"`
				Tool         struct {
					Name       string          `json:"name"`
					Parameters json.RawMessage `json:"parameters"`
				} `json:"tool_info"`
			} `json:"step_update"`
			Result struct {
				Conversation string `json:"conversation_id"`
				Status       string `json:"status"`
				Response     string `json:"response"`
				Error        string `json:"error"`
			} `json:"result"`
			Error string `json:"error"`
		}
		if json.Unmarshal([]byte(line), &ev) != nil {
			return
		}
		res.Session = firstNonEmpty(ev.Result.Conversation, ev.Step.Conversation, ev.Conversation, res.Session)
		switch ev.Event {
		case "step_update":
			s := ev.Step
			switch {
			case s.Type == "agent_response":
				// The answer comes in pieces, the last with DONE.
				said.WriteString(s.Text)
				if s.State != "DONE" {
					break
				}
				if t := strings.TrimSpace(said.String()); t != "" {
					emit(Message{Kind: "text", Text: t, At: now()})
					res.Text, res.Shown = t, true
				}
				said.Reset()
			case s.Type == "tool" && s.State == "DONE" && s.Tool.Name == "call_mcp_tool":
				var call struct {
					Server string          `json:"ServerName"`
					Tool   string          `json:"ToolName"`
					Args   json.RawMessage `json:"Arguments"`
				}
				if json.Unmarshal(s.Tool.Parameters, &call) == nil && call.Server == "vicent" {
					text, detail := describeVicent(call.Tool, call.Args, req.Dir, req.Screen)
					emit(Message{Kind: "tool", Text: text, Detail: detail, At: now()})
				}
			}
		case "result":
			done = true
			if ev.Result.Status != "SUCCESS" {
				failed = firstNonEmpty(ev.Result.Error, failed, "the request failed")
			}
		case "error":
			failed = firstNonEmpty(ev.Error, failed)
		}
	}
	werr := p.run(run)
	stop()
	<-watched
	if limited != "" && ctx.Err() == nil {
		return res, &LimitError{Resets: resetFrom(limited, time.Now()), Said: limited}
	}
	if err := ended(ctx, Antigravity, r.Embedded, failed, werr, p.stderr.String()); err != nil {
		return res, err
	}
	if !done {
		return res, errors.New("Antigravity ended without finishing the request")
	}
	return res, nil
}

// agyCommand is how Antigravity is started. Its Google sign-in lives in the
// system keyring: inside Brine there is no desktop to run one, so it goes
// through brine-keyring (Brine's image), which starts an unlocked keyring on
// the folder Brine mounts, as Brine's own sessions do.
func agyCommand(bin string, args []string, embedded bool, look func(string) (string, error)) (string, []string) {
	if !embedded {
		return bin, args
	}
	k, err := look("brine-keyring")
	if err != nil {
		return bin, args
	}
	// dbus-run-session ends the bus (and the keyring on it) with the turn:
	// brine-keyring alone starts a new one each time and leaves it running.
	if d, err := look("dbus-run-session"); err == nil {
		return d, append([]string{"--", k, bin}, args...)
	}
	return k, append([]string{bin}, args...)
}

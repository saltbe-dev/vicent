package agent

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Gemini CLI, headless (`gemini -p … -o stream-json`). Its settings for a
// run (the Vicent MCP server, trusted, and its own file, shell and web
// tools off) are in a folder of Vicent's, one per project, that the run
// starts in: Gemini CLI takes another settings file only from a folder
// owned by root, and the person's own settings are theirs. The project's
// files are reached through Vicent's tools.

// geminiExcluded are Gemini CLI's own tools that are off.
var geminiExcluded = []string{"read_file", "read_many_files", "list_directory", "grep_search", "search_file_content", "glob", "google_web_search", "web_fetch", "run_shell_command", "write_file", "replace", "save_memory", "invoke_agent", "enter_plan_mode", "activate_skill", "list_background_processes", "read_background_output"}

// geminiLimitExit is Gemini CLI's exit code when a quota is used up.
const geminiLimitExit = 173

// geminiDir is the folder a run of req starts in, with its settings.
func (r *Runner) geminiDir(req Request) (string, error) {
	name := req.ProjectID
	if req.Video != "" {
		name = "video-" + req.Video
	}
	dir := filepath.Join(r.RunsDir, "gemini", filepath.Base("/"+name))
	if req.Look {
		// Its own tools that read, in the pictures' folder only.
		dir = req.Dir
		var off []string
		for _, t := range geminiExcluded {
			if t != "read_file" && t != "read_many_files" && t != "list_directory" && t != "glob" {
				off = append(off, t)
			}
		}
		b, _ := json.Marshal(map[string]any{"tools": map[string]any{"exclude": off}})
		if err := os.MkdirAll(filepath.Join(dir, ".gemini"), 0o700); err != nil {
			return "", err
		}
		return dir, os.WriteFile(filepath.Join(dir, ".gemini", "settings.json"), b, 0o600)
	}
	if err := os.MkdirAll(filepath.Join(dir, ".gemini"), 0o700); err != nil {
		return "", err
	}
	server := map[string]any{"command": r.Self, "args": mcpArgs(req, true), "trust": true, "timeout": 300000}
	settings := map[string]any{
		"mcpServers": map[string]any{"vicent": server},
		"tools":      map[string]any{"exclude": geminiExcluded},
	}
	b, _ := json.MarshalIndent(settings, "", "  ")
	return dir, os.WriteFile(filepath.Join(dir, ".gemini", "settings.json"), b, 0o600)
}

// GeminiArgs is Gemini CLI's command line for req (the prompt goes on
// stdin).
func GeminiArgs(req Request) []string {
	args := []string{"-p", "", "-o", "stream-json", "--allowed-mcp-server-names", "vicent"}
	if m := modelFlag(req.Model); m != "" {
		args = append(args, "-m", m)
	}
	if req.Session != "" {
		args = append(args, "--resume", req.Session)
	}
	return args
}

func (r *Runner) runGemini(ctx context.Context, req Request, emit func(Message)) (Result, error) {
	var res Result
	if err := notHere(req, Gemini); err != nil {
		return res, err
	}
	bin := r.BinOf(Gemini)
	if bin == "" {
		return res, errors.New(missingHelpFor(Gemini, r.Embedded))
	}
	dir, err := r.geminiDir(req)
	if err != nil {
		return res, err
	}
	failed, done := "", false
	var said strings.Builder // the text being streamed, until something else comes
	now := func() time.Time { return time.Now().UTC() }
	flush := func() {
		if t := strings.TrimSpace(said.String()); t != "" {
			emit(Message{Kind: "text", Text: t, At: now()})
			res.Text, res.Shown = t, true
		}
		said.Reset()
	}
	p := &proc{bin: bin, dir: dir, args: append(GeminiArgs(req), r.Extra[Gemini]...), stdin: firstTurn(req), env: []string{"GEMINI_CLI_TRUST_WORKSPACE=true"}, cli: Gemini}
	p.each = func(line string) {
		var ev struct {
			Type       string          `json:"type"`
			SessionID  string          `json:"session_id"`
			Role       string          `json:"role"`
			Content    string          `json:"content"`
			Delta      bool            `json:"delta"`
			ToolName   string          `json:"tool_name"`
			Parameters json.RawMessage `json:"parameters"`
			Status     string          `json:"status"`
			Message    string          `json:"message"`
			Error      struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal([]byte(line), &ev) != nil {
			return
		}
		switch ev.Type {
		case "init":
			res.Session = ev.SessionID
		case "message":
			if ev.Role == "assistant" {
				if !ev.Delta {
					said.Reset()
				}
				said.WriteString(ev.Content)
			}
		case "tool_use":
			flush()
			if t, ok := strings.CutPrefix(ev.ToolName, "mcp_vicent_"); ok {
				text, detail := describeVicent(t, ev.Parameters, req.Dir, req.Screen)
				emit(Message{Kind: "tool", Text: text, Detail: detail, At: now()})
			}
		case "error":
			failed = firstNonEmpty(ev.Message, ev.Error.Message, failed)
		case "result":
			flush()
			done = true
			if ev.Status != "success" {
				failed = firstNonEmpty(ev.Error.Message, failed, "the request failed")
			}
		}
	}
	werr := p.run(ctx)
	flush()
	var ee *exec.ExitError
	if errors.As(werr, &ee) && ee.ExitCode() == geminiLimitExit && ctx.Err() == nil {
		said := firstNonEmpty(failed, p.stderr.String(), "quota exhausted")
		return res, &LimitError{Resets: resetFrom(said, time.Now()), Said: said}
	}
	if err := ended(ctx, Gemini, r.Embedded, failed, werr, p.stderr.String()); err != nil {
		return res, err
	}
	if !done {
		return res, errors.New("Gemini CLI ended without finishing the request")
	}
	return res, nil
}

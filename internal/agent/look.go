package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/saltbe-dev/vicent/internal/clienv"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// LookArgs is the CLI's command line for a question about pictures: one
// turn's answer as JSON, reading files and nothing else, with no MCP
// server at all.
func LookArgs(mcpConfig string) []string {
	return []string{
		"-p",
		"--output-format", "json",
		"--permission-mode", "default",
		"--allowedTools=Read",
		"--disallowedTools=" + lookDisallowed,
		"--mcp-config", mcpConfig,
		"--strict-mcp-config",
		"--max-turns", "40",
	}
}

const lookDisallowed = "Bash,Edit,MultiEdit,Write,NotebookEdit,WebFetch,WebSearch,Task,Glob,Grep,TodoWrite"

// Look asks the chosen CLI (with the cheap model of it the caller picked)
// a question about the pictures in dir (a folder Vicent made for it): it
// may only read there. The answer is its final text.
func (r *Runner) Look(ctx context.Context, ch Choice, dir, prompt string) (string, error) {
	if ch.CLI != "" && ch.CLI != Claude {
		res, err := r.Run(ctx, Request{CLI: ch.CLI, Model: ch.Model, Dir: dir, Prompt: prompt, Look: true}, func(Message) {})
		if err != nil {
			return "", err
		}
		return res.Text, nil
	}
	bin, err := exec.LookPath(r.Bin)
	if err != nil {
		return "", errors.New(r.missingHelp())
	}
	cfg := filepath.Join(dir, ".mcp-none.json")
	if err := os.WriteFile(cfg, []byte(`{"mcpServers":{}}`), 0o600); err != nil {
		return "", err
	}
	args := LookArgs(cfg)
	if m := modelFlag(ch.Model); m != "" {
		args = append(args, "--model", m)
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = dir
	cmd.Env = clienv.For(Claude)
	cmd.Stdin = strings.NewReader(prompt)
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	cmd.WaitDelay = 5 * time.Second
	var stdout, stderr strings.Builder
	cmd.Stdout = &limited{w: &stdout, n: 4 << 20}
	cmd.Stderr = &limited{w: &stderr, n: 8 << 10}
	err = cmd.Run()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	var res struct {
		Type    string `json:"type"`
		Subtype string `json:"subtype"`
		IsError bool   `json:"is_error"`
		Result  string `json:"result"`
	}
	out := strings.TrimSpace(stdout.String())
	// The JSON result is the last line (some versions print a list of
	// events; the result is the last of them).
	if i := strings.LastIndex(out, "\n{"); i >= 0 {
		out = out[i+1:]
	}
	if jerr := json.Unmarshal([]byte(out), &res); jerr != nil || res.Type != "result" {
		var list []json.RawMessage
		if json.Unmarshal([]byte(out), &list) == nil && len(list) > 0 {
			_ = json.Unmarshal(list[len(list)-1], &res)
		}
	}
	switch {
	case res.Type == "result" && res.IsError && isLimit(res.Result):
		return "", &LimitError{Choice: ch, Resets: resetFrom(res.Result, time.Now()), Said: res.Result}
	case res.Type == "result" && res.IsError && signedOut(res.Result):
		return "", errors.New(r.signInHelp())
	case res.Type == "result" && (res.IsError || (res.Subtype != "" && res.Subtype != "success")):
		return "", errors.New(firstNonEmpty(res.Result, "Claude Code stopped with an error ("+res.Subtype+")"))
	case res.Type == "result":
		return res.Result, nil
	case err != nil:
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		if signedOut(msg) {
			return "", errors.New(r.signInHelp())
		}
		return "", fmt.Errorf("Claude Code failed: %s", lastLines(msg, 5))
	}
	return "", errors.New("Claude Code gave no answer")
}

package agent

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"
)

// Codex, headless (`codex exec --json`). Its shell is off and its sandbox
// only reads (inside Brine its sandbox is the container, so the shell being
// off is what holds); the Vicent MCP server's tools are approved for it:
// with the approval policy "never", Codex refuses every MCP tool unless the
// server's default_tools_approval_mode is "approve".

func tomlString(s string) string { return strconv.Quote(s) }

func tomlList(l []string) string {
	q := make([]string, len(l))
	for i, s := range l {
		q[i] = tomlString(s)
	}
	return "[" + strings.Join(q, ",") + "]"
}

// CodexArgs is Codex's command line for req (the prompt goes on stdin).
func (r *Runner) CodexArgs(req Request) []string {
	args := []string{"exec", "--json", "--skip-git-repo-check",
		"-c", `approval_policy="never"`,
		"-c", `sandbox_mode="read-only"`,
		"-c", "features.shell_tool=false",
		"-c", "features.unified_exec=false",
		"-c", `web_search="disabled"`,
	}
	if !req.Look {
		args = append(args,
			"-c", "mcp_servers.vicent.command="+tomlString(r.Self),
			"-c", "mcp_servers.vicent.args="+tomlList(mcpArgs(req, true)),
			"-c", `mcp_servers.vicent.default_tools_approval_mode="approve"`,
			"-c", "mcp_servers.vicent.tool_timeout_sec=300")
	}
	args = append(args, r.Extra[Codex]...)
	if req.Model != "" {
		args = append(args, "-m", req.Model)
	}
	if req.Repair || req.Look {
		args = append(args, "-c", `model_reasoning_effort="low"`)
	}
	if req.Session != "" {
		return append(args, "resume", req.Session, "-")
	}
	return append(args, "-")
}

func (r *Runner) runCodex(ctx context.Context, req Request, emit func(Message)) (Result, error) {
	var res Result
	if err := notHere(req, Codex); err != nil {
		return res, err
	}
	bin := r.BinOf(Codex)
	if bin == "" {
		return res, errors.New(missingHelpFor(Codex, r.Embedded))
	}
	failed, done := "", false
	now := func() time.Time { return time.Now().UTC() }
	p := &proc{bin: bin, dir: req.Dir, args: r.CodexArgs(req), stdin: firstTurn(req)}
	p.each = func(line string) {
		var ev struct {
			Type     string `json:"type"`
			ThreadID string `json:"thread_id"`
			Message  string `json:"message"`
			Error    struct {
				Message string `json:"message"`
			} `json:"error"`
			Item struct {
				Type      string          `json:"type"`
				Text      string          `json:"text"`
				Message   string          `json:"message"`
				Tool      string          `json:"tool"`
				Server    string          `json:"server"`
				Arguments json.RawMessage `json:"arguments"`
				Status    string          `json:"status"`
			} `json:"item"`
		}
		if json.Unmarshal([]byte(line), &ev) != nil {
			return
		}
		switch ev.Type {
		case "thread.started":
			res.Session = ev.ThreadID
		case "item.completed":
			switch ev.Item.Type {
			case "agent_message":
				if t := strings.TrimSpace(ev.Item.Text); t != "" {
					emit(Message{Kind: "text", Text: t, At: now()})
					res.Text, res.Shown = t, true
				}
			case "mcp_tool_call":
				if ev.Item.Server == "vicent" {
					text, detail := describeVicent(ev.Item.Tool, ev.Item.Arguments, req.Dir, req.Screen)
					emit(Message{Kind: "tool", Text: text, Detail: detail, At: now()})
				}
			case "error":
				// Codex says some things that are not the end as errors
				// (a model it has no metadata for); a limit is the end.
				if isLimit(ev.Item.Message) {
					failed = ev.Item.Message
				}
			}
		case "turn.completed":
			done = true
		case "turn.failed":
			failed = firstNonEmpty(ev.Error.Message, "the turn failed")
		case "error":
			failed = firstNonEmpty(ev.Message, failed)
		}
	}
	werr := p.run(ctx)
	if err := ended(ctx, Codex, r.Embedded, failed, werr, p.stderr.String()); err != nil {
		return res, err
	}
	if !done {
		return res, errors.New("Codex ended without finishing the request")
	}
	return res, nil
}

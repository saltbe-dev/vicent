package api_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/saltbe-dev/vicent/internal/agent"
)

// waitRun waits for the project's run to end and gives its event's data.
func (e *env) waitRun(c <-chan []byte) map[string]any {
	e.t.Helper()
	deadline := time.After(30 * time.Second)
	for {
		select {
		case b := <-c:
			var ev struct {
				Type string         `json:"type"`
				Data map[string]any `json:"data"`
			}
			json.Unmarshal(b, &ev)
			if ev.Type == "run" && ev.Data["state"] != "running" {
				return ev.Data
			}
		case <-deadline:
			e.t.Fatal("the run did not end")
		}
	}
}

func (e *env) chat(id string) []agent.Message {
	var out struct {
		Messages []agent.Message `json:"messages"`
	}
	e.do("GET", "/api/projects/"+id+"/chat", nil, &out)
	return out.Messages
}

type modelsView struct {
	CLIs   []agent.CLI  `json:"clis"`
	Choice agent.Choice `json:"choice"`
	Name   string       `json:"name"`
}

// A project's model is chosen; when its plan's limit is reached the chat
// says so with when it comes back, and another connected CLI takes the
// conversation over and finishes the same request.
func TestModelChoiceAndLimit(t *testing.T) {
	e := newEnv(t)
	// A fake Codex: signed in, and what it was asked kept in a file.
	asked := filepath.Join(e.data, "codex-asked.txt")
	codex := filepath.Join(e.bin, "codex")
	os.WriteFile(codex, []byte(`#!/bin/sh
case "$1" in login) exit 0;; debug) exit 1;; esac
cat > `+asked+`
echo "$@" >> `+asked+`
echo '{"type":"thread.started","thread_id":"codex-thread"}'
echo '{"type":"item.completed","item":{"type":"agent_message","text":"Finished by Codex."}}'
echo '{"type":"turn.completed","usage":{}}'
`), 0o755)
	e.srv.Runner.Bins = map[string]string{agent.Codex: codex, agent.Gemini: filepath.Join(e.bin, "none"), agent.Antigravity: filepath.Join(e.bin, "none")}
	p := e.newProject()

	var m modelsView
	e.do("GET", "/api/models?project="+p.ID, nil, &m)
	if m.Choice != agent.Default || len(m.CLIs) != 4 || !m.CLIs[1].Connected || m.CLIs[2].Connected || m.Name != "Claude Code · Opus" {
		t.Fatalf("%+v", m)
	}
	if code := e.do("PUT", "/api/models", map[string]any{"project": p.ID, "cli": "claude", "model": "nope"}, nil); code != 400 {
		t.Fatalf("an unknown model: %d", code)
	}
	if code := e.do("PUT", "/api/models", map[string]any{"project": p.ID, "cli": "claude", "model": "sonnet"}, nil); code != 200 {
		t.Fatalf("choose: %d", code)
	}
	e.ask(p.ID, map[string]any{"text": "WHICH MODEL"})
	msgs := e.chat(p.ID)
	if last := msgs[len(msgs)-1]; !strings.Contains(last.Text, "model=sonnet") || last.Model != "Claude Code · Sonnet" {
		t.Fatalf("%+v", last)
	}
	// A new project, photos and videos start with the last choice.
	e.do("GET", "/api/models", nil, &m)
	if m.Choice.Model != "sonnet" {
		t.Fatalf("new project: %+v", m.Choice)
	}

	ended := e.ask(p.ID, map[string]any{"text": "HIT THE LIMIT on the header"})
	msgs = e.chat(p.ID)
	last := msgs[len(msgs)-1]
	if ended["state"] != "limit" || last.Kind != "limit" || last.Resets == nil || time.Until(*last.Resets) < 2*time.Hour {
		t.Fatalf("%v %+v", ended, last)
	}
	e.do("GET", "/api/models?project="+p.ID, nil, &m)
	if !m.CLIs[0].Limited {
		t.Fatalf("not limited: %+v", m.CLIs[0])
	}
	// Never by itself: the next step is the person's.
	if code := e.do("POST", "/api/projects/"+p.ID+"/continue", map[string]any{"cli": "gemini", "model": "gemini-3.1-pro-preview"}, nil); code != 400 {
		t.Fatalf("a CLI that is not here: %d", code)
	}
	c, done := e.hub.Subscribe()
	defer done()
	if code := e.do("POST", "/api/projects/"+p.ID+"/continue", map[string]any{"cli": "codex", "model": ""}, nil); code != 202 {
		t.Fatalf("continue: %d", code)
	}
	if ended := e.waitRun(c); ended["state"] != "done" {
		t.Fatalf("%v", ended)
	}
	msgs = e.chat(p.ID)
	if last := msgs[len(msgs)-1]; last.Kind != "done" || last.Model != "Codex · Codex's default" {
		t.Fatalf("%+v", last)
	}
	b, _ := os.ReadFile(asked)
	got := string(b)
	for _, want := range []string{"<handover>", "Person: WHICH MODEL", "HIT THE LIMIT on the header", "Finish this request", "mcp_servers.vicent.default_tools_approval_mode", "features.shell_tool=false"} {
		if !strings.Contains(got, want) {
			t.Fatalf("Codex was not told %q:\n%s", want, got)
		}
	}
	lines := strings.Split(strings.TrimSpace(got), "\n")
	if args := lines[len(lines)-1]; strings.Contains(args, " resume ") {
		t.Fatal("Codex resumed Claude's conversation")
	}
	e.do("GET", "/api/models?project="+p.ID, nil, &m)
	if m.Choice.CLI != "codex" {
		t.Fatalf("the choice stays: %+v", m.Choice)
	}
}

// Inside Brine, Brine says which CLIs are connected and their models; the
// page reads it, and a CLI Brine did not name is not connected.
// Brine calls Antigravity "antigravity"; Vicent, "agy". Either way it is
// connected, and can be chosen.
func TestBrineAntigravity(t *testing.T) {
	e := startEmbedded(t)
	body := json.RawMessage(`{"clis":[{"id":"claude","connected":false},{"id":"codex","connected":false},{"id":"gemini","connected":false},{"id":"antigravity","name":"Antigravity","connected":true}]}`)
	if code := e.bridgeJSON("PUT", "/api/brine/clis", body, nil); code != 200 {
		t.Fatalf("put: %d", code)
	}
	var m modelsView
	e.json("GET", "/api/models", nil, &m)
	if len(m.CLIs) != 4 || m.CLIs[3].ID != "agy" || !m.CLIs[3].Connected || m.CLIs[0].Connected {
		t.Fatalf("after Brine says Antigravity is connected: %+v", m.CLIs)
	}
	if code := e.json("PUT", "/api/models", map[string]any{"cli": "antigravity", "model": ""}, nil); code != 200 {
		t.Fatalf("choose Antigravity by Brine's name: %d", code)
	}
	e.json("GET", "/api/models", nil, &m)
	if m.Choice.CLI != "agy" {
		t.Errorf("chosen by Brine's name: %+v", m.Choice)
	}
	// The old name still works, and a list with both keeps the connected one.
	both := json.RawMessage(`{"clis":[{"id":"agy","connected":false},{"id":"antigravity","connected":true}]}`)
	if code := e.bridgeJSON("PUT", "/api/brine/clis", both, nil); code != 200 {
		t.Fatalf("put both: %d", code)
	}
	e.json("GET", "/api/models", nil, &m)
	if !m.CLIs[3].Connected {
		t.Errorf("with both names: %+v", m.CLIs[3])
	}
}

func TestBrineCLIs(t *testing.T) {
	e := startEmbedded(t)
	var m modelsView
	e.json("GET", "/api/models", nil, &m)
	if len(m.CLIs) != 4 || m.CLIs[1].Connected {
		t.Fatalf("before Brine says: %+v", m.CLIs)
	}
	resets := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
	body := map[string]any{"clis": []map[string]any{
		{"id": "claude", "name": "Claude Code", "connected": true, "models": []map[string]any{{"id": "opus", "name": "Opus"}, {"id": "haiku", "name": "Haiku", "cheap": true}}},
		{"id": "codex", "name": "Codex", "connected": true, "limited": true, "resets_at": resets.UnixMilli(), "models": []map[string]any{{"id": "gpt-6.2-sol", "name": "GPT-6.2-Sol"}}},
		{"id": "gemini", "connected": false},
	}}
	if code := e.bridgeJSON("PUT", "/api/brine/clis", body, nil); code != 200 {
		t.Fatalf("put: %d", code)
	}
	e.json("GET", "/api/models", nil, &m)
	if !m.CLIs[0].Connected || !m.CLIs[1].Limited || m.CLIs[1].ResetsAt == nil || !m.CLIs[1].ResetsAt.Equal(resets) || m.CLIs[1].Models[0].ID != "gpt-6.2-sol" || m.CLIs[2].Connected || m.CLIs[3].Connected {
		t.Fatalf("after: %+v", m.CLIs)
	}
	// Brine's own body, as it sends it: resets_at 0 (unknown), as unix ms.
	exact := json.RawMessage(`{"clis":[{"id":"claude","name":"Claude Code","connected":true,"limited":false,"resets_at":0,"models":[{"id":"opus","name":"Opus","cheap":false}]}]}`)
	if code := e.bridgeJSON("PUT", "/api/brine/clis", exact, nil); code != 200 {
		t.Fatalf("Brine's body: %d", code)
	}
	e.json("GET", "/api/models", nil, &m)
	if !m.CLIs[0].Connected || m.CLIs[0].ResetsAt != nil || m.CLIs[1].Connected {
		t.Fatalf("after Brine's body: %+v", m.CLIs)
	}
	// An RFC 3339 time, null, and fields Vicent does not know are taken too.
	other := json.RawMessage(`{"clis":[{"id":"codex","connected":true,"limited":true,"resets_at":"2030-01-02T03:04:05Z","new_field":{"x":1}},{"id":"gemini","connected":true,"resets_at":null}],"extra":true}`)
	if code := e.bridgeJSON("PUT", "/api/brine/clis", other, nil); code != 200 {
		t.Fatalf("other forms: %d", code)
	}
	e.json("GET", "/api/models", nil, &m)
	if m.CLIs[1].ResetsAt == nil || m.CLIs[1].ResetsAt.Year() != 2030 || !m.CLIs[2].Connected {
		t.Fatalf("after other forms: %+v", m.CLIs)
	}
	// The page cannot say it: only Brine, through the bridge.
	if resp, _ := e.req("PUT", e.ui, "/api/brine/clis", body, map[string]string{"Sec-Fetch-Site": "same-origin", "Sec-Fetch-Mode": "cors"}); resp.StatusCode == 200 {
		t.Fatal("the page set the CLIs")
	}
}

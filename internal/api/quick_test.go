package api_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/saltbe-dev/vicent/internal/agent"
	"github.com/saltbe-dev/vicent/internal/api"
)

// A click on a selected element changes the source itself where that is
// certain, as a step in the history, and asks the agent where it is not.
func TestQuickEdit(t *testing.T) {
	e := newEnv(t)
	p := e.newProject()
	home := filepath.Join(p.Dir, "src", "frames", "home.tsx")
	read := func() string {
		b, err := os.ReadFile(home)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	// Where a tag is written, as the page's plugin says it: line:column.
	at := func(tag string) string {
		src := read()
		i := strings.Index(src, "<"+tag)
		if i < 0 {
			t.Fatalf("no <%s> in the template", tag)
		}
		line := strings.Count(src[:i], "\n") + 1
		col := i - strings.LastIndex(src[:i], "\n")
		return "src/frames/home.tsx:" + itoa(line) + ":" + itoa(col)
	}
	el := func(tag, words string, style map[string]string) map[string]any {
		return map[string]any{"tag": tag, "label": "Title · " + words, "text": words, "words": words, "style": style,
			"html": "<" + tag + ` data-vicent-src="` + at(tag) + `">` + words + "</" + tag + ">"}
	}
	quick := func(pickEl map[string]any, op map[string]any) (int, map[string]any) {
		var out map[string]any
		c := e.do("POST", "/api/projects/"+p.ID+"/quick", map[string]any{"frame": "home", "pick": map[string]any{"kind": "select", "el": pickEl, "page": "/frames/home"}, "op": op}, &out)
		return c, out
	}
	steps := len(e.history(p.ID))

	// New words, written where the title is.
	c, out := quick(el("h1", "Todo", nil), map[string]any{"kind": "text", "text": "My  tasks"})
	if c != 200 || out["how"] != "direct" || !strings.Contains(read(), ">My tasks</h1>") {
		t.Fatalf("text: %d %v\n%s", c, out, read())
	}
	// A color token, as its class.
	c, out = quick(el("h1", "My tasks", nil), map[string]any{"kind": "color", "on": "text", "token": "color.primary"})
	if c != 200 || out["how"] != "direct" || !strings.Contains(read(), `font-semibold text-primary">My tasks`) {
		t.Fatalf("color: %d %v\n%s", c, out, read())
	}
	if c, _ = quick(el("h1", "My tasks", nil), map[string]any{"kind": "color", "on": "text", "token": "color.primary"}); c != 409 {
		t.Errorf("the same color again: %d", c)
	}
	// A step of padding.
	c, out = quick(el("main", "", map[string]string{"padding": "32px"}), map[string]any{"kind": "space", "on": "padding", "step": 1})
	if c != 200 || !strings.Contains(read(), " p-9") {
		t.Fatalf("space: %d %v\n%s", c, out, read())
	}
	// Each is its own step, named for a person.
	h := e.history(p.ID)
	if len(h) != steps+3 || h[0].Subject != "vicent: Title · : more padding (Home)" && !strings.Contains(h[0].Subject, "more padding (Home)") || !strings.Contains(h[2].Subject, "Text “Todo” → “My tasks” (Home)") {
		t.Fatalf("history: %+v", h[:3])
	}

	// The button's classes are computed in its component: the agent is asked.
	hub, done := e.hub.Subscribe()
	defer done()
	button := map[string]any{"tag": "button", "label": "Button · Get started", "text": "Get started", "words": "Get started",
		"html": `<button data-vicent-src="src/components/Button.tsx:12:5" class="rounded-control">Get started</button>`}
	c, out = quick(button, map[string]any{"kind": "color", "on": "background", "token": "color.muted"})
	if c != 202 || out["how"] != "agent" {
		t.Fatalf("agent: %d %v", c, out)
	}
	deadline := time.After(30 * time.Second)
	for ended := false; !ended; {
		select {
		case b := <-hub:
			var ev struct {
				Type string         `json:"type"`
				Data map[string]any `json:"data"`
			}
			json.Unmarshal(b, &ev)
			ended = ev.Type == "run" && ev.Data["state"] != "running"
		case <-deadline:
			t.Fatal("the run did not end")
		}
	}
	var chat struct {
		Messages []agent.Message `json:"messages"`
	}
	e.do("GET", "/api/projects/"+p.ID+"/chat", nil, &chat)
	asked := ""
	for _, m := range chat.Messages {
		asked += m.Text + "\n"
	}
	for _, want := range []string{"Button · Get started: background color muted (Home)", "design token color.muted (the class bg-muted)", "- source: src/components/Button.tsx:12:5"} {
		if !strings.Contains(asked, want) {
			t.Errorf("the request lacks %q:\n%s", want, asked)
		}
	}

	// What is not one clear change is refused.
	for name, op := range map[string]map[string]any{
		"no such token": {"kind": "color", "on": "text", "token": "color.nope"},
		"no words":      {"kind": "text", "text": "  "},
		"a leap":        {"kind": "space", "on": "padding", "step": 5},
		"unknown":       {"kind": "delete"},
	} {
		if c, _ := quick(el("h1", "My tasks", nil), op); c != 400 {
			t.Errorf("%s: %d", name, c)
		}
	}
	two := map[string]any{"kind": "select", "el": el("h1", "My tasks", nil), "more": []any{el("p", "x", nil)}, "page": "/"}
	if c := e.do("POST", "/api/projects/"+p.ID+"/quick", map[string]any{"frame": "home", "pick": two, "op": map[string]any{"kind": "text", "text": "x"}}, nil); c != 400 {
		t.Errorf("two elements: %d", c)
	}
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

// Several elements picked together are one request about all of them.
func TestPickSeveral(t *testing.T) {
	p := agent.Pick{Kind: "select", Page: "/frames/home",
		El:   agent.Element{Tag: "button", Label: "Button · Save"},
		More: []agent.Element{{Tag: "a", Label: "Link · Cancel", Text: "Cancel"}}}
	if err := p.Clean(); err != nil {
		t.Fatal(err)
	}
	s := agent.PickPrompt(p, agent.FrameInfo{ID: "home", Name: "Home", Width: 390, Height: 844}, "same height")
	for _, want := range []string{"I selected these 2 elements:", "Element 2:", "- shown to the person as: Link · Cancel", "Change, for all of them: same height"} {
		if !strings.Contains(s, want) {
			t.Errorf("the prompt lacks %q:\n%s", want, s)
		}
	}
	p.More = make([]agent.Element, agent.MaxPicked)
	if err := p.Clean(); err == nil {
		t.Error("more elements than a selection holds")
	}
}

func TestScreenNamer(t *testing.T) {
	dir := t.TempDir()
	cfg := `{"version":1,"name":"Shop","dev":{"command":["npm","run","dev"]},"framesDir":"src/frames","frames":[
		{"id":"cart","name":"Carrinho","path":"/frames/cart","width":390,"height":844,"x":0,"y":0},
		{"id":"home","name":"Home","path":"/frames/start","width":390,"height":844,"x":500,"y":0}]}`
	if err := os.WriteFile(filepath.Join(dir, "vicent.json"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	name := api.ScreenNamer(dir)
	for rel, want := range map[string]string{
		"src/frames/cart.tsx":        "Carrinho",
		"src/frames/start.tsx":       "Home",
		"src/frames/new-task.tsx":    "New task", // a page not on the canvas yet
		"src/components/Button.tsx":  "",
		"src/frames/parts/Row.tsx":   "",
		"../outside/frames/cart.tsx": "",
	} {
		if got := name(rel); got != want {
			t.Errorf("%s: %q, want %q", rel, got, want)
		}
	}
}

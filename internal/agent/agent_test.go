package agent

import (
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	stream := `{"type":"system","subtype":"init","session_id":"s1"}
not json
{"type":"assistant","message":{"content":[{"type":"text","text":"Rounding the buttons."},{"type":"tool_use","name":"Edit","input":{"file_path":"/p/src/components/Button.tsx"}}]}}
{"type":"assistant","message":{"content":[{"type":"tool_use","name":"mcp__vicent__add_frame","input":{"id":"login"}}]}}
{"type":"result","subtype":"success","result":"Done.","total_cost_usd":0.12,"session_id":"s1"}
`
	var got []string
	p, err := Parse(strings.NewReader(stream), "/p", func(m Message) { got = append(got, m.Kind+":"+m.Text) })
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"text:Rounding the buttons.", "tool:Edited src/components/Button.tsx", "tool:add_frame login"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("messages: %v", got)
	}
	if !p.Ended || p.IsError || p.Result.Session != "s1" || p.Result.Text != "Done." || p.Result.CostUSD != 0.12 {
		t.Errorf("parsed: %+v", p)
	}
	p, _ = Parse(strings.NewReader(`{"type":"result","subtype":"error_max_turns","session_id":"s"}`), "/p", func(Message) {})
	if !p.IsError {
		t.Error("an error result must count as an error")
	}
}

func TestArgs(t *testing.T) {
	r := &Runner{Bin: "claude"}
	a := strings.Join(r.Args(Request{Session: "abc"}, "/tmp/m.json"), " ")
	for _, want := range []string{"-p", "--output-format stream-json", "--strict-mcp-config", "--mcp-config /tmp/m.json", "--resume abc", "--disallowedTools=Bash,"} {
		if !strings.Contains(a, want) {
			t.Errorf("args lack %q: %s", want, a)
		}
	}
}

func TestPickClean(t *testing.T) {
	p := Pick{Kind: "select", Page: "//evil", El: Element{
		Tag:   "button",
		Text:  "Hi\u202ethere\x00",
		HTML:  `<button data-vicent-src="src/a.tsx:3:5">Hi</button>`,
		Attrs: map[string]string{"onclick": "x", "href": "/a"},
		Style: map[string]string{"color": "red", "behavior": "x"},
	}}
	if err := p.Clean(); err != nil {
		t.Fatal(err)
	}
	if p.Page != "/" || p.El.Text != "Hi there" || len(p.El.Attrs) != 1 || len(p.El.Style) != 1 {
		t.Errorf("cleaned: %+v", p)
	}
	if p.El.Source() != "src/a.tsx:3:5" {
		t.Errorf("source: %q", p.El.Source())
	}
	for _, bad := range []string{`data-vicent-src="../../etc/passwd.js:1:1"`, `data-vicent-src="/abs/a.tsx:1:1"`, `data-vicent-src="a.tsx"`, `data-vicent-src="src/./a.tsx:1:1"`} {
		e := Element{Tag: "div", HTML: "<div " + bad + ">"}
		if s := e.Source(); s != "" {
			t.Errorf("%s accepted: %q", bad, s)
		}
	}
	if err := (&Pick{Kind: "move", El: Element{Tag: "div"}}).Clean(); err == nil {
		t.Error("a move without a target")
	}
	if err := (&Pick{Kind: "select", El: Element{Tag: "<script>"}}).Clean(); err == nil {
		t.Error("a bad tag")
	}
}

func TestMovePrompt(t *testing.T) {
	p := Pick{Kind: "move", Where: "before", Page: "/frames/home",
		El:     Element{Tag: "li", Text: "Milk", HTML: `<li data-vicent-src="src/frames/home.tsx:12:9">Milk</li>`},
		Target: &Element{Tag: "li", Text: "Eggs"}}
	s := PickPrompt(p, FrameInfo{ID: "home", Name: "Home", Width: 390, Height: 844}, "")
	for _, want := range []string{"I dragged an element", "- source: src/frames/home.tsx:12:9", "to before this one:", `- text: "Eggs"`, "renders in this order"} {
		if !strings.Contains(s, want) {
			t.Errorf("prompt lacks %q:\n%s", want, s)
		}
	}
}

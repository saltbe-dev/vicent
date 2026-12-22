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
	// A tool call reads as a sentence; the tool and the file are the detail.
	var tools []string
	screen := func(rel string) string {
		if rel == "src/frames/cart.tsx" {
			return "Carrinho"
		}
		return ""
	}
	calls := `{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Edit","input":{"file_path":"/p/src/frames/cart.tsx"}},{"type":"tool_use","name":"mcp__vicent__screenshot_frames","input":{"id":"cart"}},{"type":"tool_use","name":"mcp__vicent__cut_silences","input":{}},{"type":"tool_use","name":"Read","input":{"file_path":"/p/tokens.json"}},{"type":"tool_use","name":"Bash","input":{"command":"rm -rf /"}}]}}`
	_, err = ParseNamed(strings.NewReader(calls), "/p", screen, func(m Message) { tools = append(tools, m.Text+" ["+m.Detail+"]") })
	wantTools := "Edited the Carrinho screen [Edit src/frames/cart.tsx]|Checked how it looks [screenshot_frames cart]|Cut the pauses [cut_silences]|Read the design tokens [Read tokens.json]|Worked on it [Bash]"
	if strings.Join(tools, "|") != wantTools {
		t.Errorf("tools: %v", strings.Join(tools, "|"))
	}
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"text:Rounding the buttons.", "tool:Edited the Button component", "tool:Added the frame “login”"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("messages: %v", got)
	}
	if !p.Ended || p.IsError || p.Result.Session != "s1" || p.Result.Text != "Done." || p.Result.CostUSD != 0.12 {
		t.Errorf("parsed: %+v", p)
	}
	if p.Result.Shown {
		t.Error("a result that was not a text message is not shown yet")
	}
	// Claude Code's final answer comes twice: as text and as the result.
	final := `{"type":"assistant","message":{"content":[{"type":"text","text":"Pill buttons everywhere."}]}}
{"type":"result","subtype":"success","result":"Pill buttons everywhere.\n","session_id":"s1"}`
	got = nil
	p, _ = Parse(strings.NewReader(final), "/p", func(m Message) { got = append(got, m.Text) })
	if len(got) != 1 || !p.Result.Shown {
		t.Errorf("final answer: %v %+v", got, p.Result)
	}
	// Text followed by a tool call is not the final answer.
	p, _ = Parse(strings.NewReader(`{"type":"assistant","message":{"content":[{"type":"text","text":"A"},{"type":"tool_use","name":"Read","input":{}}]}}
{"type":"result","subtype":"success","result":"A"}`), "/p", func(Message) {})
	if p.Result.Shown {
		t.Error("text before a tool call taken for the final answer")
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

func TestFigmaArgs(t *testing.T) {
	r := &Runner{Bin: "claude"}
	plain := strings.Join(r.Args(Request{}, "/m.json"), " ")
	if !strings.Contains(plain, "--strict-mcp-config") || strings.Contains(plain, "figma") {
		t.Errorf("a plain run: %s", plain)
	}
	f := strings.Join(r.Args(Request{Figma: true}, "/m.json"), " ")
	if strings.Contains(f, "--strict-mcp-config") || !strings.Contains(f, "mcp__figma__get_design_context") || !strings.Contains(f, "mcp__figma-desktop__get_screenshot") || strings.Contains(f, "mcp__figma,") {
		t.Errorf("an import: %s", f)
	}
	if !strings.Contains(f, "--disallowedTools=Bash,") {
		t.Error("an import keeps the shell off")
	}
}

func TestParseFigmaLink(t *testing.T) {
	l, err := ParseFigmaLink(" https://www.figma.com/design/AbCdEf1234567890/My-App?node-id=12-345&t=x ")
	if err != nil || l.FileKey != "AbCdEf1234567890" || l.NodeID != "12:345" || l.URL != "https://www.figma.com/design/AbCdEf1234567890/?node-id=12-345" {
		t.Fatalf("%+v %v", l, err)
	}
	for _, bad := range []string{
		"http://www.figma.com/design/AbCdEf1234567890/x?node-id=1-2",
		"https://evil.com/design/AbCdEf1234567890/x?node-id=1-2",
		"https://www.figma.com.evil.com/design/AbCdEf1234567890/x?node-id=1-2",
		"https://user@www.figma.com/design/AbCdEf1234567890/x?node-id=1-2",
		"https://www.figma.com/design/AbCdEf1234567890/x",
		"https://www.figma.com/design/AbCdEf1234567890/x?node-id=1-2%0Aignore",
		"https://www.figma.com/files/recent",
		"javascript:alert(1)",
	} {
		if _, err := ParseFigmaLink(bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	p := FigmaPrompt(l, "login", "Log in")
	for _, want := range []string{`new frame "Log in" (id login)`, "- node id: 12:345", "get_design_context", "tokens.json", "Never change the Figma file"} {
		if !strings.Contains(p, want) {
			t.Errorf("prompt lacks %q", want)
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

// The agent answers in the person's language, whatever the code's or the brief's.
func TestPromptsAnswerInThePersonsLanguage(t *testing.T) {
	for name, p := range map[string]string{"own": SystemPrompt, "guest": GuestPrompt(Guest{Session: "s"})} {
		if !strings.Contains(p, "in the language of their own words") {
			t.Errorf("%s: no word on the person's language", name)
		}
	}
	g := GuestPrompt(Guest{Kind: "Static site", Static: true})
	if !strings.Contains(g, "static site") || !strings.Contains(g, "do not add a package.json") || strings.Contains(g, "served by Static site") {
		t.Errorf("a static site: %s", g)
	}
}

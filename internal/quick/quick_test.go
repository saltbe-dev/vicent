package quick

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func project(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func read(t *testing.T, dir, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

const home = `import { Button } from "../components/Button";

export default function Home() {
  return (
    <main className="flex flex-col gap-6 p-8">
      <h1 className="text-3xl font-semibold text-text">
        Todo app
      </h1>
      <p className={"text-muted"}>Olá, é só apontar.</p>
      <div className={cn("flex", wide && "gap-3")} title="a > b">
        <Button onClick={() => { go("/"); }}>Get started</Button>
        <span {...rest}>Spread</span>
        <img src="/a.png" alt="Team" />
      </div>
    </main>
  );
}
`

func TestParseTag(t *testing.T) {
	at := strings.Index(home, "<div")
	tg, ok := parseTag(home, at)
	if !ok || tg.name != "div" || len(tg.attrs) != 2 || tg.attrs[1].name != "title" || home[tg.end-1] != '>' || !strings.HasPrefix(home[tg.end:], "\n        <Button") {
		t.Fatalf("%+v %v", tg, ok)
	}
	// A handler with braces and a string holding ">" does not end the tag.
	tg, ok = parseTag(home, strings.Index(home, "<Button onClick"))
	if !ok || !strings.HasPrefix(home[tg.end:], "Get started") {
		t.Fatalf("%+v %v", tg, ok)
	}
	tg, ok = parseTag(home, strings.Index(home, "<img"))
	if !ok || !tg.selfEnds || len(tg.attrs) != 2 {
		t.Fatalf("%+v %v", tg, ok)
	}
	if _, ok := parseTag(`<a href="x`, 0); ok {
		t.Fatal("an unfinished tag was read")
	}
}

func TestOffset(t *testing.T) {
	// Columns count UTF-16 units, as the page's plugin does.
	s := "a\n  “é” 😀 <b>"
	if got := offset(s, 2, 10); got != strings.Index(s, "<b>") {
		t.Fatalf("got %d, want %d", got, strings.Index(s, "<b>"))
	}
	if offset(s, 9, 1) != -1 || offset(s, 1, 9) != -1 {
		t.Fatal("a place outside the file")
	}
}

func TestClasses(t *testing.T) {
	dir := project(t, map[string]string{"src/frames/home.tsx": home})
	tokens := []string{"text", "muted", "primary", "on-primary"}
	color := func(on, name string) func([]string) ([]string, error) {
		return func(c []string) ([]string, error) { return SetColor(c, on, name, tokens) }
	}
	// The title's text color token is replaced where it was; its size stays.
	if _, err := Classes(dir, Place{"src/frames/home.tsx", 6, 7, "h1"}, color("text", "primary")); err != nil {
		t.Fatal(err)
	}
	if got := read(t, dir, "src/frames/home.tsx"); !strings.Contains(got, `<h1 className="text-3xl font-semibold text-primary">`) {
		t.Fatal(got)
	}
	// A literal in braces; a background is added.
	if _, err := Classes(dir, Place{"src/frames/home.tsx", 9, 7, "p"}, color("background", "primary")); err != nil {
		t.Fatal(err)
	}
	if got := read(t, dir, "src/frames/home.tsx"); !strings.Contains(got, `<p className={"text-muted bg-primary"}>`) {
		t.Fatal(got)
	}
	// No className yet: one is written.
	if _, err := Classes(dir, Place{"src/frames/home.tsx", 13, 9, "img"}, color("background", "muted")); err != nil {
		t.Fatal(err)
	}
	if got := read(t, dir, "src/frames/home.tsx"); !strings.Contains(got, `<img className="bg-muted" src="/a.png" alt="Team" />`) {
		t.Fatal(got)
	}
	before := read(t, dir, "src/frames/home.tsx")
	for name, p := range map[string]Place{
		"computed classes": {"src/frames/home.tsx", 10, 7, "div"},
		"spread props":     {"src/frames/home.tsx", 12, 9, "span"},
		"another tag":      {"src/frames/home.tsx", 6, 7, "h2"},
		"not a tag":        {"src/frames/home.tsx", 6, 8, "h1"},
		"outside":          {"../home.tsx", 1, 1, "h1"},
		"no file":          {"src/nope.tsx", 1, 1, "h1"},
	} {
		if _, err := Classes(dir, p, color("text", "muted")); !errors.Is(err, ErrNotDirect) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if read(t, dir, "src/frames/home.tsx") != before {
		t.Fatal("a refused change wrote the file")
	}
	// The same color again changes nothing.
	if _, err := Classes(dir, Place{"src/frames/home.tsx", 6, 7, "h1"}, color("text", "primary")); !errors.Is(err, ErrNoChange) {
		t.Fatal(err)
	}
}

func TestLinkOut(t *testing.T) {
	out := project(t, map[string]string{"secret.tsx": `<h1 className="a">x</h1>`})
	dir := project(t, map[string]string{"src/a.tsx": "x"})
	if err := os.Symlink(filepath.Join(out, "secret.tsx"), filepath.Join(dir, "src", "link.tsx")); err != nil {
		t.Skip(err)
	}
	_, err := Classes(dir, Place{"src/link.tsx", 1, 1, "h1"}, func(c []string) ([]string, error) { return append(c, "b"), nil })
	if !errors.Is(err, ErrNotDirect) || read(t, out, "secret.tsx") != `<h1 className="a">x</h1>` {
		t.Fatalf("a link out of the project was followed: %v", err)
	}
}

func TestSetColor(t *testing.T) {
	tokens := []string{"primary", "on-primary", "text"}
	for _, c := range []struct {
		in       string
		on, name string
		want     string
	}{
		{"p-4 text-white", "text", "primary", "p-4 text-primary"},
		{"text-lg text-zinc-500/80 hover:text-white", "text", "primary", "text-lg text-primary hover:text-white"},
		{"bg-[#fff] text-on-primary", "background", "primary", "bg-primary text-on-primary"},
		{"text-[14px] text-center", "text", "text", "text-[14px] text-center text-text"},
		{"", "background", "on-primary", "bg-on-primary"},
	} {
		got, err := SetColor(strings.Fields(c.in), c.on, c.name, tokens)
		if err != nil || strings.Join(got, " ") != c.want {
			t.Errorf("%q: %q %v, want %q", c.in, got, err, c.want)
		}
	}
	if _, err := SetColor([]string{"!text-white"}, "text", "primary", tokens); !errors.Is(err, ErrNotDirect) {
		t.Error("an important color was overruled")
	}
}

func TestStepSpace(t *testing.T) {
	for _, c := range []struct {
		in, on   string
		step     int
		computed string
		want     string
		err      error
	}{
		{"px-4 py-2 font-medium", "padding", 1, "8px 16px", "px-5 py-2.5 font-medium", nil},
		{"p-4", "padding", -1, "16px", "p-3.5", nil},
		{"p-0", "padding", -1, "0px", "", ErrNoChange},
		{"p-13", "padding", 1, "52px", "p-14", nil},
		{"p-px", "padding", 1, "1px", "p-0.5", nil},
		{"flex gap-3", "gap", 1, "12px", "flex gap-3.5", nil},
		{"flex", "gap", 1, "normal", "flex gap-2", nil},
		{"flex", "padding", 1, "0px", "flex p-2", nil},
		{"flex", "padding", -1, "0px", "", ErrNoChange},
		{"card", "padding", 1, "24px", "", ErrNotDirect},
		{"sm:p-4", "padding", 1, "16px", "", ErrNotDirect},
		{"p-[13px]", "padding", 1, "13px", "", ErrNotDirect},
		{"space-y-4", "gap", -1, "normal", "space-y-3.5", nil},
	} {
		got, err := StepSpace(strings.Fields(c.in), c.on, c.step, c.computed)
		if !errors.Is(err, c.err) || err == nil && strings.Join(got, " ") != c.want {
			t.Errorf("%q %s %+d: %q %v, want %q %v", c.in, c.on, c.step, got, err, c.want, c.err)
		}
	}
}

func TestText(t *testing.T) {
	files := map[string]string{
		"src/frames/home.tsx":       home,
		"src/components/Button.tsx": "export function Button(p) {\n  return <button className={`a ${p.look}`} {...p} />;\n}\n",
		"src/data.ts":               "export const tasks = [{ title: \"Buy milk\" }, { title: 'Call Ana' }];\nexport const twice = [\"Twice\", \"Twice\"];\n",
		"node_modules/x/index.tsx":  "<b>Buy milk</b>",
	}
	dir := project(t, files)
	// Where the element is written, keeping the lines around the words.
	file, err := Text(dir, &Place{"src/frames/home.tsx", 6, 7, "h1"}, "Todo app", "Tasks & more")
	if err != nil || file != "src/frames/home.tsx" {
		t.Fatal(file, err)
	}
	if got := read(t, dir, file); !strings.Contains(got, "text-text\">\n        {\"Tasks & more\"}\n      </h1>") {
		t.Fatal(got)
	}
	// The element is the component's <button>; the words are where it is used.
	file, err = Text(dir, &Place{"src/components/Button.tsx", 2, 10, "button"}, "Get started", "Começar agora")
	if err != nil || file != "src/frames/home.tsx" || !strings.Contains(read(t, dir, file), "}}>Começar agora</Button>") {
		t.Fatal(file, err)
	}
	// Words that come from data: the one string that holds them.
	file, err = Text(dir, nil, "Buy milk", "Buy oat milk")
	if err != nil || file != "src/data.ts" || !strings.Contains(read(t, dir, file), `{ title: "Buy oat milk" }`) {
		t.Fatal(file, err)
	}
	if read(t, dir, "node_modules/x/index.tsx") != "<b>Buy milk</b>" {
		t.Fatal("node_modules was written")
	}
	for name, c := range map[string][2]string{
		"written twice":       {"Twice", "Once"},
		"written nowhere":     {"3 tasks left", "None"},
		"a quote in a string": {"Call Ana", "Call “Ana” \"now\""},
		"nothing":             {"Spread", " "},
		"a line break":        {"Spread", "a b"},
	} {
		before := read(t, dir, "src/data.ts") + read(t, dir, "src/frames/home.tsx")
		if _, err := Text(dir, nil, c[0], c[1]); !errors.Is(err, ErrNotDirect) {
			t.Errorf("%s: %v", name, err)
		}
		if read(t, dir, "src/data.ts")+read(t, dir, "src/frames/home.tsx") != before {
			t.Errorf("%s: wrote a file", name)
		}
	}
	if got := Describe("Get  started", strings.Repeat("x", 40)); got != "Text “Get started” → “"+strings.Repeat("x", 27)+"…”" {
		t.Error(got)
	}
	if p, ok := ParsePlace("src/frames/home.tsx:12:5", "h1"); !ok || !reflect.DeepEqual(p, Place{"src/frames/home.tsx", 12, 5, "h1"}) {
		t.Error(p, ok)
	}
	if _, ok := ParsePlace("/etc/passwd:1:1", "h1"); ok {
		t.Error("not a source file")
	}
}

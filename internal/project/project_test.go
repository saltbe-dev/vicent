package project

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestScaffoldAndFrames(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "app")
	if err := Scaffold(dir, `My "App" <1>`); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Name != `My "App" <1>` || cfg.FramesDir != "src/frames" || len(cfg.Frames) != 1 {
		t.Fatalf("config: %+v", cfg)
	}
	pkg, _ := os.ReadFile(filepath.Join(dir, "package.json"))
	if !strings.Contains(string(pkg), `"name": "my-app-1"`) {
		t.Errorf("package name: %s", pkg)
	}
	// The lock file comes with the template, so installing the packages
	// does not change the project.
	lock, _ := os.ReadFile(filepath.Join(dir, "package-lock.json"))
	if !strings.Contains(string(lock), `"name": "my-app-1"`) || strings.Contains(string(lock), "__PACKAGE__") {
		t.Errorf("package-lock.json: %.200s", lock)
	}
	if err := Scaffold(dir, "again"); err != ErrNotEmpty {
		t.Errorf("scaffold into a full folder: %v", err)
	}
	page, err := AddFrame(dir, cfg, Frame{ID: "sign-in", Name: "Sign {in}", Width: 390, Height: 844})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, page))
	if page != "src/frames/sign-in.tsx" || !strings.Contains(string(b), "function SignIn()") || !strings.Contains(string(b), "Sign &#123;in&#125;") {
		t.Errorf("page %s: %s", page, b)
	}
	cfg, _ = Load(dir)
	if f := cfg.Frames[1]; f.Path != "/frames/sign-in" || f.X != 470 {
		t.Errorf("new frame: %+v", f)
	}
	if _, err := AddFrame(dir, cfg, Frame{ID: "sign-in", Name: "x", Width: 390, Height: 844}); err != ErrExists {
		t.Errorf("duplicate: %v", err)
	}
}

func TestValidate(t *testing.T) {
	ok := Frame{ID: "a", Name: "A", Path: "/", Width: 390, Height: 844}
	if err := ValidateFrame(ok); err != nil {
		t.Fatal(err)
	}
	for _, f := range []Frame{
		{ID: "A", Name: "A", Path: "/", Width: 390, Height: 844},
		{ID: "a", Name: "", Path: "/", Width: 390, Height: 844},
		{ID: "a", Name: "A", Path: "http://x", Width: 390, Height: 844},
		{ID: "a", Name: "A", Path: "//x", Width: 390, Height: 844},
		{ID: "a", Name: "A", Path: "/", Width: 9000, Height: 844},
	} {
		if ValidateFrame(f) == nil {
			t.Errorf("accepted %+v", f)
		}
	}
	c := Default("x")
	c.FramesDir = "../out"
	if c.Validate() == nil {
		t.Error("framesDir outside the project")
	}
}

func TestComponents(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "app")
	if err := Scaffold(dir, "App"); err != nil {
		t.Fatal(err)
	}
	cfg, _ := Load(dir)
	write := func(p, s string) {
		os.MkdirAll(filepath.Dir(filepath.Join(dir, p)), 0o755)
		os.WriteFile(filepath.Join(dir, p), []byte(s), 0o644)
	}
	write("src/components/Card.tsx", "import { Button } from \"./Button\";\nexport function Card() { return <div><Button /></div>; }\nexport const CardTitle = () => null;\nfunction helper() {}\n")
	write("src/components/ui/index.ts", "export function Badge() {}\n")
	write("src/components/Unused.tsx", "export default function Unused() {}\n")
	if _, err := AddFrame(dir, cfg, Frame{ID: "tasks", Name: "Tasks", Width: 390, Height: 844}); err != nil {
		t.Fatal(err)
	}
	write("src/frames/tasks.tsx", "import {\n  Card,\n  type CardProps,\n} from '../components/Card';\nimport { Badge } from \"../components/ui\";\nimport x from \"react\";\nexport default function T() {}\n")
	list, err := Components(dir, cfg)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, c := range list {
		got[c.Name] = c.File + " " + strings.Join(c.Frames, ",")
	}
	want := map[string]string{
		"Button":    "src/components/Button.tsx home,tasks", // tasks through Card
		"Card":      "src/components/Card.tsx tasks",
		"CardTitle": "src/components/Card.tsx ",
		"Badge":     "src/components/ui/index.ts tasks",
		"Unused":    "src/components/Unused.tsx ",
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s: %q, want %q", k, got[k], v)
		}
	}
	if len(got) != len(want) {
		t.Errorf("components: %v", got)
	}
	if list[0].Name != "Button" {
		t.Errorf("the most used first: %v", list[0])
	}
	// No components folder: none.
	if l, err := Components(t.TempDir(), cfg); err != nil || len(l) != 0 {
		t.Errorf("%v %v", l, err)
	}
}

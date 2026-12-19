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

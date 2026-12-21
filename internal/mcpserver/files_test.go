package mcpserver

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFileTools(t *testing.T) {
	dir, out := t.TempDir(), t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\ntwo apples\nthree\n"), 0o644)
	os.WriteFile(filepath.Join(dir, ".env"), []byte("SECRET=1\n"), 0o600)
	os.WriteFile(filepath.Join(out, "outside.txt"), []byte("outside"), 0o644)
	os.Symlink(out, filepath.Join(dir, "away"))
	os.MkdirAll(filepath.Join(dir, "node_modules", "x"), 0o755)
	os.WriteFile(filepath.Join(dir, "node_modules", "x", "i.js"), []byte("apples"), 0o644)
	s := &Server{Files: dir}
	call := func(name string, args map[string]any) (string, error) {
		b, _ := json.Marshal(args)
		return s.fileCall(name, b)
	}
	if got, err := call("read_project_file", map[string]any{"path": "a.txt", "offset": 2, "limit": 1}); err != nil || !strings.Contains(got, "2\ttwo apples") || strings.Contains(got, "three") {
		t.Fatalf("read: %q %v", got, err)
	}
	for _, p := range []string{".env", "sub/.env.local", ".git/config", "away/outside.txt", "../" + filepath.Base(out) + "/outside.txt"} {
		if got, err := call("read_project_file", map[string]any{"path": p}); err == nil {
			t.Fatalf("read %s: %q", p, got)
		}
	}
	if _, err := call("write_project_file", map[string]any{"path": "away/new.txt", "content": "x"}); err == nil {
		t.Fatal("wrote through a link")
	}
	if _, err := os.Stat(filepath.Join(out, "new.txt")); err == nil {
		t.Fatal("a file appeared outside")
	}
	if got, _ := call("list_project_files", nil); strings.Contains(got, ".env") || strings.Contains(got, "node_modules") || !strings.Contains(got, "a.txt") {
		t.Fatalf("list: %q", got)
	}
	if got, _ := call("search_project", map[string]any{"pattern": "appl"}); got != "a.txt:2: two apples" {
		t.Fatalf("search: %q", got)
	}
	if _, err := call("write_project_file", map[string]any{"path": "src/b.txt", "content": "hello"}); err != nil {
		t.Fatal(err)
	}
	if _, err := call("edit_project_file", map[string]any{"path": "src/b.txt", "old": "hello", "new": "bye"}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "src", "b.txt")); string(b) != "bye" {
		t.Fatalf("edit: %q", b)
	}
	s.ReadOnly = true
	if _, err := call("write_project_file", map[string]any{"path": "c.txt", "content": "x"}); err == nil {
		t.Fatal("a read-only run wrote")
	}
	for _, tl := range s.projectTools() {
		if n := tl["name"].(string); writing[n] || n == "add_frame" {
			t.Fatalf("read-only run has %s", n)
		}
	}
}

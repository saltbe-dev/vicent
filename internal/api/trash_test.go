package api_test

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/saltbe-dev/vicent/internal/state"
)

type trashed struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Size  int64  `json:"size"`
	Files bool   `json:"files"`
}

// Alone: a project in the person's own folder leaves the list only, unless
// they ask for the files to go; either way it can come back.
func TestDeleteProjectAlone(t *testing.T) {
	e := newEnv(t)
	e.srv.Data = e.data
	p := e.newProject()
	if c := e.do("PATCH", "/api/projects/"+p.ID, map[string]string{"name": "  Shop\n app "}, nil); c != 200 {
		t.Fatalf("rename: %d", c)
	}
	var got state.Project
	var list struct{ Projects []state.Project }
	e.do("GET", "/api/projects", nil, &list)
	if len(list.Projects) != 1 || list.Projects[0].Name != "Shop app" {
		t.Fatalf("after rename: %+v", list)
	}
	// Off the list only: the files stay.
	var tr trashed
	if c := e.do("DELETE", "/api/projects/"+p.ID, nil, &tr); c != 200 || tr.Files {
		t.Fatalf("delete: %d %+v", c, tr)
	}
	if _, err := os.Stat(filepath.Join(p.Dir, "vicent.json")); err != nil {
		t.Error("the person's files went")
	}
	e.do("GET", "/api/projects", nil, &list)
	if len(list.Projects) != 0 {
		t.Fatalf("still listed: %+v", list)
	}
	if c := e.do("POST", "/api/trash/"+p.ID+"/restore", nil, &got); c != 200 {
		t.Fatalf("undo: %d", c)
	}
	// With its files: they wait in Vicent's trash, links inside not followed.
	outside := filepath.Join(t.TempDir(), "keep.txt")
	if err := os.WriteFile(outside, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Dir(outside), filepath.Join(p.Dir, "out")); err != nil {
		t.Fatal(err)
	}
	if c := e.do("DELETE", "/api/projects/"+p.ID+"?files=1", nil, &tr); c != 200 || !tr.Files || tr.Size == 0 {
		t.Fatalf("delete with files: %d %+v", c, tr)
	}
	if _, err := os.Stat(p.Dir); !os.IsNotExist(err) {
		t.Error("the folder is still there")
	}
	var all struct {
		Trash []trashed `json:"trash"`
		Days  int       `json:"days"`
	}
	e.do("GET", "/api/trash", nil, &all)
	if len(all.Trash) != 1 || all.Days != 30 {
		t.Fatalf("recently deleted: %+v", all)
	}
	if c := e.do("POST", "/api/trash/"+p.ID+"/restore", nil, nil); c != 200 {
		t.Fatalf("undo with files: %d", c)
	}
	if _, err := os.Stat(filepath.Join(p.Dir, "vicent.json")); err != nil {
		t.Error("the files did not come back")
	}
	e.do("DELETE", "/api/projects/"+p.ID+"?files=1", nil, nil)
	if c := e.do("DELETE", "/api/trash/"+p.ID, nil, nil); c != 200 {
		t.Fatalf("delete for good: %d", c)
	}
	if b, err := os.ReadFile(outside); err != nil || string(b) != "keep" {
		t.Error("deleting followed a link out of the project")
	}
	e.do("GET", "/api/trash", nil, &all)
	if len(all.Trash) != 0 {
		t.Errorf("still in the trash: %+v", all)
	}
	if c := e.do("POST", "/api/trash/"+p.ID+"/restore", nil, nil); c != http.StatusNotFound {
		t.Errorf("restore after for good: %d", c)
	}
}

// Inside Brine a copy's files live only in Vicent: deleting moves them, a
// new copy from the same session can come meanwhile, and the old one comes
// back without its link then.
func TestDeleteSessionCopy(t *testing.T) {
	needNPM(t)
	e := startEmbedded(t)
	s := newSession(t, map[string]string{"package.json": fakeApp})
	base, bundle := s.snapshot()
	meta := map[string]any{"link": "del:/", "name": "Shop", "base": base}
	code, o := e.send(meta, bundle)
	if code != http.StatusCreated {
		t.Fatalf("open: %d", code)
	}
	var tr trashed
	if code := e.json("DELETE", "/api/projects/"+o.ID, nil, &tr); code != 200 || !tr.Files {
		t.Fatalf("delete: %d %+v", code, tr)
	}
	if code, _ := e.bridge("GET", "/api/brine/projects/"+o.ID, nil, ""); code.StatusCode != http.StatusNotFound {
		t.Errorf("the bridge still knows it: %d", code.StatusCode)
	}
	code, o2 := e.send(meta, bundle)
	if code != http.StatusCreated || o2.ID == o.ID {
		t.Fatalf("a new copy: %d %+v", code, o2)
	}
	var back struct {
		Linked bool `json:"linked"`
	}
	if code := e.json("POST", "/api/trash/"+o.ID+"/restore", nil, &back); code != 200 || back.Linked {
		t.Fatalf("undo: %d %+v", code, back)
	}
}

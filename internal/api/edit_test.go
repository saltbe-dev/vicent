package api_test

import (
	"bytes"
	"crypto/sha256"
	"image/jpeg"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/saltbe-dev/vicent/internal/api"
	"github.com/saltbe-dev/vicent/internal/photo"
	"github.com/saltbe-dev/vicent/internal/presets"
)

// A phone's JPEG: stored sideways, with EXIF saying so.
func phoneJPEG(t *testing.T, w, h int) []byte {
	var b bytes.Buffer
	if err := jpeg.Encode(&b, photo.Fit(photo.Sample(), max(w, h)), nil); err != nil {
		t.Fatal(err)
	}
	exif := []byte("Exif\x00\x00MM\x00\x2a\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01\x00\x06\x00\x00\x00\x00\x00\x00")
	seg := append([]byte{0xFF, 0xE1, byte((len(exif) + 2) >> 8), byte(len(exif) + 2)}, exif...)
	return append(append([]byte{0xFF, 0xD8}, seg...), b.Bytes()[2:]...)
}

type editView struct {
	presets.History
	Recipe     presets.Recipe `json:"recipe"`
	PresetName string         `json:"presetName"`
	Missing    bool           `json:"missing"`
}

// edit calls the API and reads its answer into a new view (a JSON
// decode into an old one would keep the fields left out).
func (e *env) edit(method, path string, body any) editView {
	e.t.Helper()
	var v editView
	e.do(method, path, body, &v)
	return v
}

func meanOf(t *testing.T, b []byte) float64 {
	img, err := photo.Decode(b)
	if err != nil {
		t.Fatal(err)
	}
	s := 0.0
	for i := 1; i < len(img.Pix); i += 4 {
		s += float64(img.Pix[i])
	}
	return s / float64(len(img.Pix)/4)
}

func TestEditing(t *testing.T) {
	e := newEnv(t)
	var imp struct {
		Added []presets.Preset `json:"added"`
	}
	warm, _ := os.ReadFile("../photo/testdata/warm-film.xmp")
	e.send("/api/image/presets?name=warm-film.xmp", warm, &imp)
	pid := imp.Added[0].ID
	var ph presets.Photo
	if c := e.send("/api/image/photos?name=beach.jpg", phoneJPEG(t, 600, 400), &ph); c != 201 {
		t.Fatalf("photo: %d", c)
	}
	base := "/api/image/photos/" + ph.ID

	v := e.edit("GET", base+"/edit", nil)
	if len(v.States) != 1 || v.States[0].Label != "Original" {
		t.Fatalf("new: %+v", v)
	}
	v = e.edit("PUT", base+"/edit", map[string]any{"recipe": map[string]any{"preset": pid, "amount": 60}})
	v = e.edit("PUT", base+"/edit", map[string]any{"recipe": map[string]any{"preset": pid, "amount": 60, "adjust": map[string]any{"exposure": 0.5}}})
	if len(v.States) != 3 || v.Pos != 2 || v.States[1].Label != "Preset: Warm Film 01" || v.States[2].Label != "Exposure +0.50" || v.PresetName != "Warm Film 01" {
		t.Fatalf("steps: %+v", v)
	}
	if c := e.do("PUT", base+"/edit", map[string]any{"recipe": map[string]any{"preset": "000000000000"}}, nil); c != 404 {
		t.Errorf("an unknown preset: %d", c)
	}

	// Previews of a recipe not saved yet: nothing changes.
	c, _, plain := e.get(base + "/render?edge=300&r=" + `%7B%7D`)
	_, _, bright := e.get(base + "/render?edge=300&r=" + `%7B%22adjust%22%3A%7B%22exposure%22%3A1.5%7D%7D`)
	if c != 200 || meanOf(t, bright) < meanOf(t, plain)+15 {
		t.Errorf("render: %d, %.0f vs %.0f", c, meanOf(t, bright), meanOf(t, plain))
	}
	if img, _ := photo.Decode(plain); img.Rect.Dx() != 200 || img.Rect.Dy() != 300 {
		t.Errorf("render size %v (the photo is upright, 400×600)", img.Rect)
	}
	if c, _, _ := e.get(base + "/render?r=nope"); c != 400 {
		t.Errorf("a bad recipe: %d", c)
	}
	v = e.edit("GET", base+"/edit", nil)
	if len(v.States) != 3 {
		t.Error("a preview made a step")
	}

	// Undo, redo.
	v = e.edit("POST", base+"/edit/goto", map[string]int{"pos": 1})
	if v.Recipe.Adjust.Exposure != 0 || v.Recipe.Amount != 60 {
		t.Errorf("undo: %+v", v.Recipe)
	}
	v = e.edit("POST", base+"/edit/goto", map[string]int{"pos": 2})
	if v.Recipe.Adjust.Exposure != 0.5 {
		t.Error("redo")
	}

	// Versions.
	v = e.edit("POST", base+"/versions", map[string]string{"name": "Warm"})
	vid := v.Versions[0].ID
	v = e.edit("PUT", base+"/edit", map[string]any{"recipe": map[string]any{}})
	if v.States[v.Pos].Label != "Reset" {
		t.Errorf("reset: %q", v.States[v.Pos].Label)
	}
	v = e.edit("POST", base+"/versions/"+vid+"/use", nil)
	if v.Recipe.Preset != pid || v.States[v.Pos].Label != "Version: Warm" {
		t.Errorf("use: %+v", v)
	}
	v = e.edit("PATCH", base+"/versions/"+vid, map[string]string{"name": "Golden"})
	if v.Versions[0].Name != "Golden" {
		t.Error("rename")
	}
	if c := e.do("POST", base+"/versions/nope/use", nil, nil); c != 404 {
		t.Errorf("unknown version: %d", c)
	}

	// The finished photo: full size, upright, EXIF kept (upright too).
	c, h, full := e.get(base + "/export")
	if c != 200 || !strings.Contains(h.Get("Content-Disposition"), `beach-edited.jpg`) {
		t.Fatalf("export: %d %s", c, h.Get("Content-Disposition"))
	}
	if img, _ := photo.Decode(full); img.Rect.Dx() != 400 || img.Rect.Dy() != 600 || photo.Orientation(full) != 1 || !bytes.Contains(full, []byte("Exif")) {
		t.Errorf("export: %v, orientation %d", img.Rect, photo.Orientation(full))
	}
	if c, h, _ := e.get(base + "/export?version=" + vid); c != 200 || !strings.Contains(h.Get("Content-Disposition"), "beach-Golden.jpg") {
		t.Errorf("export a version: %d %s", c, h.Get("Content-Disposition"))
	}

	// One recipe on several photos, each a step it can undo.
	var ph2 presets.Photo
	e.send("/api/image/photos?name=b.jpg", phoneJPEG(t, 300, 200), &ph2)
	if c := e.do("POST", "/api/image/apply", map[string]any{"photos": []string{ph2.ID}, "recipe": v.Recipe}, nil); c != 200 {
		t.Fatalf("apply: %d", c)
	}
	var v2 editView
	e.do("GET", "/api/image/photos/"+ph2.ID+"/edit", nil, &v2)
	if v2.Recipe.Preset != pid || !strings.HasPrefix(v2.States[1].Label, "Pasted: Preset: Warm Film") {
		t.Errorf("apply: %+v", v2)
	}

	// The preset removed: the photo shows without it, and says so.
	e.do("DELETE", "/api/image/presets/"+pid, nil, nil)
	v = e.edit("GET", base+"/edit", nil)
	if !v.Missing {
		t.Error("missing preset not said")
	}
	if c, _, _ := e.get(base + "/render?edge=200"); c != 200 {
		t.Errorf("render without the preset: %d", c)
	}
}

func waitBatch(e *env, id string) api.Batch {
	for range 300 {
		var out struct {
			Batches []api.Batch `json:"batches"`
		}
		e.do("GET", "/api/image/batches", nil, &out)
		for _, b := range out.Batches {
			if b.ID == id && !b.Running {
				return b
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	e.t.Fatal("the batch did not finish")
	return api.Batch{}
}

func TestBatch(t *testing.T) {
	e := newEnv(t)
	shoot := filepath.Join(e.work, "shoot")
	out := filepath.Join(shoot, "Vicent")
	os.MkdirAll(out, 0o755)
	a, b := phoneJPEG(t, 300, 200), phoneJPEG(t, 240, 160)
	os.WriteFile(filepath.Join(shoot, "a.jpg"), a, 0o644)
	os.WriteFile(filepath.Join(shoot, "b.JPEG"), b, 0o644)
	os.WriteFile(filepath.Join(shoot, "notes.txt"), []byte("hi"), 0o644)
	os.WriteFile(filepath.Join(out, "a.jpg"), []byte("the person's own"), 0o644)
	// A link out of the allowed folders is not followed.
	outside := t.TempDir()
	os.WriteFile(filepath.Join(outside, "secret.jpg"), a, 0o644)
	os.Symlink(filepath.Join(outside, "secret.jpg"), filepath.Join(shoot, "link.jpg"))

	recipe := map[string]any{"adjust": map[string]any{"exposure": 0.7}}
	req := map[string]any{"folder": shoot, "recipe": recipe, "out": out}
	if c := e.do("POST", "/api/image/batches", req, nil); c != 403 {
		t.Errorf("a folder not allowed: %d", c)
	}
	e.do("POST", "/api/folders", map[string]string{"path": e.work}, nil)
	var files struct {
		Files []string `json:"files"`
	}
	if c := e.do("GET", "/api/image/folder?path="+shoot, nil, &files); c != 200 || strings.Join(files.Files, ",") != "a.jpg,b.JPEG" {
		t.Errorf("folder: %d %v", c, files.Files)
	}
	if c := e.do("POST", "/api/image/batches", map[string]any{"folder": shoot, "out": out}, nil); c != 400 {
		t.Errorf("a folder with nothing to apply: %d", c)
	}
	if c := e.do("POST", "/api/image/batches", map[string]any{"folder": shoot, "recipe": recipe, "out": "/etc/vicent"}, nil); c != 403 {
		t.Errorf("an output not allowed: %d", c)
	}

	var started api.Batch
	if c := e.do("POST", "/api/image/batches", req, &started); c != 202 || started.Total != 2 {
		t.Fatalf("start: %d %+v", c, started)
	}
	done := waitBatch(e, started.ID)
	if _, _, raw := e.get("/api/image/batches"); bytes.Contains(raw, []byte("null")) {
		t.Errorf("a list as null: %s", raw)
	}
	if done.Done != 2 || len(done.Files) != 2 || len(done.Failed) != 0 {
		t.Fatalf("batch: %+v", done)
	}
	names := []string{filepath.Base(done.Files[0].Path), filepath.Base(done.Files[1].Path)}
	if strings.Join(names, ",") != "a (2).jpg,b.jpg" {
		t.Errorf("names: %v", names)
	}
	if got, _ := os.ReadFile(filepath.Join(out, "a.jpg")); string(got) != "the person's own" {
		t.Error("a file was replaced")
	}
	if got, _ := os.ReadFile(filepath.Join(shoot, "a.jpg")); sha256.Sum256(got) != sha256.Sum256(a) {
		t.Error("an original changed")
	}
	made, _ := os.ReadFile(done.Files[1].Path)
	if img, _ := photo.Decode(made); img.Rect.Dx() != 160 || img.Rect.Dy() != 240 || meanOf(t, made) < meanOf(t, b)+10 {
		t.Errorf("output: %v", img.Rect)
	}

	// Taken back: what the batch wrote and nobody changed.
	os.WriteFile(done.Files[1].Path, []byte("retouched by hand"), 0o644)
	var undo struct {
		Removed int      `json:"removed"`
		Kept    []string `json:"kept"`
	}
	if c := e.do("POST", "/api/image/batches/"+started.ID+"/undo", nil, &undo); c != 200 || undo.Removed != 1 || len(undo.Kept) != 1 {
		t.Fatalf("undo: %d %+v", c, undo)
	}
	if _, err := os.Stat(done.Files[0].Path); !os.IsNotExist(err) {
		t.Error("not taken back")
	}
	if _, err := os.Stat(filepath.Join(out, "a.jpg")); err != nil {
		t.Error("the person's file went")
	}
	if c := e.do("POST", "/api/image/batches/"+started.ID+"/undo", nil, nil); c != 409 {
		t.Errorf("twice: %d", c)
	}

	// Library photos, each with its own edit, into a new folder; taking it
	// back removes the folder it made.
	var ph presets.Photo
	e.send("/api/image/photos?name=c.png", phoneJPEG(t, 200, 100), &ph)
	e.do("PUT", "/api/image/photos/"+ph.ID+"/edit", map[string]any{"recipe": map[string]any{"adjust": map[string]any{"grain": 40}}}, nil)
	fresh := filepath.Join(e.work, "export", "web")
	if c := e.do("POST", "/api/image/batches", map[string]any{"photos": []string{ph.ID}, "out": fresh, "edge": 100, "quality": 80}, &started); c != 202 {
		t.Fatalf("library batch: %d", c)
	}
	done = waitBatch(e, started.ID)
	if len(done.Files) != 1 || filepath.Base(done.Files[0].Path) != "c.jpg" || !done.Made {
		t.Fatalf("library batch: %+v", done)
	}
	if img, _ := photo.Decode(mustRead(t, done.Files[0].Path)); img.Rect.Dx() != 66 || img.Rect.Dy() != 100 {
		t.Errorf("edge: %v", img.Rect)
	}
	e.do("POST", "/api/image/batches/"+started.ID+"/undo", nil, nil)
	if _, err := os.Stat(fresh); !os.IsNotExist(err) {
		t.Error("the folder it made stayed")
	}
}

func mustRead(t *testing.T, p string) []byte {
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

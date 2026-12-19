package api_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/saltbe-dev/vicent/internal/photo"
	"github.com/saltbe-dev/vicent/internal/presets"
)

// send posts a file's bytes, as the UI does.
func (e *env) send(path string, body []byte, out any) int {
	e.t.Helper()
	req, _ := http.NewRequest("POST", "http://vicent"+path, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/octet-stream")
	resp, err := e.client.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if out != nil && json.Unmarshal(b, out) != nil {
		e.t.Fatalf("%s: %s", path, b)
	}
	return resp.StatusCode
}

func (e *env) get(path string) (int, http.Header, []byte) {
	e.t.Helper()
	resp, err := e.client.Get("http://vicent" + path)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, resp.Header, b
}

type list struct {
	Presets []presets.Result `json:"presets"`
	Terms   []string         `json:"terms"`
	Sample  string           `json:"sample"`
}

func TestPresets(t *testing.T) {
	e := newEnv(t)
	warm, err := os.ReadFile("../photo/testdata/warm-film.xmp")
	if err != nil {
		t.Fatal(err)
	}
	var imp struct {
		Added   []presets.Preset  `json:"added"`
		Skipped []presets.Skipped `json:"skipped"`
	}
	if c := e.send("/api/image/presets?name=warm-film.xmp", warm, &imp); c != 200 || len(imp.Added) != 1 {
		t.Fatalf("import: %d %+v", c, imp)
	}
	id := imp.Added[0].ID
	if c := e.send("/api/image/presets?name=warm-film.xmp", warm, &imp); c != 200 || len(imp.Added) != 0 || len(imp.Skipped) != 1 {
		t.Errorf("again: %d %+v", c, imp)
	}
	if c := e.send("/api/image/presets?name=evil.sh", []byte("#!/bin/sh"), nil); c != 400 {
		t.Errorf("a script: %d", c)
	}

	// The preview on the sample photo.
	c, h, b := e.get("/api/image/presets/" + id + "/preview?edge=300")
	if c != 200 || h.Get("Content-Type") != "image/jpeg" {
		t.Fatalf("preview: %d %s", c, b)
	}
	if img, err := photo.Decode(b); err != nil || img.Rect.Dx() != 300 {
		t.Errorf("preview: %v", err)
	}

	// A photo id is checked before it names a file.
	if c, _, _ := e.get("/api/image/presets/" + id + "/preview?photo=..%2F..%2F..%2Fx"); c != 404 {
		t.Errorf("a path as a photo id: %d", c)
	}

	// The AI describes it in the background.
	evs, done := e.hub.Subscribe()
	defer done()
	if c := e.do("POST", "/api/image/describe", map[string]any{}, nil); c != 202 {
		t.Fatalf("describe: %d", c)
	}
	deadline := time.After(30 * time.Second)
	for finished := false; !finished; {
		select {
		case raw := <-evs:
			var ev struct {
				Type string         `json:"type"`
				Data map[string]any `json:"data"`
			}
			json.Unmarshal(raw, &ev)
			if ev.Type == "presets.describe" && ev.Data["running"] == false {
				if ev.Data["error"] != nil || ev.Data["done"] != 1.0 {
					t.Fatalf("describe ended: %v", ev.Data)
				}
				finished = true
			}
		case <-deadline:
			t.Fatal("the description did not end")
		}
	}
	var l list
	e.do("GET", "/api/image/presets?q="+"quente%2C%20retrato", nil, &l)
	if len(l.Presets) != 1 || l.Presets[0].Description != "A fake description." || !slices.Contains(l.Presets[0].Tags, "warm") || !slices.Equal(l.Terms, []string{"warm", "portrait"}) {
		t.Fatalf("search: %+v", l)
	}
	if c := e.do("POST", "/api/image/describe", map[string]any{}, nil); c != 400 {
		t.Errorf("nothing left to describe: %d", c)
	}

	// The design agent finds it with its list_presets tool.
	proj := e.newProject()
	if end := e.ask(proj.ID, map[string]any{"text": "PRESETS which ones?"}); end["state"] != "done" {
		t.Fatalf("run: %v", end)
	}
	var chat struct {
		Messages []struct{ Kind, Text string } `json:"messages"`
	}
	e.do("GET", "/api/projects/"+proj.ID+"/chat", nil, &chat)
	found := false
	for _, m := range chat.Messages {
		if m.Kind == "text" && strings.HasPrefix(m.Text, "PRESETS ") {
			found = strings.Contains(m.Text, id+" | Warm Film 01 | lightroom | warm, portrait") && strings.Contains(m.Text, "A fake description.")
			if !found {
				t.Errorf("list_presets: %s", m.Text)
			}
		}
	}
	if !found {
		t.Errorf("no list_presets answer: %+v", chat.Messages)
	}

	// The person edits the tags.
	var p presets.Preset
	if c := e.do("PATCH", "/api/image/presets/"+id, map[string]any{"tags": []string{"Cozy", "cozy", "café"}}, &p); c != 200 || !slices.Equal(p.Tags, []string{"cozy", "café"}) {
		t.Errorf("edit: %d %+v", c, p.Tags)
	}

	// Which preset for this photo? The AI's made-up id is dropped.
	shot, _ := photo.JPEG(photo.Fit(photo.Sample(), 1200), 90)
	var ph presets.Photo
	if c := e.send("/api/image/photos?name=beach.jpg", shot, &ph); c != 201 || ph.Width != 1200 {
		t.Fatalf("photo: %d %+v", c, ph)
	}
	if c := e.send("/api/image/photos?name=notes.txt", []byte("hello"), nil); c != 415 {
		t.Errorf("not a photo: %d", c)
	}
	var sg presets.Suggestion
	if c := e.do("POST", "/api/image/suggest", map[string]string{"photo": ph.ID, "note": "mais quente"}, &sg); c != 200 || len(sg.Picks) != 1 || sg.Picks[0].ID != id || sg.Photo == "" {
		t.Fatalf("suggest: %d %+v", c, sg)
	}
	c, _, b = e.get("/api/image/presets/" + id + "/preview?photo=" + ph.ID + "&edge=512")
	if img, err := photo.Decode(b); c != 200 || err != nil || img.Rect.Dx() != 512 {
		t.Errorf("preview on the photo: %d %v", c, err)
	}
	// The full photo with the preset, as a new file to save.
	c, h, b = e.get("/api/image/photos/" + ph.ID + "/download?preset=" + id)
	if img, err := photo.Decode(b); c != 200 || err != nil || img.Rect.Dx() != 1200 || !strings.Contains(h.Get("Content-Disposition"), `filename="beach-Warm-Film-01.jpg"`) {
		t.Errorf("download: %d %v %s", c, err, h.Get("Content-Disposition"))
	}

	// The photo as the sample for previews; then gone.
	if c := e.do("PUT", "/api/image/sample", map[string]string{"photo": ph.ID}, nil); c != 200 {
		t.Errorf("sample: %d", c)
	}
	e.do("GET", "/api/image/presets", nil, &l)
	if l.Sample != ph.ID {
		t.Errorf("sample: %s", l.Sample)
	}
	if c := e.do("DELETE", "/api/image/photos/"+ph.ID, nil, nil); c != 200 {
		t.Errorf("remove photo: %d", c)
	}
	if c := e.do("PUT", "/api/image/sample", map[string]string{"photo": "../../x"}, nil); c != 404 {
		t.Errorf("a bad photo id: %d", c)
	}
	if c := e.do("DELETE", "/api/image/presets/"+id, nil, nil); c != 200 {
		t.Errorf("remove preset: %d", c)
	}
	if c, _, _ := e.get("/api/image/presets/" + id + "/preview"); c != 404 {
		t.Errorf("removed preset's preview: %d", c)
	}
	// The original file was only read.
	if again, _ := os.ReadFile("../photo/testdata/warm-film.xmp"); !bytes.Equal(again, warm) {
		t.Error("the imported file changed")
	}
}

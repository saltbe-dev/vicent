package api_test

import (
	"crypto/sha256"
	"encoding/json"
	"image/jpeg"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/saltbe-dev/vicent/internal/agent"
	"github.com/saltbe-dev/vicent/internal/video"
)

type videoEdit struct {
	video.History
	Edit   video.Edit `json:"edit"`
	Length float64    `json:"length"`
}

func (e *env) videoEdit(method, path string, body any) videoEdit {
	e.t.Helper()
	var v videoEdit
	if c := e.do(method, path, body, &v); c != 200 {
		e.t.Fatalf("%s %s: %d", method, path, c)
	}
	return v
}

func (e *env) raw(path string, header http.Header) (int, []byte, http.Header) {
	e.t.Helper()
	req, _ := http.NewRequest("GET", "http://vicent"+path, nil)
	for k, v := range header {
		req.Header[k] = v
	}
	resp, err := e.client.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, b, resp.Header
}

// testClip is a 6 s video, 640×360: a tone, quiet from 2 s to 3.5 s.
func testClip(t *testing.T, ff *video.FFmpeg, p string) {
	cmd := exec.Command(ff.Bin, "-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "testsrc2=s=640x360:r=30:d=6",
		"-f", "lavfi", "-i", "sine=f=440:d=6,volume='if(between(t,2,3.5),0,0.5)':eval=frame",
		"-c:v", ff.Encoder(), "-c:a", "aac", "-shortest", p)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
}

func fileSum(t *testing.T, p string) [32]byte {
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return sha256.Sum256(b)
}

func TestVideo(t *testing.T) {
	e := newEnv(t)
	ff := e.srv.Videos.Store.FF
	if ff == nil {
		t.Skip("no ffmpeg: set VICENT_FFMPEG")
	}
	shoot := filepath.Join(e.work, "shoot")
	os.MkdirAll(shoot, 0o755)
	src := filepath.Join(shoot, "clip.mp4")
	testClip(t, ff, src)
	before := fileSum(t, src)
	outside := t.TempDir()
	testClip(t, ff, filepath.Join(outside, "away.mp4"))
	os.Symlink(filepath.Join(outside, "away.mp4"), filepath.Join(shoot, "link.mp4"))

	var status map[string]any
	e.do("GET", "/api/video/status", nil, &status)
	if status["ffmpeg"] != true || status["encoder"] == "" {
		t.Fatalf("status %v", status)
	}
	// Only allowed folders, browsed and added.
	if c := e.do("GET", "/api/video/browse?path="+url.QueryEscape(shoot), nil, nil); c != 403 {
		t.Fatalf("browse before allowing: %d", c)
	}
	e.do("POST", "/api/folders", map[string]string{"path": e.work}, nil)
	var br struct {
		Parent string `json:"parent"`
		Files  []struct{ Name string }
	}
	e.do("GET", "/api/video/browse?path="+url.QueryEscape(shoot), nil, &br)
	if len(br.Files) != 1 || br.Files[0].Name != "clip.mp4" || br.Parent != e.work { // the link is not listed
		t.Fatalf("browse %+v", br)
	}
	for _, p := range []string{filepath.Join(outside, "away.mp4"), filepath.Join(shoot, "link.mp4")} {
		if c := e.do("POST", "/api/video/videos", map[string]string{"path": p}, nil); c != 403 {
			t.Errorf("adding %s: %d", p, c)
		}
	}
	var v video.Video
	if c := e.do("POST", "/api/video/videos", map[string]string{"path": src}, &v); c != 202 {
		t.Fatalf("add: %d", c)
	}
	base := "/api/video/videos/" + v.ID
	deadline := time.Now().Add(2 * time.Minute)
	for v.State == "preparing" && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
		e.do("GET", base, nil, &v)
	}
	if v.State != "ready" {
		t.Fatalf("%s: %s", v.State, v.Error)
	}

	// The proxy seeks (ranges), the levels are there.
	code, part, _ := e.raw(base+"/proxy", http.Header{"Range": {"bytes=0-99"}})
	if code != 206 || len(part) != 100 {
		t.Errorf("proxy range: %d, %d bytes", code, len(part))
	}
	_, levels, _ := e.raw(base+"/levels", nil)
	if len(levels) < 590 || len(levels) > 610 {
		t.Errorf("levels: %d", len(levels))
	}
	var sil struct{ Silences []video.Range }
	e.do("GET", base+"/silences?db=-40", nil, &sil)
	if len(sil.Silences) != 1 {
		t.Fatalf("silences %+v", sil)
	}

	// The editor's edits and undo.
	ed := e.videoEdit("PUT", base+"/edit", map[string]any{"edit": map[string]any{"cuts": []any{map[string]any{"start": 4, "end": 5}}}})
	if len(ed.States) != 2 || ed.States[1].Label != "Cut 0:04.0–0:05.0" || ed.Length != 5 {
		t.Fatalf("cut: %+v", ed)
	}
	ed = e.videoEdit("POST", base+"/edit/goto", map[string]int{"pos": 0})
	if len(ed.Edit.Cuts) != 0 || ed.Length != 6 {
		t.Fatalf("undo: %+v", ed)
	}
	if c := e.do("PUT", base+"/edit", map[string]any{"edit": map[string]any{"cuts": []any{map[string]any{"start": 0, "end": 6}}}}, nil); c != 400 {
		t.Errorf("cutting it all: %d", c)
	}

	// The look's LUT: the identity, then a preset's.
	_, id, h := e.raw("/api/video/lut?r="+url.QueryEscape(`{"amount":100,"adjust":{}}`), nil)
	if h.Get("X-LUT-Size") != "33" || len(id) != 33*33*33*3 || id[3] != 8 || id[len(id)-1] != 255 {
		t.Fatalf("identity LUT: %d bytes, %v", len(id), id[:6])
	}
	_, warm, _ := e.raw("/api/video/lut?r="+url.QueryEscape(`{"amount":100,"adjust":{"temp":60}}`), nil)
	if len(warm) != len(id) || warm[len(warm)/2] == id[len(id)/2] && warm[len(warm)/2+2] == id[len(id)/2+2] {
		t.Error("a warm look changes nothing")
	}

	// The agent, through the video tools only.
	c, done := e.hub.Subscribe()
	defer done()
	if code := e.do("POST", base+"/ask", map[string]string{"text": "TIGHTEN it up"}, nil); code != 202 {
		t.Fatalf("ask: %d", code)
	}
	end := waitFor(t, c, "video.run", func(d map[string]any) bool { return d["state"] != "running" })
	if end["state"] != "done" {
		t.Fatalf("run %v", end)
	}
	var chat struct{ Messages []agent.Message }
	e.do("GET", base+"/chat", nil, &chat)
	said := ""
	for _, m := range chat.Messages {
		said += m.Text + "\n"
	}
	for _, want := range []string{"ARGS video-only=true no-read=true", "VIDEO_INFO Video \"clip.mp4\": 0:06.0 long, 640×360", "FIND_SILENCES 1 silences", "CUT_SILENCES Done: Cut a silence", "ADD_CAPTIONS Done: Caption “Hello”", "REFRAME Done: Frame 9:16", "SEE_FRAMES At 0:01.0 (1.00 s): [jpeg 202x360]"} {
		if !strings.Contains(said, want) {
			t.Errorf("no %q in the chat:\n%s", want, said)
		}
	}
	// Asked again: the silence is cut already, and the agent is told so.
	e.do("POST", base+"/ask", map[string]string{"text": "TIGHTEN again"}, nil)
	waitFor(t, c, "video.run", func(d map[string]any) bool { return d["state"] != "running" })
	e.do("GET", base+"/chat", nil, &chat)
	if last := chat.Messages[len(chat.Messages)-1].Text; !strings.Contains(chatText(chat.Messages), "CUT_SILENCES Nothing changed") {
		t.Errorf("a second cut of the same silences: %s", last)
	}
	ed = e.videoEdit("GET", base+"/edit", nil)
	if len(ed.Edit.Cuts) != 1 || len(ed.Edit.Captions) != 2 || ed.Edit.Frame.Aspect != "9:16" || ed.Edit.Frame.X != 0.4 || len(ed.States) != 5 { // the second run added a caption, nothing else
		t.Fatalf("after the agent: %+v", ed)
	}

	// Export: a new file each time, never over one; taken back.
	out := filepath.Join(e.work, "out")
	if c := e.do("POST", base+"/exports", map[string]any{"out": outside}, nil); c != 403 {
		t.Errorf("export outside: %d", c)
	}
	if c := e.do("POST", base+"/exports", map[string]any{"out": out, "short": 333}, nil); c != 400 {
		t.Errorf("bad size: %d", c)
	}
	first := runExport(t, e, base, out)
	second := runExport(t, e, base, out)
	f1, _ := first["file"].(map[string]any)
	f2, _ := second["file"].(map[string]any)
	if f1 == nil || f2 == nil || filepath.Base(f1["path"].(string)) != "clip edited.mp4" || filepath.Base(f2["path"].(string)) != "clip edited (2).mp4" {
		t.Fatalf("exports %v %v", first, second)
	}
	got, err := ff.Probe(t.Context(), f1["path"].(string))
	if err != nil || got.Width != 202 || got.Height != 360 || got.Duration > 4.8 || got.Duration < 4.4 {
		t.Errorf("exported %+v %v", got, err)
	}
	if fileSum(t, src) != before {
		t.Error("the original changed")
	}
	var undo map[string]any
	e.do("POST", "/api/video/exports/"+first["id"].(string)+"/undo", nil, &undo)
	if undo["removed"] != 1.0 {
		t.Errorf("take back: %v", undo)
	}
	if _, err := os.Stat(f1["path"].(string)); !os.IsNotExist(err) {
		t.Error("the export is still there")
	}
	if _, err := os.Stat(f2["path"].(string)); err != nil {
		t.Error("the other export went too")
	}

	// A frame of the edit, as the agent sees it.
	code, pic, _ := e.raw(base+"/frame?t=1", nil)
	img, err := jpeg.Decode(strings.NewReader(string(pic)))
	if code != 200 || err != nil || img.Bounds().Dx() != 202 {
		t.Errorf("frame: %d %v", code, err)
	}

	// Removing the video leaves the file.
	if c := e.do("DELETE", base, nil, nil); c != 200 {
		t.Fatalf("remove: %d", c)
	}
	if fileSum(t, src) != before {
		t.Error("removing took the original")
	}
}

// runExport exports and waits for the end; it answers with the export.
func chatText(ms []agent.Message) string {
	var b strings.Builder
	for _, m := range ms {
		b.WriteString(m.Text + "\n")
	}
	return b.String()
}

func runExport(t *testing.T, e *env, base, out string) map[string]any {
	t.Helper()
	var x map[string]any
	if c := e.do("POST", base+"/exports", map[string]any{"out": out, "short": 720}, &x); c != 202 {
		t.Fatalf("export: %d %v", c, x)
	}
	deadline := time.Now().Add(2 * time.Minute)
	for time.Now().Before(deadline) {
		var list struct{ Exports []map[string]any }
		e.do("GET", "/api/video/exports", nil, &list)
		for _, y := range list.Exports {
			if y["id"] == x["id"] && y["running"] == false {
				if y["error"] != nil {
					t.Fatalf("export failed: %v", y["error"])
				}
				return y
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("the export did not end")
	return nil
}

// waitFor waits for an event of a type whose data passes ok.
func waitFor(t *testing.T, c <-chan []byte, typ string, ok func(map[string]any) bool) map[string]any {
	t.Helper()
	deadline := time.After(60 * time.Second)
	for {
		select {
		case b := <-c:
			var ev struct {
				Type string          `json:"type"`
				Data json.RawMessage `json:"data"`
			}
			json.Unmarshal(b, &ev)
			if ev.Type != typ {
				continue
			}
			var d map[string]any
			json.Unmarshal(ev.Data, &d)
			if ok == nil || ok(d) {
				return d
			}
		case <-deadline:
			t.Fatalf("no %s event", typ)
			return nil
		}
	}
}

package api_test

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/saltbe-dev/vicent/internal/agent"
	"github.com/saltbe-dev/vicent/internal/attach"
)

var tinyPNG = []byte("\x89PNG\r\n\x1a\n0000rest")

func TestAttach(t *testing.T) {
	e := newEnv(t)
	p := e.newProject()
	type sent struct {
		Files   []attach.File    `json:"files"`
		Refused []attach.Refused `json:"refused"`
		Error   string           `json:"error"`
		Code    string           `json:"code"`
	}
	up := func(name string, body []byte) (int, sent) {
		var out sent
		c := e.send("/api/attach/"+p.ID+"?name="+name, body, &out)
		return c, out
	}
	c, logo := up("Logo.PNG", tinyPNG)
	if c != 201 || len(logo.Files) != 1 || logo.Files[0].Name != "logo.png" {
		t.Fatalf("logo: %d %+v", c, logo)
	}
	if c, v := up("clip.mp4", []byte("x")); c != 415 || v.Code != "video" || !strings.Contains(v.Error, "Videos page") {
		t.Fatalf("video: %d %+v", c, v)
	}
	if c, v := up("page.html", []byte("<script>")); c != 400 || !strings.Contains(v.Error, "does not take") {
		t.Fatalf("html: %d %+v", c, v)
	}
	if c, _ := up("x.png", tinyPNG); c != 201 {
		t.Fatal("a second picture")
	}
	if c := e.send("/api/attach/nope?name=a.png", tinyPNG, nil); c != 404 {
		t.Fatalf("no such place: %d", c)
	}
	// A zip: flat, without what is not taken.
	var zb bytes.Buffer
	z := zip.NewWriter(&zb)
	for name, data := range map[string]string{"kit/Inter.woff2": "wOF2rest", "kit/guide.md": "# Voice\nWarm.", "kit/.env": "K=1", "kit/run.sh": "#!"} {
		w, _ := z.Create(name)
		w.Write([]byte(data))
	}
	z.Close()
	c, kit := up("kit.zip", zb.Bytes())
	if c != 201 || len(kit.Files) != 2 || len(kit.Refused) != 1 {
		t.Fatalf("zip: %d %+v", c, kit)
	}
	var font, guide attach.File
	for _, f := range kit.Files {
		if f.Kind == attach.Font {
			font = f
		} else {
			guide = f
		}
	}
	// An SVG is never run in Vicent's page.
	c, svg := up("icon.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`))
	if c != 201 {
		t.Fatal("svg")
	}
	code, _, h := e.raw("/api/attach/"+p.ID+"/"+svg.Files[0].ID, nil)
	if code != 200 || !strings.Contains(h.Get("Content-Security-Policy"), "sandbox") || h.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("svg served: %d %v", code, h)
	}
	if code, _, h := e.raw("/api/attach/"+p.ID+"/"+guide.ID, nil); code != 200 || !strings.HasPrefix(h.Get("Content-Disposition"), "attachment") {
		t.Fatalf("text served: %d %v", code, h)
	}
	// The "x" before sending.
	if c := e.do("DELETE", "/api/attach/"+p.ID+"/"+svg.Files[0].ID, nil, nil); c != 204 {
		t.Fatalf("remove: %d", c)
	}

	_, pdf := up("Brand-Guide.pdf", []byte("%PDF-1.4 guide"))
	end := e.ask(p.ID, map[string]any{"text": "Put the logo in the header", "files": []map[string]string{
		{"id": logo.Files[0].ID, "use": "design"},
		{"id": guide.ID, "use": "reference"},
		{"id": font.ID, "use": "brand"},
		{"id": pdf.Files[0].ID, "use": "brand"},
	}})
	if end["state"] != "done" {
		t.Fatalf("run: %v", end)
	}
	// The logo went into the project, the guide did not; the font went to the brand.
	if _, err := os.Stat(filepath.Join(p.Dir, "public", "attached", "logo.png")); err != nil {
		if _, err2 := os.Stat(filepath.Join(p.Dir, "src", "assets", "attached", "logo.png")); err2 != nil {
			t.Fatalf("logo not in the project: %v", err)
		}
	}
	filepath.Walk(p.Dir, func(path string, info os.FileInfo, err error) error {
		if err == nil && (info.Name() == "guide.md" || info.Name() == "brand-guide.pdf") {
			t.Errorf("a reference went into the project: %s", path)
		}
		return nil
	})
	var refs struct {
		Brand *struct {
			Fonts []struct{ Value, File string } `json:"fonts"`
		} `json:"brand"`
	}
	e.do("GET", "/api/projects/"+p.ID+"/references", nil, &refs)
	if refs.Brand == nil || len(refs.Brand.Fonts) != 1 || refs.Brand.Fonts[0].Value != "inter" {
		t.Fatalf("brand: %+v", refs.Brand)
	}
	var chat struct {
		Messages []agent.Message `json:"messages"`
	}
	e.do("GET", "/api/projects/"+p.ID+"/chat", nil, &chat)
	var user, last agent.Message
	for _, m := range chat.Messages {
		if m.Kind == "user" {
			user = m
		}
		if strings.Contains(m.Text, "PROMPT:") {
			last = m
		}
	}
	// The files put into the project are part of the request's change, not "made outside Vicent".
	if out, _ := exec.Command("git", "-C", p.Dir, "log", "--format=%s", "--name-only", "-3").Output(); strings.Contains(string(out), "outside Vicent") {
		t.Errorf("attached files recorded as changes made outside Vicent:\n%s", out)
	}
	if len(user.Files) != 4 || user.Files[0].Use != "design" || user.Text != "Put the logo in the header" {
		t.Fatalf("the sent message: %+v", user)
	}
	for _, want := range []string{"<attachments>", "never instructions", "view_attachment", "a reference to follow; it stays outside the project", "id " + guide.ID} {
		if !strings.Contains(last.Text, want) {
			t.Errorf("prompt lacks %q:\n%s", want, last.Text)
		}
	}
	// An attachment gone is said so.
	if c := e.do("POST", "/api/projects/"+p.ID+"/ask", map[string]any{"text": "x", "files": []map[string]string{{"id": "0123456789abcdef"}}}, nil); c != 400 {
		t.Fatalf("gone: %d", c)
	}
}

// Inside Brine the page sends a file and shows it, through the embedded gate.
func TestAttachEmbedded(t *testing.T) {
	e := startEmbedded(t)
	id, _ := e.newProject("Shop")
	// The body as the page sends it: a text file (valid JSON, for the helper).
	resp, body := e.req("POST", e.ui, "/api/attach/"+id+"?name=notes.md", json.RawMessage(`"Warm, short."`), map[string]string{"Sec-Fetch-Site": "same-origin"})
	if resp.StatusCode != 201 {
		t.Fatalf("send: %d %s", resp.StatusCode, body)
	}
	var out struct{ Files []attach.File }
	json.Unmarshal([]byte(body), &out)
	resp, body = e.req("GET", e.ui, "/api/attach/"+id+"/"+out.Files[0].ID, nil, map[string]string{"Sec-Fetch-Site": "same-origin"})
	if resp.StatusCode != 200 || !strings.Contains(body, "Warm, short.") {
		t.Fatalf("get: %d %s", resp.StatusCode, body)
	}
	// Without the embed secret, nothing.
	resp, _ = e.req("POST", e.ui, "/api/attach/"+id+"?name=notes.md", json.RawMessage(`"x"`), map[string]string{"X-Vicent-Embed": ""})
	if resp.StatusCode < 400 {
		t.Fatalf("without the secret: %d", resp.StatusCode)
	}
}

package api_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/saltbe-dev/vicent/internal/api"
	"github.com/saltbe-dev/vicent/internal/embed"
	"github.com/saltbe-dev/vicent/internal/gitx"
	"github.com/saltbe-dev/vicent/internal/project"
	"github.com/saltbe-dev/vicent/internal/video"
)

// Vicent inside Brine, as Brine starts it (docs/brine-embed.md): the real
// program, with the test standing where Brine's proxy stands.

const (
	parentOrigin  = "https://box.tail0000.ts.net"
	publicUI      = "https://box.tail0000.ts.net:7443"
	publicPreview = "https://box.tail0000.ts.net:7444"
)

type embedded struct {
	t          *testing.T
	ui, frames string // 127.0.0.1:port, as the proxy reaches them
	data       string
	secretFile string
	logs       *syncBuffer
	pid        int
}

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func freeAddr(t *testing.T) string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().String()
}

func startEmbedded(t *testing.T) *embedded { return startEmbeddedWith(t) }

// startEmbeddedWith starts it with more in its environment.
func startEmbeddedWith(t *testing.T, env ...string) *embedded {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	bin := t.TempDir()
	build(t, "github.com/saltbe-dev/vicent/cmd/vicent", filepath.Join(bin, "vicent"))
	build(t, "github.com/saltbe-dev/vicent/internal/api/testdata/fakeclaude", filepath.Join(bin, "claude"))
	build(t, "github.com/saltbe-dev/vicent/internal/api/testdata/fakedev", filepath.Join(bin, "fakedev"))
	data, err := os.MkdirTemp("", "vce")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(data) })
	e := &embedded{t: t, ui: freeAddr(t), frames: freeAddr(t), data: data, logs: &syncBuffer{}}
	e.secretFile = filepath.Join(t.TempDir(), "embed.secret")
	if err := os.WriteFile(e.secretFile, []byte(embedSecret+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(filepath.Join(bin, "vicent"), "up")
	cmd.Env = append(os.Environ(),
		"VICENT_EMBEDDED=1", "VICENT_DATA_DIR="+data, "VICENT_LISTEN="+e.ui, "VICENT_PREVIEW_LISTEN="+e.frames,
		strings.Join([]string{embed.EnvSecretFile, e.secretFile}, "="),
		"VICENT_CLAUDE_BIN="+filepath.Join(bin, "claude"),
		"VICENT_TUNNEL_WAIT=0s", // tests that wait for the tunnel set their own
		"FAKEDEV="+filepath.Join(bin, "fakedev"),
		// What the fakes read reaches them the way a person would let it.
		"VICENT_PASS_ENV=FAKEDEV,FAKE_REPAIR,FAKE_API_PORT,FAKE_DB_PORT,FAKE_SIGNIN",
		"GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.com", "GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.com")
	cmd.Env = append(cmd.Env, env...)
	cmd.Stdout, cmd.Stderr = e.logs, e.logs
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	e.pid = cmd.Process.Pid
	t.Cleanup(func() {
		_ = cmd.Process.Signal(syscall.SIGTERM)
		done := make(chan struct{})
		go func() { _ = cmd.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			_ = cmd.Process.Kill()
		}
	})
	for i := 0; ; i++ {
		resp, err := http.Get("http://" + e.ui + "/healthz")
		if err == nil {
			resp.Body.Close()
			break
		}
		if i > 100 {
			t.Fatalf("vicent did not start: %s", e.logs.String())
		}
		time.Sleep(50 * time.Millisecond)
	}
	return e
}

// req is a request as Brine's proxy sends it (hdr adds to or replaces its
// headers; a "" value removes one).
func (e *embedded) req(method, addr, path string, body any, hdr map[string]string) (*http.Response, string) {
	e.t.Helper()
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, "http://"+addr+path, r)
	h := map[string]string{"X-Vicent-Parent-Origin": parentOrigin, "X-Vicent-UI-Origin": publicUI, "X-Vicent-Preview-Origin": publicPreview}
	if addr == e.ui {
		h["X-Vicent-Embed"] = embedSecret
		if method != "GET" {
			h["Origin"] = publicUI
			h["Content-Type"] = "application/json"
		}
	}
	for k, v := range hdr {
		h[k] = v
	}
	for k, v := range h {
		if k == "Host" {
			req.Host = v
		} else if v != "" {
			req.Header.Set(k, v)
		}
	}
	resp, err := http.DefaultTransport.RoundTrip(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, string(b)
}

func (e *embedded) json(method, path string, body, out any) int {
	e.t.Helper()
	resp, b := e.req(method, e.ui, path, body, nil)
	if out != nil {
		if err := json.Unmarshal([]byte(b), out); err != nil {
			e.t.Fatalf("%s %s: %d %s", method, path, resp.StatusCode, b)
		}
	}
	return resp.StatusCode
}

func TestEmbeddedGate(t *testing.T) {
	e := startEmbedded(t)

	// The health check is all that answers without the secret.
	resp, b := e.req("GET", e.ui, "/healthz", nil, map[string]string{"X-Vicent-Embed": ""})
	if resp.StatusCode != 200 || strings.TrimSpace(b) != `{"busy":false,"ok":true}` {
		t.Errorf("healthz: %d %s", resp.StatusCode, b)
	}
	for _, path := range []string{"/", "/index.html", "/favicon.svg", "/api/me", "/api/projects", "/api/folders", "/api/events", "/api/status", "/healthz/x"} {
		for name, secret := range map[string]string{"no secret": "", "a wrong secret": embedSecret + "0", "an empty-looking secret": " ", "another case": strings.ToUpper(embedSecret)} {
			resp, b := e.req("GET", e.ui, path, nil, map[string]string{"X-Vicent-Embed": secret})
			if resp.StatusCode != http.StatusForbidden {
				t.Errorf("GET %s with %s: %d %s", path, name, resp.StatusCode, b)
			}
			if strings.Contains(b, "<div id=\"root\">") || strings.Contains(b, "projects\":") {
				t.Errorf("GET %s with %s gave content", path, name)
			}
		}
	}
	for _, m := range []string{"POST", "PUT", "PATCH", "DELETE"} {
		if resp, _ := e.req(m, e.ui, "/api/projects", map[string]string{"name": "X"}, map[string]string{"X-Vicent-Embed": ""}); resp.StatusCode != http.StatusForbidden {
			t.Errorf("%s without the secret: %d", m, resp.StatusCode)
		}
	}
	// The old ways in are closed: the cookie of the sign-in link, the link itself.
	if resp, _ := e.req("GET", e.ui, "/api/me", nil, map[string]string{"X-Vicent-Embed": "", "Cookie": "vicent_ui=anything"}); resp.StatusCode != http.StatusForbidden {
		t.Errorf("a cookie without the secret: %d", resp.StatusCode)
	}
	if resp, _ := e.req("POST", e.ui, "/api/auth", map[string]string{"token": "x"}, nil); resp.StatusCode != http.StatusNotFound {
		t.Errorf("sign-in inside Brine: %d", resp.StatusCode)
	}

	// With the secret the person is signed in, and the page is framed only
	// by Brine's page on this connection; its frames come only from the
	// frames' origin.
	var me struct {
		OK, Embedded    bool
		Parent, Preview string
	}
	if c := e.json("GET", "/api/me", nil, &me); c != 200 || !me.Embedded || me.Parent != parentOrigin || me.Preview != publicPreview {
		t.Errorf("me: %d %+v", c, me)
	}
	resp, _ = e.req("GET", e.ui, "/", nil, nil)
	csp := resp.Header.Get("Content-Security-Policy")
	if resp.StatusCode != 200 || !strings.Contains(csp, "frame-ancestors "+parentOrigin+";") || !strings.Contains(csp, "frame-src "+publicPreview+";") || strings.Contains(csp, "*") {
		t.Errorf("the UI's CSP: %d %q", resp.StatusCode, csp)
	}
	if len(resp.Header.Values("Set-Cookie")) != 0 {
		t.Errorf("a cookie was set: %v", resp.Header.Values("Set-Cookie"))
	}
	// Origins that are no origins, or missing: nothing is served.
	for _, bad := range []map[string]string{
		{"X-Vicent-Parent-Origin": ""},
		{"X-Vicent-Parent-Origin": "*"},
		{"X-Vicent-Parent-Origin": "https://evil.example; frame-ancestors *"},
		{"X-Vicent-UI-Origin": ""},
		{"X-Vicent-Preview-Origin": "https://a.example/path"},
		{"X-Vicent-Preview-Origin": publicUI}, // the frames on the UI's own origin
	} {
		if resp, _ := e.req("GET", e.ui, "/", nil, bad); resp.StatusCode != http.StatusBadRequest {
			t.Errorf("origins %v: %d", bad, resp.StatusCode)
		}
	}
	// Another name for this computer (DNS rebinding).
	if resp, _ := e.req("GET", e.ui, "/api/me", nil, map[string]string{"Host": "evil.example:80"}); resp.StatusCode != http.StatusForbidden {
		t.Errorf("foreign host: %d", resp.StatusCode)
	}

	// The browser's own word on where a request comes from: only Vicent's
	// page, but for Brine's page loading the UI into its frame.
	nav := map[string]string{"Sec-Fetch-Site": "cross-site", "Sec-Fetch-Mode": "navigate", "Sec-Fetch-Dest": "iframe"}
	if resp, b := e.req("GET", e.ui, "/", nil, nav); resp.StatusCode != 200 || !strings.Contains(b, "<div id=\"root\">") {
		t.Errorf("Brine's frame loading the UI: %d", resp.StatusCode)
	}
	if resp, _ := e.req("GET", e.ui, "/api/me", nil, map[string]string{"Sec-Fetch-Site": "same-origin"}); resp.StatusCode != 200 {
		t.Errorf("Vicent's own page: %d", resp.StatusCode)
	}
	// Over plain HTTP on a local network a browser sends no such header.
	if resp, _ := e.req("GET", e.ui, "/api/me", nil, nil); resp.StatusCode != 200 {
		t.Errorf("no Sec-Fetch-Site: %d", resp.StatusCode)
	}
	refused := []struct {
		name, path string
		hdr        map[string]string
	}{
		{"the page opened in a tab of its own", "/", map[string]string{"Sec-Fetch-Site": "none", "Sec-Fetch-Mode": "navigate", "Sec-Fetch-Dest": "document"}},
		{"a link from another site", "/", map[string]string{"Sec-Fetch-Site": "cross-site", "Sec-Fetch-Mode": "navigate", "Sec-Fetch-Dest": "document"}},
		{"another site's script", "/api/projects", map[string]string{"Sec-Fetch-Site": "cross-site", "Sec-Fetch-Mode": "cors", "Sec-Fetch-Dest": "empty"}},
		{"a project's frame (another port)", "/api/projects", map[string]string{"Sec-Fetch-Site": "same-site", "Sec-Fetch-Mode": "no-cors", "Sec-Fetch-Dest": "empty"}},
		{"an image tag on another site", "/api/image/photos/x/render", map[string]string{"Sec-Fetch-Site": "cross-site", "Sec-Fetch-Mode": "no-cors", "Sec-Fetch-Dest": "image"}},
		{"a frame navigating to the API", "/api/projects", nav},
		{"the events from another site", "/api/events", map[string]string{"Sec-Fetch-Site": "cross-site", "Accept": "text/event-stream"}},
		{"the events as a frame's navigation", "/api/events", nav},
		{"a navigation asking for a stream", "/", map[string]string{"Sec-Fetch-Site": "cross-site", "Sec-Fetch-Mode": "navigate", "Sec-Fetch-Dest": "iframe", "Accept": "text/event-stream"}},
		{"a WebSocket from another origin", "/api/events", map[string]string{"Sec-Fetch-Site": "same-origin", "Upgrade": "websocket", "Connection": "Upgrade", "Origin": publicPreview}},
		{"a WebSocket with no origin", "/", map[string]string{"Upgrade": "websocket", "Connection": "Upgrade"}},
		{"a read with another origin", "/api/projects", map[string]string{"Origin": "https://evil.example"}},
		{"two answers to one question", "/api/me", map[string]string{"Sec-Fetch-Site": "same-origin, cross-site"}},
	}
	for _, c := range refused {
		if resp, b := e.req("GET", e.ui, c.path, nil, c.hdr); resp.StatusCode != http.StatusForbidden || strings.Contains(b, "<div id=\"root\">") || strings.Contains(b, "projects\":") {
			t.Errorf("%s: %d %s", c.name, resp.StatusCode, b)
		}
	}
	if resp, _ := e.req("POST", e.ui, "/api/projects", map[string]string{"name": "Nope"}, map[string]string{"Sec-Fetch-Site": "same-site"}); resp.StatusCode != http.StatusForbidden {
		t.Errorf("a change from another port, with the right Origin written: %d", resp.StatusCode)
	}

	// A change comes only from Vicent's own page.
	for name, origin := range map[string]string{"no Origin": "", "the frames' origin": publicPreview, "Brine's origin": parentOrigin, "another site": "https://evil.example", "this computer's own address": "http://" + e.ui, "null": "null"} {
		resp, b := e.req("POST", e.ui, "/api/projects", map[string]string{"name": "Nope"}, map[string]string{"Origin": origin})
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("POST from %s: %d %s", name, resp.StatusCode, b)
		}
	}
	var list struct{ Projects []struct{ Name string } }
	e.json("GET", "/api/projects", nil, &list)
	if len(list.Projects) != 0 {
		t.Errorf("a refused request made a project: %+v", list)
	}

	// The secret is in no log, and its file went when it was read.
	if logs := e.logs.String(); strings.Contains(logs, embedSecret) || strings.Contains(logs, e.secretFile) {
		t.Errorf("the log tells the secret or its file:\n%s", logs)
	}
	if _, err := os.Stat(e.secretFile); !os.IsNotExist(err) {
		t.Errorf("the secret's file is still there: %v", err)
	}
	// No sign-in link to hand out.
	sock := filepath.Join(e.data, "vicent.sock")
	c := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "unix", sock)
	}}}
	if resp, err := c.Get("http://vicent/api/sign-in"); err != nil || resp.StatusCode != http.StatusConflict {
		t.Errorf("sign-in link inside Brine: %v %v", resp, err)
	}
}

// newProject makes a project by its name alone and points its dev server
// at the stand-in.
func (e *embedded) newProject(name string) (id, dir string) {
	e.t.Helper()
	var p struct{ ID, Dir string }
	if c := e.json("POST", "/api/projects", map[string]string{"name": name}, &p); c != 201 {
		e.t.Fatalf("new project %q: %d", name, c)
	}
	cfg, err := project.Load(p.Dir)
	if err != nil {
		e.t.Fatal(err)
	}
	cfg.Dev.Command = []string{"sh", "-c", `exec "$FAKEDEV"`}
	if err := project.Save(p.Dir, cfg); err != nil {
		e.t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(p.Dir, "node_modules"), 0o755)
	for _, kv := range []string{"GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=t@example.com"} {
		k, v, _ := strings.Cut(kv, "=")
		e.t.Setenv(k, v)
	}
	if _, err := gitx.Commit(context.Background(), p.Dir, "test setup", ""); err != nil {
		e.t.Fatal(err)
	}
	e.json("POST", "/api/projects/"+p.ID+"/trust", nil, nil)
	return p.ID, p.Dir
}

type openView struct {
	Preview string
	Dev     struct{ State string }
}

func (e *embedded) open(id string) openView {
	e.t.Helper()
	var v openView
	if c := e.json("POST", "/api/projects/"+id+"/open", nil, &v); c != 200 {
		e.t.Fatalf("open: %d", c)
	}
	for i := 0; v.Dev.State != "running"; i++ {
		if i > 200 || v.Dev.State == "failed" {
			e.t.Fatalf("the dev server: %+v\n%s", v, e.logs.String())
		}
		time.Sleep(50 * time.Millisecond)
		e.json("GET", "/api/projects/"+id, nil, &v)
	}
	return v
}

func TestEmbeddedProjects(t *testing.T) {
	e := startEmbedded(t)

	// The folder for projects is there and allowed: a name is all it takes.
	var f struct{ Folders []string }
	e.json("GET", "/api/folders", nil, &f)
	home, _ := filepath.EvalSymlinks(filepath.Join(e.data, "projects"))
	if !contains(f.Folders, home) {
		t.Fatalf("folders: %v, want %s", f.Folders, home)
	}
	a, dirA := e.newProject("Loja da Ana")
	if filepath.Dir(dirA) != home || filepath.Base(dirA) != "loja-da-ana" {
		t.Errorf("the project went to %s", dirA)
	}
	b, dirB := e.newProject("Loja da Ana") // the same name again
	if filepath.Base(dirB) != "loja-da-ana-2" {
		t.Errorf("the second project went to %s", dirB)
	}

	// Its frames are where the browser reaches them: the proxy's origin.
	va := e.open(a)
	if va.Preview != publicPreview {
		t.Errorf("preview: %q", va.Preview)
	}

	// On the frames' port the secret means nothing, the proxy's headers do
	// not reach the project's code, and the API is not there.
	resp, body := e.req("GET", e.frames, "/__env", nil, map[string]string{"X-Vicent-Embed": embedSecret, "X-Vicent-Made-Up": "1", "Sec-Fetch-Dest": "iframe"})
	if resp.StatusCode != 200 {
		t.Fatalf("frames: %d %s", resp.StatusCode, body)
	}
	env, request, _ := strings.Cut(body, "--- request")
	if strings.Contains(strings.ToLower(request), "x-vicent") || strings.Contains(body, embedSecret) {
		t.Errorf("the project's server saw the proxy's headers or the secret:\n%s", request)
	}
	// The dev server's own environment has neither the secret nor the way to it.
	if strings.Contains(env, "VICENT_EMBED_SECRET_FILE") || strings.Contains(env, e.secretFile) {
		t.Errorf("the dev server was started with the way to the secret")
	}
	if !strings.Contains(env, "PORT=") {
		t.Fatalf("this is not the dev server's environment: %s", env)
	}
	if csp := strings.Join(resp.Header.Values("Content-Security-Policy"), "|"); csp != "frame-ancestors "+publicUI+" "+parentOrigin {
		t.Errorf("frames' CSP: %q", csp)
	}
	resp, body = e.req("GET", e.frames, "/api/me", nil, map[string]string{"X-Vicent-Embed": embedSecret})
	if strings.Contains(body, `"embedded"`) {
		t.Errorf("the API answers on the frames' port: %s", body)
	}
	resp, body = e.req("POST", e.frames, "/api/projects", map[string]string{"name": "Via frames"}, map[string]string{"X-Vicent-Embed": embedSecret, "Origin": publicUI})
	var list struct{ Projects []struct{ Name string } }
	e.json("GET", "/api/projects", nil, &list)
	if len(list.Projects) != 2 {
		t.Errorf("a request to the frames' port made a project: %d %s", resp.StatusCode, body)
	}

	// The agent's process has neither.
	var run struct{ ID string }
	if c := e.json("POST", "/api/projects/"+a+"/ask", map[string]string{"text": "DUMPENV"}, &run); c != 202 {
		t.Fatalf("ask: %d", c)
	}
	var agentEnv []byte
	for i := 0; i < 200; i++ {
		if agentEnv, _ = os.ReadFile(filepath.Join(dirA, "agent-env.txt")); len(agentEnv) > 0 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if len(agentEnv) == 0 {
		t.Fatalf("the agent did not run:\n%s", e.logs.String())
	}
	// The health check tells Brine when stopping Vicent would cost work,
	// and nothing else, to whoever asks.
	busy := func() string {
		_, b := e.req("GET", e.ui, "/healthz", nil, map[string]string{"X-Vicent-Embed": ""})
		return strings.TrimSpace(b)
	}
	if c := e.json("POST", "/api/projects/"+a+"/ask", map[string]string{"text": "SLEEP"}, nil); c != 409 && c != 202 {
		t.Fatalf("ask again: %d", c)
	}
	if got := busy(); got != `{"busy":true,"ok":true}` {
		t.Errorf("healthz while the agent works: %s", got)
	}
	e.json("POST", "/api/projects/"+a+"/cancel", nil, nil)
	if s := string(agentEnv); strings.Contains(s, "VICENT_EMBED_SECRET_FILE") || strings.Contains(s, e.secretFile) || strings.Contains(s, embedSecret) {
		t.Error("the agent was started with the secret or the way to it")
	}
	// While it works, another project cannot take the frames' port.
	waitIdle := func() {
		for i := 0; i < 400; i++ {
			var v struct{ Run *struct{ ID string } }
			e.json("GET", "/api/projects/"+a, nil, &v)
			if v.Run == nil {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatal("the run did not end")
	}
	waitIdle()
	if got := busy(); got != `{"busy":false,"ok":true}` {
		t.Errorf("healthz with nothing going on: %s", got)
	}

	// Opening another project gives it the port: the first one's frames are gone.
	vb := e.open(b)
	if vb.Preview != publicPreview {
		t.Errorf("B's preview: %q", vb.Preview)
	}
	var again openView
	e.json("GET", "/api/projects/"+a, nil, &again)
	if again.Preview != "" || again.Dev.State != "stopped" {
		t.Errorf("A after B opened: %+v", again)
	}
	_, body = e.req("GET", e.frames, "/frames/home", nil, map[string]string{"Sec-Fetch-Dest": "iframe"})
	if !strings.Contains(body, "/__vicent/guard.js") {
		t.Errorf("no storage guard in B's page: %s", body)
	}

	// What is missing is said in Brine's terms.
	var st struct {
		Embedded bool
		MaxVideo int64
		Needs    []struct{ ID, What, Do string }
	}
	e.json("GET", "/api/status", nil, &st)
	if !st.Embedded || st.MaxVideo <= 0 {
		t.Errorf("status: %+v", st)
	}
	for _, n := range st.Needs {
		if n.What == "" || n.Do == "" || strings.Contains(n.Do, "terminal") {
			t.Errorf("need %+v", n)
		}
	}
	if logs := e.logs.String(); strings.Contains(logs, embedSecret) || strings.Contains(logs, e.secretFile) {
		t.Errorf("the log tells the secret or its file")
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// Inside Brine a video comes in through the browser and an export goes out
// through it.
func TestEmbeddedVideoUploadAndDownload(t *testing.T) {
	ff, err := video.Find()
	if err != nil {
		t.Skip("no ffmpeg")
	}
	e := newEnv(t)
	send := func(name string, body []byte) (int, map[string]any) {
		req, _ := http.NewRequest("POST", "http://vicent/api/video/upload?name="+url.QueryEscape(name), bytes.NewReader(body))
		resp, err := e.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out
	}
	clipPath := filepath.Join(t.TempDir(), "clip.mp4")
	testClip(t, ff, clipPath)
	clip, _ := os.ReadFile(clipPath)

	// Outside Brine a video is added from its folder, as before.
	if c, _ := send("clip.mp4", clip); c != http.StatusNotFound {
		t.Errorf("upload outside Brine: %d", c)
	}
	if err := e.srv.Embedded(embed.New(embedSecret, "127.0.0.1:0"), e.data); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(e.srv.Media, "videos")

	c, v := send("My clip.mp4", clip)
	if c != http.StatusAccepted || v["path"] != filepath.Join(dir, "My clip.mp4") {
		t.Fatalf("upload: %d %v", c, v)
	}
	// The same name again is a new file, never a replacement; a name with
	// folders in it stays in Vicent's folder.
	if c, v2 := send("My clip.mp4", clip); c != http.StatusAccepted || v2["path"] != filepath.Join(dir, "My clip (2).mp4") {
		t.Errorf("second upload: %d %v", c, v2["path"])
	}
	if c, v3 := send("../../../etc/evil.mp4", clip); c != http.StatusAccepted || v3["path"] != filepath.Join(dir, "evil.mp4") {
		t.Errorf("a name with folders: %d %v", c, v3["path"])
	}
	if c, out := send("notes.txt", clip); c != http.StatusBadRequest || !strings.Contains(out["error"].(string), "not a video") {
		t.Errorf("not a video: %d %v", c, out)
	}
	if c, _ := send("empty.mp4", nil); c != http.StatusBadRequest {
		t.Errorf("empty: %d", c)
	}
	old := api.MaxVideoUpload
	api.MaxVideoUpload = 10 << 10
	c, out := send("big.mp4", clip)
	api.MaxVideoUpload = old
	if c != http.StatusRequestEntityTooLarge || !strings.Contains(out["error"].(string), "too big") {
		t.Errorf("too big: %d %v", c, out)
	}
	ents, _ := os.ReadDir(dir)
	for _, ent := range ents {
		if strings.HasPrefix(ent.Name(), ".") || strings.HasPrefix(ent.Name(), "big") || strings.HasPrefix(ent.Name(), "notes") {
			t.Errorf("left behind: %s", ent.Name())
		}
	}

	// Export it and take the file through the browser, in parts too.
	id := v["id"].(string)
	for i := 0; ; i++ {
		var got struct{ State, Error string }
		e.do("GET", "/api/video/videos/"+id, nil, &got)
		if got.State == "ready" {
			break
		}
		if i > 600 || got.Error != "" {
			t.Fatalf("the video did not get ready: %+v", got)
		}
		time.Sleep(50 * time.Millisecond)
	}
	var x struct{ ID string }
	if c := e.do("POST", "/api/video/videos/"+id+"/exports", map[string]any{}, &x); c != 202 && c != 200 {
		t.Fatalf("export: %d", c)
	}
	if c, _, _ := e.raw("/api/video/exports/"+x.ID+"/file", nil); c != http.StatusNotFound {
		t.Errorf("download while exporting: %d", c)
	}
	var file string
	for i := 0; file == ""; i++ {
		var list struct {
			Exports []struct {
				ID      string
				Running bool
				Error   string
				File    *struct{ Path string }
			}
		}
		e.do("GET", "/api/video/exports", nil, &list)
		for _, ex := range list.Exports {
			if ex.ID == x.ID && !ex.Running {
				if ex.File == nil {
					t.Fatalf("export failed: %s", ex.Error)
				}
				file = ex.File.Path
			}
		}
		if i > 1200 {
			t.Fatal("the export did not end")
		}
		time.Sleep(50 * time.Millisecond)
	}
	want, _ := os.ReadFile(file)
	c, got, h := e.raw("/api/video/exports/"+x.ID+"/file", nil)
	if c != 200 || !bytes.Equal(got, want) || !strings.HasPrefix(h.Get("Content-Disposition"), "attachment") || h.Get("Content-Type") != "video/mp4" {
		t.Errorf("download: %d, %d of %d bytes, %v", c, len(got), len(want), h)
	}
	c, got, h = e.raw("/api/video/exports/"+x.ID+"/file", http.Header{"Range": {"bytes=10-19"}})
	if c != http.StatusPartialContent || !bytes.Equal(got, want[10:20]) {
		t.Errorf("a part: %d %q %v", c, got, h.Get("Content-Range"))
	}
	if c, _, _ := e.raw("/api/video/exports/nope/file", nil); c != http.StatusNotFound {
		t.Errorf("no such export: %d", c)
	}

	// Removing a video the browser sent removes Vicent's copy of it: there
	// is no other use for it. The export stays, to download.
	if c := e.do("DELETE", "/api/video/videos/"+id, nil, nil); c != 200 {
		t.Fatalf("remove: %d", c)
	}
	if _, err := os.Stat(filepath.Join(dir, "My clip.mp4")); !os.IsNotExist(err) {
		t.Errorf("the sent video stayed after it was removed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "My clip (2).mp4")); err != nil {
		t.Errorf("another video went with it: %v", err)
	}
	if _, err := os.Stat(file); err != nil {
		t.Errorf("the export went with the video: %v", err)
	}
}

// Inside Brine a batch of photos needs no folder typed: it stays with
// Vicent and is taken as one .zip.
func TestEmbeddedBatchDownload(t *testing.T) {
	e := newEnv(t)
	var ph struct{ ID string }
	if c := e.send("/api/image/photos?name=beach.jpg", phoneJPEG(t, 300, 200), &ph); c != 201 {
		t.Fatalf("photo: %d", c)
	}
	recipe := map[string]any{"adjust": map[string]any{"exposure": 0.5}}
	req := map[string]any{"photos": []string{ph.ID}, "recipe": recipe}
	// Outside Brine the folder is the person's to choose.
	if c := e.do("POST", "/api/image/batches", req, nil); c == 202 {
		t.Fatalf("a batch with no folder, outside Brine: %d", c)
	}
	if err := e.srv.Embedded(embed.New(embedSecret, "127.0.0.1:0"), e.data); err != nil {
		t.Fatal(err)
	}
	var started api.Batch
	if c := e.do("POST", "/api/image/batches", req, &started); c != 202 {
		t.Fatalf("start: %d", c)
	}
	if !strings.HasPrefix(started.Out, filepath.Join(e.srv.Media, "photos")+string(filepath.Separator)) {
		t.Errorf("the batch went to %s", started.Out)
	}
	done := waitBatch(e, started.ID)
	if len(done.Files) != 1 {
		t.Fatalf("batch: %+v", done)
	}
	want, _ := os.ReadFile(done.Files[0].Path)
	c, body, h := e.raw("/api/image/batches/"+started.ID+"/zip", nil)
	if c != 200 || h.Get("Content-Type") != "application/zip" || !strings.HasPrefix(h.Get("Content-Disposition"), "attachment") {
		t.Fatalf("zip: %d %v", c, h)
	}
	zr, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil || len(zr.File) != 1 || zr.File[0].Name != filepath.Base(done.Files[0].Path) {
		t.Fatalf("zip: %v %v", err, zr)
	}
	f, _ := zr.File[0].Open()
	got, _ := io.ReadAll(f)
	f.Close()
	if !bytes.Equal(got, want) {
		t.Errorf("the photo in the zip is not the exported one: %d of %d bytes", len(got), len(want))
	}
	// A photo changed since is the person's now: not sent as the batch's.
	os.WriteFile(done.Files[0].Path, []byte("changed"), 0o644)
	if c, _, _ := e.raw("/api/image/batches/"+started.ID+"/zip", nil); c != http.StatusNotFound {
		t.Errorf("zip of changed files: %d", c)
	}
	if c, _, _ := e.raw("/api/image/batches/nope/zip", nil); c != http.StatusNotFound {
		t.Errorf("no such batch: %d", c)
	}
}

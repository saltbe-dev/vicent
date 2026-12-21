package api_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"image/png"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	pdfapi "github.com/pdfcpu/pdfcpu/pkg/api"

	"github.com/saltbe-dev/vicent/internal/agent"
	"github.com/saltbe-dev/vicent/internal/api"
	"github.com/saltbe-dev/vicent/internal/devserver"
	"github.com/saltbe-dev/vicent/internal/events"
	"github.com/saltbe-dev/vicent/internal/gitx"
	"github.com/saltbe-dev/vicent/internal/paths"
	"github.com/saltbe-dev/vicent/internal/project"
	"github.com/saltbe-dev/vicent/internal/shot"
	"github.com/saltbe-dev/vicent/internal/state"
	"github.com/saltbe-dev/vicent/internal/tokens"
	"github.com/saltbe-dev/vicent/internal/video"
)

type env struct {
	t      *testing.T
	srv    *api.Server
	hub    *events.Hub
	client *http.Client
	work   string
	data   string
	bin    string
}

func build(t *testing.T, pkg, out string) {
	t.Helper()
	cmd := exec.Command("go", "build", "-o", out, pkg)
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("build %s: %v", pkg, err)
	}
}

func newEnv(t *testing.T) *env {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	data := t.TempDir()
	// A short socket path: Unix sockets have a small limit.
	sockDir, err := os.MkdirTemp("", "vct")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(sockDir) })
	data = sockDir
	t.Setenv("VICENT_DATA_DIR", data)
	t.Setenv("VICENT_PASS_ENV", "FAKEDEV,FAKE_REPAIR,FAKE_API_PORT,FAKE_DB_PORT,FAKE_SIGNIN")
	t.Setenv("GIT_AUTHOR_NAME", "Test")
	t.Setenv("GIT_AUTHOR_EMAIL", "test@example.com")
	t.Setenv("GIT_COMMITTER_NAME", "Test")
	t.Setenv("GIT_COMMITTER_EMAIL", "test@example.com")
	bin := t.TempDir()
	build(t, "github.com/saltbe-dev/vicent/cmd/vicent", filepath.Join(bin, "vicent"))
	build(t, "github.com/saltbe-dev/vicent/internal/api/testdata/fakeclaude", filepath.Join(bin, "claude"))
	build(t, "github.com/saltbe-dev/vicent/internal/api/testdata/fakedev", filepath.Join(bin, "fakedev"))

	st, err := state.Open(paths.State(data))
	if err != nil {
		t.Fatal(err)
	}
	hub := events.New()
	runner := &agent.Runner{Bin: filepath.Join(bin, "claude"), Self: filepath.Join(bin, "vicent"), RunsDir: paths.Runs(data)}
	srv := api.New(st, hub, runner, bytes.Repeat([]byte{7}, 32), slog.New(slog.NewTextHandler(io.Discard, nil)))
	srv.Port = 7633
	srv.Shooter = &shot.Shooter{TempDir: filepath.Join(data, "tmp"), NoSandbox: os.Getenv("VICENT_BROWSER_NO_SANDBOX") == "1"}
	if srv.Images, err = api.OpenImages(paths.Presets(data), paths.Photos(data), filepath.Join(data, "tmp")); err != nil {
		t.Fatal(err)
	}
	ff, _ := video.Find() // nil without ffmpeg: the video tests skip
	if err := srv.OpenVideos(filepath.Join(data, "videos"), ff); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("unix", paths.Socket(data))
	if err != nil {
		t.Fatal(err)
	}
	hs := &http.Server{Handler: srv.Control()}
	go hs.Serve(ln)
	t.Cleanup(func() { hs.Close(); srv.Close() })
	client := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "unix", paths.Socket(data))
	}}}
	work := t.TempDir()
	work, _ = filepath.EvalSymlinks(work)
	return &env{t: t, srv: srv, hub: hub, client: client, work: work, data: data, bin: bin}
}

func (e *env) do(method, path string, body any, out any) int {
	e.t.Helper()
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, "http://vicent"+path, r)
	resp, err := e.client.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if out != nil {
		if err := json.Unmarshal(b, out); err != nil {
			e.t.Fatalf("%s %s: %v: %s", method, path, err, b)
		}
	}
	if resp.StatusCode >= 300 && out == nil {
		e.t.Logf("%s %s: %d %s", method, path, resp.StatusCode, b)
	}
	return resp.StatusCode
}

// newProject makes a template project whose dev server is a no-op.
func (e *env) newProject() state.Project {
	e.t.Helper()
	if c := e.do("POST", "/api/folders", map[string]string{"path": e.work}, nil); c != 200 {
		e.t.Fatalf("allow folder: %d", c)
	}
	var p state.Project
	if c := e.do("POST", "/api/projects", map[string]string{"name": "Todo", "dir": filepath.Join(e.work, "todo")}, &p); c != 201 {
		e.t.Fatalf("new project: %d", c)
	}
	cfg, err := project.Load(p.Dir)
	if err != nil {
		e.t.Fatal(err)
	}
	cfg.Dev.Command = []string{"go", "version"}
	if err := project.Save(p.Dir, cfg); err != nil {
		e.t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(p.Dir, "node_modules"), 0o755)
	if _, err := gitx.Commit(context.Background(), p.Dir, "test setup", ""); err != nil {
		e.t.Fatal(err)
	}
	return p
}

// ask sends a request and waits for its run to end.
func (e *env) ask(id string, body map[string]any) map[string]any {
	e.t.Helper()
	c, done := e.hub.Subscribe()
	defer done()
	if code := e.do("POST", "/api/projects/"+id+"/ask", body, nil); code != 202 {
		e.t.Fatalf("ask: %d", code)
	}
	deadline := time.After(30 * time.Second)
	for {
		select {
		case b := <-c:
			var ev struct {
				Type string         `json:"type"`
				Data map[string]any `json:"data"`
			}
			json.Unmarshal(b, &ev)
			if ev.Type == "run" && ev.Data["state"] != "running" {
				return ev.Data
			}
		case <-deadline:
			e.t.Fatal("the run did not end")
		}
	}
}

func (e *env) history(id string) []gitx.Entry {
	var h struct {
		History []gitx.Entry `json:"history"`
	}
	e.do("GET", "/api/projects/"+id+"/history", nil, &h)
	return h.History
}

func TestAskCommitsAndUndoes(t *testing.T) {
	e := newEnv(t)
	p := e.newProject()
	btn := filepath.Join(p.Dir, "src/components/Button.tsx")

	end := e.ask(p.ID, map[string]any{"text": "make the buttons rounded"})
	if end["state"] != "done" || end["commit"] == nil {
		t.Fatalf("run: %v", end)
	}
	if b, _ := os.ReadFile(btn); !strings.Contains(string(b), "rounded-full") {
		t.Fatal("the agent's edit is not there")
	}
	h := e.history(p.ID)
	if h[0].Subject != "vicent: make the buttons rounded" || h[0].Commit != end["commit"] {
		t.Fatalf("history: %+v", h[0])
	}
	// The conversation goes on in the next request.
	if got, _ := e.srv.Store.Project(p.ID); got.Session != "fake-session" {
		t.Errorf("session not kept: %q", got.Session)
	}

	var undo struct {
		Commit string `json:"commit"`
	}
	if c := e.do("POST", "/api/projects/"+p.ID+"/undo", map[string]string{"commit": h[0].Commit}, &undo); c != 200 {
		t.Fatalf("undo: %d", c)
	}
	if b, _ := os.ReadFile(btn); strings.Contains(string(b), "rounded-full") {
		t.Fatal("undo did not restore the file")
	}
	h = e.history(p.ID)
	if !strings.HasPrefix(h[0].Subject, "vicent: Undo “make the buttons rounded”") || !h[1].Undone {
		t.Fatalf("after undo: %+v %+v", h[0], h[1])
	}
	// Undoing the undo brings it back.
	e.do("POST", "/api/projects/"+p.ID+"/undo", map[string]string{"commit": h[0].Commit}, &undo)
	if b, _ := os.ReadFile(btn); !strings.Contains(string(b), "rounded-full") {
		t.Fatal("redo did not bring the change back")
	}
	h = e.history(p.ID)
	if !strings.HasPrefix(h[0].Subject, "vicent: Redo") || h[2].Undone {
		t.Fatalf("after redo: %+v / %+v", h[0], h[2])
	}
}

func TestPickPrompt(t *testing.T) {
	e := newEnv(t)
	p := e.newProject()
	pick := map[string]any{
		"kind": "select",
		"el": map[string]any{
			"tag":  "button",
			"text": "Get started",
			"html": `<button data-vicent-src="src/components/Button.tsx:9:5" class="rounded px-4">Get started</button>`,
		},
		"page": "/frames/home",
	}
	end := e.ask(p.ID, map[string]any{"frame": "home", "pick": pick, "text": "more rounded in every screen"})
	if end["state"] != "done" {
		t.Fatalf("run: %v", end)
	}
	var chat struct {
		Messages []agent.Message `json:"messages"`
	}
	e.do("GET", "/api/projects/"+p.ID+"/chat", nil, &chat)
	// The final answer is shown once, not again when the run ends.
	var last agent.Message
	shown := 0
	for _, m := range chat.Messages {
		if strings.Contains(m.Text, "PROMPT:") {
			last = m
			shown++
		}
	}
	if shown != 1 {
		t.Errorf("the final answer was shown %d times: %+v", shown, chat.Messages)
	}
	if end := chat.Messages[len(chat.Messages)-1]; end.Kind != "done" || end.Text != "" {
		t.Errorf("the end of the run repeats the answer: %+v", end)
	}
	for _, want := range []string{`frame "Home" (home, 390×844, page /frames/home)`, "- source: src/components/Button.tsx:9:5", "Change: more rounded in every screen"} {
		if !strings.Contains(last.Text, want) {
			t.Errorf("prompt lacks %q:\n%s", want, last.Text)
		}
	}
	if strings.Contains(last.Text, "data-vicent-src") {
		t.Error("the attribute should be shown as the source line only")
	}
	if h := e.history(p.ID); h[0].Subject != `vicent: button “Get started”: more rounded in every screen (Home)` {
		t.Errorf("title: %q", h[0].Subject)
	}
	// A pick for a frame that does not exist is refused.
	if c := e.do("POST", "/api/projects/"+p.ID+"/ask", map[string]any{"frame": "nope", "pick": pick, "text": "x"}, nil); c != 404 {
		t.Errorf("unknown frame: %d", c)
	}
}

func TestAgentAddsFrameThroughMCP(t *testing.T) {
	e := newEnv(t)
	p := e.newProject()
	before := len(e.history(p.ID))
	end := e.ask(p.ID, map[string]any{"text": "add frame for signing in"})
	if end["state"] != "done" {
		t.Fatalf("run: %v", end)
	}
	cfg, err := project.Load(p.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if i := cfg.Find("login"); i < 0 || cfg.Frames[i].Width != 390 || cfg.Frames[i].Path != "/frames/login" || cfg.Frames[i].X == 0 {
		t.Fatalf("frames: %+v", cfg.Frames)
	}
	if _, err := os.Stat(filepath.Join(p.Dir, "src/frames/login.tsx")); err != nil {
		t.Fatal("no page for the new frame")
	}
	// One change for the whole request, the frame included.
	if h := e.history(p.ID); len(h) != before+1 {
		t.Fatalf("history grew by %d", len(h)-before)
	}
}

func TestFramesFromUI(t *testing.T) {
	e := newEnv(t)
	p := e.newProject()
	if c := e.do("POST", "/api/projects/"+p.ID+"/frames", map[string]any{"id": "deck-1", "name": "Intro", "preset": "slide"}, nil); c != 200 {
		t.Fatalf("add: %d", c)
	}
	if c := e.do("PATCH", "/api/projects/"+p.ID+"/frames/deck-1", map[string]any{"x": 2000, "y": 40}, nil); c != 200 {
		t.Fatalf("move: %d", c)
	}
	h := e.history(p.ID)
	if h[0].Subject != "vicent: Move frame “Intro”" || h[1].Subject != "vicent: Add frame “Intro”" {
		t.Fatalf("history: %q %q", h[0].Subject, h[1].Subject)
	}
	for _, bad := range []map[string]any{{"id": "Bad Id", "name": "x"}, {"id": "ok", "name": "x", "width": 50}, {"id": "ok2", "name": "x", "path": "//evil.com"}} {
		if c := e.do("POST", "/api/projects/"+p.ID+"/frames", bad, nil); c != 400 {
			t.Errorf("%v: %d", bad, c)
		}
	}
	if c := e.do("POST", "/api/projects/"+p.ID+"/frames", map[string]any{"id": "deck-1", "name": "Again"}, nil); c != 409 {
		t.Errorf("duplicate: %d", c)
	}
	if c := e.do("DELETE", "/api/projects/"+p.ID+"/frames/deck-1", nil, nil); c != 200 {
		t.Errorf("remove: %d", c)
	}
}

func TestTamperedGitStopsGit(t *testing.T) {
	e := newEnv(t)
	p := e.newProject()
	end := e.ask(p.ID, map[string]any{"text": "TAMPER and make it rounded"})
	if end["state"] != "error" || !strings.Contains(end["error"].(string), ".git") {
		t.Fatalf("run: %v", end)
	}
	if c := e.do("POST", "/api/projects/"+p.ID+"/ask", map[string]any{"text": "anything"}, nil); c != http.StatusLocked {
		t.Fatalf("ask after tampering: %d", c)
	}
	if c := e.do("GET", "/api/projects/"+p.ID+"/history", nil, nil); c != http.StatusLocked {
		t.Fatalf("history after tampering: %d", c)
	}
	// A person checked it and trusts it again.
	e.do("POST", "/api/projects/"+p.ID+"/trust", nil, nil)
	if c := e.do("GET", "/api/projects/"+p.ID+"/history", nil, nil); c != 200 {
		t.Fatalf("history after trust: %d", c)
	}
}

func TestCancelAndErrors(t *testing.T) {
	e := newEnv(t)
	p := e.newProject()
	c, done := e.hub.Subscribe()
	defer done()
	if code := e.do("POST", "/api/projects/"+p.ID+"/ask", map[string]any{"text": "SLEEP"}, nil); code != 202 {
		t.Fatal(code)
	}
	if code := e.do("POST", "/api/projects/"+p.ID+"/ask", map[string]any{"text": "another"}, nil); code != 409 {
		t.Errorf("second request while running: %d", code)
	}
	if code := e.do("POST", "/api/projects/"+p.ID+"/frames", map[string]any{"id": "x", "name": "x"}, nil); code != 409 {
		t.Errorf("frame change while running: %d", code)
	}
	time.Sleep(300 * time.Millisecond)
	e.do("POST", "/api/projects/"+p.ID+"/cancel", nil, nil)
	deadline := time.After(15 * time.Second)
wait:
	for {
		select {
		case b := <-c:
			var ev struct {
				Type string         `json:"type"`
				Data map[string]any `json:"data"`
			}
			json.Unmarshal(b, &ev)
			if ev.Type == "run" && ev.Data["state"] != "running" {
				if ev.Data["state"] != "cancelled" {
					t.Fatalf("after cancel: %v", ev.Data)
				}
				break wait
			}
		case <-deadline:
			t.Fatal("cancel did not end the run")
		}
	}
	end := e.ask(p.ID, map[string]any{"text": "FAIL please"})
	if end["state"] != "error" || end["error"] != "it failed" {
		t.Fatalf("failed run: %v", end)
	}
}

func TestFolderRule(t *testing.T) {
	e := newEnv(t)
	outside := t.TempDir()
	if c := e.do("POST", "/api/projects", map[string]string{"name": "X", "dir": filepath.Join(outside, "x")}, nil); c != 403 {
		t.Fatalf("project outside allowed folders: %d", c)
	}
	p := e.newProject()
	// A symbolic link inside an allowed folder that points outside is refused.
	link := filepath.Join(e.work, "link")
	os.Symlink(outside, link)
	if c := e.do("POST", "/api/projects", map[string]string{"name": "Y", "dir": filepath.Join(link, "y")}, nil); c != 403 {
		t.Fatalf("project through a link: %d", c)
	}
	// Taking the folder off the list closes its projects.
	e.do("DELETE", "/api/folders", map[string]string{"path": e.work}, nil)
	if c := e.do("GET", "/api/projects/"+p.ID, nil, nil); c != 403 {
		t.Fatalf("project after its folder was removed: %d", c)
	}
	if c := e.do("POST", "/api/folders", map[string]string{"path": "/"}, nil); c != 400 {
		t.Errorf("allowing /: %d", c)
	}
}

func TestSuggestedFolders(t *testing.T) {
	e := newEnv(t)
	home := t.TempDir()
	home, _ = filepath.EvalSymlinks(home)
	t.Setenv("HOME", home)
	os.Mkdir(filepath.Join(home, "Pictures"), 0o755)
	os.Mkdir(filepath.Join(home, "secret"), 0o755)
	type reply struct {
		Folders   []string        `json:"folders"`
		Suggested []api.Suggested `json:"suggested"`
	}
	var r reply
	e.do("GET", "/api/folders", nil, &r)
	// Vicent's own folder (to be made) and the usual ones that exist: the
	// home folder is not listed, so "secret" is never named.
	want := []api.Suggested{{Path: filepath.Join(home, "Vicent"), Name: "Vicent"}, {Path: filepath.Join(home, "Pictures"), Name: "Pictures", Exists: true}}
	if !reflect.DeepEqual(r.Suggested, want) {
		t.Fatalf("suggested %+v, want %+v", r.Suggested, want)
	}
	// Only its own folder is made.
	if c := e.do("POST", "/api/folders", map[string]any{"path": filepath.Join(home, "Other"), "make": true}, nil); c != 400 {
		t.Errorf("making another folder: %d", c)
	}
	if _, err := os.Stat(filepath.Join(home, "Other")); err == nil {
		t.Error("another folder was made")
	}
	r = reply{}
	if c := e.do("POST", "/api/folders", map[string]any{"path": filepath.Join(home, "Vicent"), "make": true}, &r); c != 200 {
		t.Fatalf("making Vicent's folder: %d", c)
	}
	if st, err := os.Stat(filepath.Join(home, "Vicent")); err != nil || !st.IsDir() {
		t.Fatal("Vicent's folder was not made")
	}
	if len(r.Folders) != 1 || r.Folders[0] != filepath.Join(home, "Vicent") || len(r.Suggested) != 1 || r.Suggested[0].Name != "Pictures" {
		t.Errorf("after allowing: %+v", r)
	}
	// A folder that is not there says so in words a person can act on.
	var fail struct {
		Error string `json:"error"`
	}
	if c := e.do("POST", "/api/folders", map[string]string{"path": filepath.Join(home, "nope")}, &fail); c != 400 || !strings.Contains(fail.Error, "There is no folder at") {
		t.Errorf("missing folder: %d %q", c, fail.Error)
	}
}

func TestWebAuth(t *testing.T) {
	e := newEnv(t)
	h := e.srv.Web()
	req := func(method, path, origin, cookie, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "http://127.0.0.1:7633"+path, strings.NewReader(body))
		r.Host = "127.0.0.1:7633"
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		if cookie != "" {
			r.Header.Set("Cookie", cookie)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if w := req("GET", "/api/projects", "", "", ""); w.Code != 401 {
		t.Errorf("no cookie: %d", w.Code)
	}
	ui := "http://127.0.0.1:7633"
	if w := req("POST", "/api/auth", ui, "", `{"token":"nope"}`); w.Code != 401 {
		t.Errorf("bad token: %d", w.Code)
	}
	w := req("POST", "/api/auth", ui, "", `{"token":"`+e.srv.SignInToken()+`"}`)
	if w.Code != 200 {
		t.Fatalf("sign in: %d", w.Code)
	}
	ck := w.Result().Cookies()[0]
	if !ck.HttpOnly || ck.SameSite != http.SameSiteStrictMode {
		t.Error("cookie must be HttpOnly and SameSite=Strict")
	}
	cookie := ck.Name + "=" + ck.Value
	if w := req("GET", "/api/projects", "", cookie, ""); w.Code != 200 {
		t.Errorf("signed in: %d", w.Code)
	}
	// A preview's page (another port of the same host) gets the cookie
	// too, but not past the origin check.
	if w := req("POST", "/api/folders", "http://127.0.0.1:41000", cookie, `{"path":"/tmp"}`); w.Code != 403 {
		t.Errorf("cross-origin post: %d", w.Code)
	}
	if w := req("POST", "/api/folders", "", cookie, `{"path":"/tmp"}`); w.Code != 403 {
		t.Errorf("post without origin: %d", w.Code)
	}
	r := httptest.NewRequest("GET", "http://evil.example:7633/api/projects", nil)
	r.Header.Set("Cookie", cookie)
	rw := httptest.NewRecorder()
	h.ServeHTTP(rw, r)
	if rw.Code != 403 {
		t.Errorf("foreign host: %d", rw.Code)
	}
}

// Installing the packages of a new project is part of its first commit,
// not a change made outside Vicent.
func TestInstallIsNotAnOutsideChange(t *testing.T) {
	e := newEnv(t)
	old := devserver.Install
	t.Cleanup(func() { devserver.Install = old })
	// An install that rewrites the lock file, as npm may.
	devserver.Install = []string{"sh", "-c", "mkdir -p node_modules && echo '{}' > package-lock.json"}
	if c := e.do("POST", "/api/folders", map[string]string{"path": e.work}, nil); c != 200 {
		t.Fatal(c)
	}
	open := func(name string) state.Project {
		var p state.Project
		if c := e.do("POST", "/api/projects", map[string]string{"name": name, "dir": filepath.Join(e.work, name)}, &p); c != 201 {
			t.Fatalf("new project: %d", c)
		}
		cfg, _ := project.Load(p.Dir)
		cfg.Dev.Command = []string{"go", "version"}
		project.Save(p.Dir, cfg)
		gitx.Amend(context.Background(), p.Dir, "vicent.json")
		e.do("POST", "/api/projects/"+p.ID+"/open", nil, nil)
		return p
	}
	waitClean := func(p state.Project, want int) []gitx.Entry {
		deadline := time.Now().Add(20 * time.Second)
		for time.Now().Before(deadline) {
			if _, err := os.Stat(filepath.Join(p.Dir, "node_modules")); err == nil {
				if h := e.history(p.ID); len(h) == want {
					if dirty, _ := gitx.Dirty(context.Background(), p.Dir); !dirty {
						return h
					}
				}
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatalf("history: %+v", e.history(p.ID))
		return nil
	}
	p := open("fresh")
	h := waitClean(p, 1)
	if !strings.HasPrefix(h[0].Subject, "vicent: New project") {
		t.Errorf("history: %+v", h)
	}
	// The next request has nothing from outside Vicent to record.
	e.ask(p.ID, map[string]any{"text": "make the buttons rounded"})
	for _, x := range e.history(p.ID) {
		if strings.Contains(x.Subject, "outside Vicent") {
			t.Errorf("history: %+v", e.history(p.ID))
		}
	}
	// Other changes beside the install are left for the person to see.
	devserver.Install = []string{"sh", "-c", "mkdir -p node_modules && echo '{}' > package-lock.json && echo x > other.txt"}
	q := open("busy")
	time.Sleep(500 * time.Millisecond)
	if dirty, _ := gitx.Dirty(context.Background(), q.Dir); !dirty || len(e.history(q.ID)) != 1 {
		t.Errorf("someone else's change was recorded: %+v", e.history(q.ID))
	}
}

// The agent sees the frames it made, at their sizes, through the Vicent
// MCP, from the project's own preview.
func TestAgentScreenshotsFrames(t *testing.T) {
	if shot.Find() == "" {
		t.Skip("no browser (set VICENT_BROWSER)")
	}
	e := newEnv(t)
	p := e.newProject()
	cfg, _ := project.Load(p.Dir)
	cfg.Dev.Command = []string{filepath.Join(e.bin, "fakedev")}
	cfg.Frames = append(cfg.Frames, project.Frame{ID: "login", Name: "Login", Path: "/frames/login", Width: 1440, Height: 900, X: 500})
	project.Save(p.Dir, cfg)
	gitx.Commit(context.Background(), p.Dir, "test setup", "")

	seen := func(text string) string {
		t.Helper()
		if end := e.ask(p.ID, map[string]any{"text": text}); end["state"] != "done" {
			t.Fatalf("run: %v", end)
		}
		var chat struct {
			Messages []agent.Message `json:"messages"`
		}
		e.do("GET", "/api/projects/"+p.ID+"/chat", nil, &chat)
		for i := len(chat.Messages) - 1; i >= 0; i-- {
			if m := chat.Messages[i].Text; strings.HasPrefix(m, "SEEN ") {
				return m
			}
		}
		t.Fatal("no answer from the tool")
		return ""
	}
	all := seen("SCREENSHOT every frame")
	for _, want := range []string{`Frame "Home" (home, 390×844):`, "[png 390x844 rgb(0,0,255)]", `Frame "Login" (login, 1440×900):`, "[png 1440x900 rgb(0,0,255)]"} {
		if !strings.Contains(all, want) {
			t.Errorf("all frames: lacks %q: %s", want, all)
		}
	}
	if one := seen("SCREENSHOT login"); strings.Contains(one, "390x844") || !strings.Contains(one, "1440x900") {
		t.Errorf("one frame: %s", one)
	}
	if bad := seen("SCREENSHOT bad"); !strings.Contains(bad, "ERROR") || strings.Contains(bad, "png") {
		t.Errorf("a bad id: %s", bad)
	}
	if c := e.do("GET", "/api/projects/"+p.ID+"/shots?frames=nope", nil, nil); c != 404 {
		t.Errorf("unknown frame: %d", c)
	}
	// Taking pictures changes nothing in the project.
	if dirty, _ := gitx.Dirty(context.Background(), p.Dir); dirty {
		t.Error("the project changed")
	}
}

// The Library: tokens change without the agent, each change its own undoable commit;
// the agent changes them through the MCP within its run.
func TestTokens(t *testing.T) {
	e := newEnv(t)
	p := e.newProject()
	var list struct {
		Tokens []tokens.Token `json:"tokens"`
	}
	e.do("GET", "/api/projects/"+p.ID+"/tokens", nil, &list)
	if len(list.Tokens) < 5 || list.Tokens[0].Var != "--color-bg" {
		t.Fatalf("tokens: %+v", list.Tokens)
	}
	file := filepath.Join(p.Dir, "tokens.json")
	before, _ := os.ReadFile(file)
	var tk tokens.Token
	if c := e.do("PATCH", "/api/projects/"+p.ID+"/tokens", map[string]string{"path": "radius.control", "value": "999px"}, &tk); c != 200 || tk.Value != "999px" {
		t.Fatalf("set: %d %+v", c, tk)
	}
	h := e.history(p.ID)
	if h[0].Subject != "vicent: Set token radius.control to 999px" {
		t.Fatalf("history: %+v", h[0])
	}
	e.do("POST", "/api/projects/"+p.ID+"/undo", map[string]string{"commit": h[0].Commit}, nil)
	if after, _ := os.ReadFile(file); !bytes.Equal(after, before) {
		t.Errorf("undo did not restore tokens.json:\n%s", after)
	}
	if c := e.do("PATCH", "/api/projects/"+p.ID+"/tokens", map[string]string{"path": "color.primary", "value": "red; } body {"}, nil); c != 400 {
		t.Errorf("bad value: %d", c)
	}
	if c := e.do("PATCH", "/api/projects/"+p.ID+"/tokens", map[string]string{"path": "color.nope", "value": "red"}, nil); c != 404 {
		t.Errorf("unknown token: %d", c)
	}

	var comps struct {
		Components []project.Component `json:"components"`
	}
	e.do("GET", "/api/projects/"+p.ID+"/components", nil, &comps)
	if len(comps.Components) != 1 || comps.Components[0].Name != "Button" || strings.Join(comps.Components[0].Frames, ",") != "home" {
		t.Errorf("components: %+v", comps.Components)
	}

	n := len(e.history(p.ID))
	if end := e.ask(p.ID, map[string]any{"text": "TOKEN make it red"}); end["state"] != "done" {
		t.Fatalf("run: %v", end)
	}
	h = e.history(p.ID)
	if len(h) != n+1 || h[0].Subject != "vicent: TOKEN make it red" {
		t.Errorf("the agent's token change is not its run's commit: %+v", h[:2])
	}
	if b, _ := os.ReadFile(file); !strings.Contains(string(b), `"primary": { "$value": "#e11d48"`) {
		t.Errorf("tokens.json:\n%s", b)
	}
}

// Frames export to PNG (one, or a zip), one PDF and a PowerPoint deck.
func TestExport(t *testing.T) {
	if shot.Find() == "" {
		t.Skip("no browser (set VICENT_BROWSER)")
	}
	e := newEnv(t)
	p := e.newProject()
	cfg, _ := project.Load(p.Dir)
	cfg.Dev.Command = []string{filepath.Join(e.bin, "fakedev")}
	cfg.Frames = append(cfg.Frames, project.Frame{ID: "slide-1", Name: "Slide 1", Path: "/frames/slide-1", Width: 1920, Height: 1080, X: 500})
	project.Save(p.Dir, cfg)
	gitx.Commit(context.Background(), p.Dir, "test setup", "")

	get := func(query string) (*http.Response, []byte) {
		t.Helper()
		req, _ := http.NewRequest("GET", "http://vicent/api/projects/"+p.ID+"/export?"+query, nil)
		resp, err := e.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != 200 {
			t.Fatalf("%s: %d %s", query, resp.StatusCode, b)
		}
		return resp, b
	}
	resp, b := get("format=png&frames=home&scale=2")
	if img, err := png.Decode(bytes.NewReader(b)); err != nil || img.Bounds().Dx() != 780 {
		t.Errorf("png: %v", err)
	}
	if cd := resp.Header.Get("Content-Disposition"); cd != `attachment; filename="todo-home.png"` {
		t.Errorf("name: %s", cd)
	}
	_, b = get("format=png")
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil || len(z.File) != 2 || z.File[1].Name != "02-slide-1.png" {
		t.Errorf("zip: %v", err)
	}
	resp, b = get("format=pdf&frames=slide-1,home")
	if n, err := pdfapi.PageCount(context.Background(), bytes.NewReader(b), nil); err != nil || n != 2 || resp.Header.Get("Content-Type") != "application/pdf" {
		t.Errorf("pdf: %d pages, %v", n, err)
	}
	_, b = get("format=pptx&frames=slide-1")
	z, err = zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	var slide string
	for _, f := range z.File {
		if f.Name == "ppt/slides/slide1.xml" {
			r, _ := f.Open()
			s, _ := io.ReadAll(r)
			slide = string(s)
		}
	}
	if !strings.Contains(slide, "<a:t>slide-1</a:t>") {
		t.Errorf("the frame's heading is not a text box: %s", slide)
	}
	// Exact slides: a picture each, with the text in it, and no text box.
	resp, b = get("format=pptx-images&frames=slide-1,home")
	z, err = zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	slides, pics := 0, 0
	for _, f := range z.File {
		if strings.HasPrefix(f.Name, "ppt/slides/slide") && strings.HasSuffix(f.Name, ".xml") {
			slides++
			r, _ := f.Open()
			s, _ := io.ReadAll(r)
			if strings.Contains(string(s), "<p:sp>") || !strings.Contains(string(s), "<p:pic>") {
				t.Errorf("%s: %s", f.Name, s)
			}
		}
		if strings.HasPrefix(f.Name, "ppt/media/") {
			pics++
		}
	}
	if slides != 2 || pics != 2 || !strings.Contains(resp.Header.Get("Content-Disposition"), "-slides.pptx") {
		t.Errorf("exact slides: %d slides, %d pictures, %s", slides, pics, resp.Header.Get("Content-Disposition"))
	}
	for _, bad := range []string{"format=svg", "format=pdf&frames=nope"} {
		req, _ := http.NewRequest("GET", "http://vicent/api/projects/"+p.ID+"/export?"+bad, nil)
		resp, _ := e.client.Do(req)
		if resp.StatusCode == 200 {
			t.Errorf("%s: 200", bad)
		}
		resp.Body.Close()
	}
	if dirty, _ := gitx.Dirty(context.Background(), p.Dir); dirty {
		t.Error("exporting changed the project")
	}
}

// A Figma import is one run of the person's Claude Code, with their Figma
// MCP server and its reading tools, made one undoable commit.
func TestFigmaImport(t *testing.T) {
	e := newEnv(t)
	p := e.newProject()
	for _, bad := range []map[string]string{
		{"url": "https://evil.com/design/AbCdEf1234567890/x?node-id=1-2", "name": "X"},
		{"url": "https://www.figma.com/design/AbCdEf1234567890/x", "name": "X"},
		{"url": "https://www.figma.com/design/AbCdEf1234567890/x?node-id=1-2", "name": ""},
	} {
		if c := e.do("POST", "/api/projects/"+p.ID+"/figma", bad, nil); c != 400 {
			t.Errorf("%v: %d", bad, c)
		}
	}
	c, done := e.hub.Subscribe()
	defer done()
	if code := e.do("POST", "/api/projects/"+p.ID+"/figma", map[string]string{"url": "https://www.figma.com/design/AbCdEf1234567890/App?node-id=4-20", "name": "Log in"}, nil); code != 202 {
		t.Fatalf("import: %d", code)
	}
	for end := false; !end; {
		select {
		case b := <-c:
			var ev struct {
				Type string         `json:"type"`
				Data map[string]any `json:"data"`
			}
			json.Unmarshal(b, &ev)
			if ev.Type == "run" && ev.Data["state"] != "running" {
				if ev.Data["state"] != "done" {
					t.Fatalf("run: %v", ev.Data)
				}
				end = true
			}
		case <-time.After(30 * time.Second):
			t.Fatal("the run did not end")
		}
	}
	var chat struct {
		Messages []agent.Message `json:"messages"`
	}
	e.do("GET", "/api/projects/"+p.ID+"/chat", nil, &chat)
	var all []string
	for _, m := range chat.Messages {
		all = append(all, m.Text)
	}
	joined := strings.Join(all, "\n")
	if !strings.Contains(joined, "FIGMA strict=false figma-tools=true") || !strings.Contains(joined, "Import “Log in” from Figma\nhttps://www.figma.com/design/AbCdEf1234567890/?node-id=4-20") {
		t.Errorf("chat: %s", joined)
	}
	cfg, _ := project.Load(p.Dir)
	if i := cfg.Find("log-in"); i < 0 || cfg.Frames[i].Width != 1440 {
		t.Errorf("frames: %+v", cfg.Frames)
	}
	if h := e.history(p.ID); h[0].Subject != "vicent: Import “Log in” from Figma" {
		t.Errorf("history: %+v", h[0])
	}
}

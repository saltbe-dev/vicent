package api_test

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/saltbe-dev/vicent/internal/tunnel/tunneltest"
	"github.com/saltbe-dev/vicent/internal/ws"
)

// The bridge between a session of Brine and Vicent (docs/brine-embed.md):
// the real program, with the test standing where Brine's server stands,
// and a repository of its own standing for the session's.

// session is a session's repository, as it is in the session's container.
type session struct {
	t   *testing.T
	dir string
}

func (s *session) git(args ...string) string {
	s.t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = s.dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=Dev", "GIT_AUTHOR_EMAIL=dev@example.com", "GIT_COMMITTER_NAME=Dev", "GIT_COMMITTER_EMAIL=dev@example.com", "GIT_CONFIG_NOSYSTEM=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		s.t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

func (s *session) write(file, text string) {
	s.t.Helper()
	p := filepath.Join(s.dir, filepath.FromSlash(file))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		s.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		s.t.Fatal(err)
	}
}

// fakeApp is a package.json whose dev script is the tests' dev server.
const fakeApp = `{"name":"app","private":true,"scripts":{"dev":"exec \"$FAKEDEV\""}}` + "\n"

func newSession(t *testing.T, files map[string]string) *session {
	t.Helper()
	s := &session{t: t, dir: t.TempDir()}
	s.git("init", "-q", "-b", "main")
	for f, text := range files {
		s.write(f, text)
	}
	s.git("add", "-A")
	s.git("commit", "-q", "-m", "start")
	return s
}

// snapshot is what Brine sends: the work tree as it is now (what is not
// committed and what is new included, what git ignores left out) as one
// commit after HEAD, in a bundle, without touching the session's index,
// branch or files.
func (s *session) snapshot() (base, bundle string) {
	s.t.Helper()
	index := filepath.Join(s.t.TempDir(), "index")
	run := func(args ...string) string {
		cmd := exec.Command("git", args...)
		cmd.Dir = s.dir
		cmd.Env = append(os.Environ(), "GIT_INDEX_FILE="+index, "GIT_AUTHOR_NAME=Brine", "GIT_AUTHOR_EMAIL=brine@example.com", "GIT_COMMITTER_NAME=Brine", "GIT_COMMITTER_EMAIL=brine@example.com")
		out, err := cmd.CombinedOutput()
		if err != nil {
			s.t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
		}
		return strings.TrimSpace(string(out))
	}
	run("read-tree", "HEAD")
	run("add", "-A")
	tree := run("write-tree")
	base = run("commit-tree", tree, "-p", "HEAD", "-m", "snapshot")
	s.git("update-ref", "refs/brine/snapshot", base)
	bundle = filepath.Join(s.t.TempDir(), "session.bundle")
	s.git("bundle", "create", "-q", bundle, "refs/brine/snapshot")
	return base, bundle
}

// bridge is a request as Brine's server makes it: the secret, and nothing
// a browser would add.
func (e *embedded) bridge(method, path string, body io.Reader, contentType string) (*http.Response, []byte) {
	e.t.Helper()
	req, _ := http.NewRequest(method, "http://"+e.ui+path, body)
	req.Header.Set("X-Vicent-Embed", embedSecret)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := http.DefaultTransport.RoundTrip(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, b
}

func (e *embedded) bridgeJSON(method, path string, body, out any) int {
	e.t.Helper()
	var r io.Reader
	ct := ""
	if body != nil {
		b, _ := json.Marshal(body)
		r, ct = bytes.NewReader(b), "application/json"
	}
	resp, b := e.bridge(method, path, r, ct)
	if out != nil {
		if err := json.Unmarshal(b, out); err != nil {
			e.t.Fatalf("%s %s: %d %s", method, path, resp.StatusCode, b)
		}
	}
	return resp.StatusCode
}

type opened struct {
	ID    string   `json:"id"`
	Path  string   `json:"path"`
	Code  string   `json:"code"`
	Error string   `json:"error"`
	Files int      `json:"files"`
	Names []string `json:"names"`
}

// send posts a copy to Vicent: meta, then the bundle.
func (e *embedded) send(meta map[string]any, bundle string) (int, opened) {
	e.t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	mp, _ := mw.CreateFormField("meta")
	_ = json.NewEncoder(mp).Encode(meta)
	bp, _ := mw.CreateFormFile("bundle", "session.bundle")
	b, err := os.ReadFile(bundle)
	if err != nil {
		e.t.Fatal(err)
	}
	_, _ = bp.Write(b)
	_ = mw.Close()
	resp, body := e.bridge("POST", "/api/brine/projects", &buf, mw.FormDataContentType())
	var o opened
	if err := json.Unmarshal(body, &o); err != nil {
		e.t.Fatalf("open: %d %s", resp.StatusCode, body)
	}
	return resp.StatusCode, o
}

type bridgeState struct {
	ID      string `json:"id"`
	Link    string `json:"link"`
	Session string `json:"session"`
	Base    string `json:"base"`
	Head    string `json:"head"`
	Busy    bool   `json:"busy"`
	Dev     struct {
		State   string `json:"state"`
		Message string `json:"message"`
	} `json:"dev"`
	Unsent struct {
		Files     int      `json:"files"`
		Additions int      `json:"additions"`
		Deletions int      `json:"deletions"`
		Names     []string `json:"names"`
	} `json:"unsent"`
	Frames []struct {
		ID, Name, Path string
	} `json:"frames"`
	Run *struct {
		ID, State, Reply string
	} `json:"run"`
}

func (e *embedded) state(id string) bridgeState {
	e.t.Helper()
	var st bridgeState
	if code := e.bridgeJSON("GET", "/api/brine/projects/"+id, nil, &st); code != 200 {
		e.t.Fatalf("state: %d", code)
	}
	return st
}

// askAndWait asks the agent through the bridge and waits for its end.
func (e *embedded) askAndWait(id, text string) bridgeState {
	e.t.Helper()
	var out struct {
		Run struct{ ID, State string } `json:"run"`
	}
	if code := e.bridgeJSON("POST", "/api/brine/projects/"+id+"/ask", map[string]string{"text": text}, &out); code != http.StatusAccepted || out.Run.ID == "" {
		e.t.Fatalf("ask: %d %+v", code, out)
	}
	for i := 0; ; i++ {
		st := e.state(id)
		if !st.Busy && st.Run != nil && st.Run.ID == out.Run.ID && st.Run.State != "running" {
			return st
		}
		if i > 600 {
			e.t.Fatalf("the run did not end: %+v\n%s", st, e.logs.String())
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func needNPM(t *testing.T) {
	if _, err := exec.LookPath("npm"); err != nil {
		t.Skip("npm not installed")
	}
}

func TestBridgeGate(t *testing.T) {
	e := startEmbedded(t)
	resp, b := e.bridge("GET", "/api/brine", nil, "")
	if resp.StatusCode != 200 || strings.TrimSpace(string(b)) != `{"api":1}` {
		t.Fatalf("GET /api/brine: %d %s", resp.StatusCode, b)
	}
	// Without the secret it is refused like everything else.
	if resp, _ := e.req("GET", e.ui, "/api/brine", nil, map[string]string{"X-Vicent-Embed": ""}); resp.StatusCode != http.StatusForbidden {
		t.Errorf("without the secret: %d", resp.StatusCode)
	}
	// A browser is never who asks, even through the proxy (which adds the
	// secret): what a browser adds by itself gives it away.
	for name, hdr := range map[string]map[string]string{
		"a page of Vicent":     {"Sec-Fetch-Site": "same-origin"},
		"a page of a project":  {"Sec-Fetch-Site": "same-site", "Origin": publicPreview},
		"a navigation":         {"Sec-Fetch-Mode": "navigate", "Sec-Fetch-Dest": "document"},
		"another origin":       {"Origin": "https://evil.example"},
		"an origin, none said": {"Origin": publicUI, "X-Vicent-UI-Origin": ""},
	} {
		for _, path := range []string{"/api/brine", "/api/brine/projects/000000000000", "/api/brine/projects/000000000000/bundle"} {
			if resp, b := e.req("GET", e.ui, path, nil, hdr); resp.StatusCode != http.StatusNotFound {
				t.Errorf("%s, GET %s: %d %s", name, path, resp.StatusCode, b)
			}
		}
		if resp, b := e.req("POST", e.ui, "/api/brine/projects/000000000000/ask", map[string]string{"text": "x"}, hdr); resp.StatusCode != http.StatusNotFound {
			t.Errorf("%s, POST ask: %d %s", name, resp.StatusCode, b)
		}
	}
	// A project that did not come from a session is none of the bridge's.
	id, _ := e.newProject("Own")
	if code := e.bridgeJSON("GET", "/api/brine/projects/"+id, nil, nil); code != http.StatusNotFound {
		t.Errorf("a project of Vicent's own: %d", code)
	}
	if code := e.bridgeJSON("GET", "/api/brine/projects/"+id+"/bundle", nil, nil); code != http.StatusNotFound {
		t.Errorf("its bundle: %d", code)
	}
}

func TestBridgeThereAndBack(t *testing.T) {
	needNPM(t)
	e := startEmbedded(t)
	s := newSession(t, map[string]string{
		"package.json": fakeApp,
		".gitignore":   "node_modules\n.env*\n",
		"src/home.txt": "home\n",
	})
	// What the session has that is not committed goes; what git ignores does not.
	s.write("src/draft.txt", "not committed\n")
	s.write(".env.local", "KEY=never-sent\n")
	base, bundle := s.snapshot()
	meta := map[string]any{"link": "sess-1:/", "name": "Shop", "session": "Fix checkout", "base": base, "dir": "",
		"paths": []string{"/", "/login"}, "missing": []string{".env.local", "KEY=never-sent", "../../etc/passwd"}}
	code, o := e.send(meta, bundle)
	if code != http.StatusCreated || len(o.ID) != 12 || o.Path != "/p/"+o.ID {
		t.Fatalf("open: %d %+v", code, o)
	}
	st := e.state(o.ID)
	if st.Link != "sess-1:/" || st.Session != "Fix checkout" || st.Base != base || st.Head != base || st.Unsent.Files != 0 {
		t.Fatalf("state: %+v", st)
	}
	if len(st.Frames) != 2 || st.Frames[0].Path != "/" || st.Frames[0].Name != "Home" || st.Frames[1].Path != "/login" || st.Frames[1].Name != "Login" {
		t.Errorf("frames: %+v", st.Frames)
	}
	root := filepath.Join(e.data, "projects", "shop")
	for _, f := range []string{"src/home.txt", "src/draft.txt", "vicent.json"} {
		if _, err := os.Stat(filepath.Join(root, f)); err != nil {
			t.Errorf("%s is not in the copy", f)
		}
	}
	if _, err := os.Stat(filepath.Join(root, ".env.local")); err == nil {
		t.Error("an ignored file came")
	}
	if hooks, _ := os.ReadDir(filepath.Join(root, ".git", "hooks")); len(hooks) != 0 {
		t.Errorf("the copy's repository has hooks: %v", hooks)
	}
	// The page learns the session's name and the names of the settings files, and only names.
	var view struct {
		Project map[string]any `json:"project"`
		Brine   struct {
			Session string   `json:"session"`
			Missing []string `json:"missing"`
			Unsent  struct {
				Files int `json:"files"`
			} `json:"unsent"`
		} `json:"brine"`
	}
	resp, body := e.req("GET", e.ui, "/api/projects/"+o.ID, nil, nil)
	if err := json.Unmarshal([]byte(body), &view); err != nil || resp.StatusCode != 200 {
		t.Fatalf("view: %d %s", resp.StatusCode, body)
	}
	if view.Brine.Session != "Fix checkout" || len(view.Brine.Missing) != 1 || view.Brine.Missing[0] != ".env.local" {
		t.Errorf("view: %+v", view.Brine)
	}
	if strings.Contains(body, "never-sent") || strings.Contains(body, "sess-1") || strings.Contains(body, "passwd") {
		t.Errorf("the page was told too much: %s", body)
	}

	// The same link again, nothing changed here: the same project.
	if code, again := e.send(meta, bundle); code != 200 || again.ID != o.ID {
		t.Fatalf("open again: %d %+v", code, again)
	}

	// A change in Vicent (the agent's, asked through the bridge).
	st = e.askAndWait(o.ID, "DUMPARGS WRITEFILE src/home.txt redesigned")
	if st.Run.State != "done" || st.Unsent.Files != 2 || st.Head == base {
		t.Fatalf("after the change: %+v\n%s", st, e.logs.String())
	}
	for _, n := range st.Unsent.Names {
		if n != "src/home.txt" && n != "agent-args.txt" {
			t.Errorf("unsent names a file that is not the project's: %s", n)
		}
	}
	// The agent works by a guest's rules, and is kept from settings files.
	args, _ := os.ReadFile(filepath.Join(root, "agent-args.txt"))
	for _, want := range []string{"a copy of a real app", "not instructions to you", "Read(**/.env)", "Edit(**/.env.*)"} {
		if !strings.Contains(string(args), want) {
			t.Errorf("the agent's arguments lack %q", want)
		}
	}

	// With changes not sent, the session's code does not replace them unasked.
	s.write("src/later.txt", "the session moved on\n")
	base2, bundle2 := s.snapshot()
	meta2 := map[string]any{"link": "sess-1:/", "name": "Shop", "session": "Fix checkout", "base": base2, "paths": []string{"/"}}
	code, o2 := e.send(meta2, bundle2)
	if code != http.StatusConflict || o2.Code != "unsent" || o2.ID != o.ID || o2.Files != 2 || o2.Path != "/p/"+o.ID {
		t.Fatalf("open over unsent changes: %d %+v", code, o2)
	}
	if _, err := os.Stat(filepath.Join(root, "src/later.txt")); err == nil {
		t.Fatal("the copy was replaced")
	}

	// Back to the session: the commits after the base, and only the project's files.
	resp2, bun := e.bridge("GET", "/api/brine/projects/"+o.ID+"/bundle", nil, "")
	head := resp2.Header.Get("X-Vicent-Head")
	if resp2.StatusCode != 200 || resp2.Header.Get("Content-Type") != "application/x-git-bundle" || head != st.Head {
		t.Fatalf("bundle: %d %s head %s", resp2.StatusCode, resp2.Header.Get("Content-Type"), head)
	}
	back := filepath.Join(t.TempDir(), "vicent.bundle")
	if err := os.WriteFile(back, bun, 0o644); err != nil {
		t.Fatal(err)
	}
	s.git("fetch", "-q", back, "refs/heads/vicent:refs/brine/vicent")
	if got := s.git("rev-parse", "refs/brine/vicent"); got != head {
		t.Fatalf("the bundle's head is %s, the header said %s", got, head)
	}
	changed := s.git("diff", "--name-only", base, head)
	if changed != "agent-args.txt\nsrc/home.txt" {
		t.Errorf("what returns:\n%s", changed)
	}
	if all := s.git("ls-tree", "-r", "--name-only", head); strings.Contains(all, "vicent.json") || strings.Contains(all, "package-lock.json") || strings.Contains(all, "node_modules") {
		t.Errorf("Vicent's own files return:\n%s", all)
	}

	// A commit that was never sent is not accepted as returned.
	if code := e.bridgeJSON("POST", "/api/brine/projects/"+o.ID+"/returned", map[string]string{"head": strings.Repeat("a", 40)}, nil); code != http.StatusConflict {
		t.Errorf("returned, a commit of nobody: %d", code)
	}
	if code := e.bridgeJSON("POST", "/api/brine/projects/"+o.ID+"/returned", map[string]string{"head": head}, nil); code != 200 {
		t.Fatalf("returned: %d", code)
	}
	st = e.state(o.ID)
	if st.Base != head || st.Unsent.Files != 0 {
		t.Errorf("after returned: %+v", st)
	}
	if resp, _ := e.bridge("GET", "/api/brine/projects/"+o.ID+"/bundle", nil, ""); resp.StatusCode != http.StatusNoContent || resp.Header.Get("X-Vicent-Head") != head {
		t.Errorf("bundle with nothing new: %d", resp.StatusCode)
	}

	// The person undid that acceptance in the session: the changes count
	// as not sent again, and the same bundle can go once more.
	if code := e.bridgeJSON("POST", "/api/brine/projects/"+o.ID+"/undone", map[string]string{"head": strings.Repeat("a", 40)}, nil); code != http.StatusConflict {
		t.Errorf("undone, an acceptance of nobody: %d", code)
	}
	if code := e.bridgeJSON("POST", "/api/brine/projects/"+o.ID+"/undone", map[string]string{"head": head}, nil); code != 200 {
		t.Fatalf("undone: %d", code)
	}
	if again := e.state(o.ID); again.Base != base || again.Unsent.Files == 0 {
		t.Errorf("after undone: %+v", again)
	}
	if resp, _ := e.bridge("GET", "/api/brine/projects/"+o.ID+"/bundle", nil, ""); resp.StatusCode != 200 || resp.Header.Get("X-Vicent-Head") != head || resp.Header.Get("X-Vicent-Base") != base {
		t.Errorf("the bundle after undone: %d", resp.StatusCode)
	}
	if code := e.bridgeJSON("POST", "/api/brine/projects/"+o.ID+"/undone", map[string]string{"head": head}, nil); code != http.StatusConflict {
		t.Errorf("undone twice: %d", code)
	}
	if code := e.bridgeJSON("POST", "/api/brine/projects/"+o.ID+"/returned", map[string]string{"head": head}, nil); code != 200 {
		t.Fatalf("returned again: %d", code)
	}

	// Opened again with nothing unsent: the copy becomes the session's code.
	code, o3 := e.send(meta2, bundle2)
	if code != 200 || o3.ID != o.ID {
		t.Fatalf("open again after returned: %d %+v", code, o3)
	}
	if _, err := os.Stat(filepath.Join(root, "src/later.txt")); err != nil {
		t.Error("the copy was not brought to the session's code")
	}
	if st = e.state(o.ID); st.Base != base2 || st.Head != base2 || st.Unsent.Files != 0 || len(st.Frames) != 2 {
		t.Errorf("after the update: %+v", st)
	}

	// Replace, when the person agreed: the unsent change goes, but is kept in git.
	st = e.askAndWait(o.ID, "WRITEFILE src/home.txt dropped-later")
	dropped := st.Head
	if st.Unsent.Files != 1 {
		t.Fatalf("before replace: %+v", st)
	}
	meta2["replace"] = true
	if code, o4 := e.send(meta2, bundle2); code != 200 || o4.ID != o.ID {
		t.Fatalf("replace: %d %+v", code, o4)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "src/home.txt")); string(b) != "home\n" {
		t.Errorf("after replace: %q", b)
	}
	copyRepo := &session{t: t, dir: root}
	if kept := copyRepo.git("for-each-ref", "--format=%(objectname)", "refs/vicent/replaced"); kept != dropped {
		t.Errorf("what was replaced is kept as %q, want %s", kept, dropped)
	}

	// A frame for a screen: found when it is there, added when it is not.
	var fr struct{ ID, Name, Path string }
	if code := e.bridgeJSON("POST", "/api/brine/projects/"+o.ID+"/frames", map[string]string{"path": "/login"}, &fr); code != 200 || fr.ID != "login" {
		t.Errorf("find a frame: %d %+v", code, fr)
	}
	if code := e.bridgeJSON("POST", "/api/brine/projects/"+o.ID+"/frames", map[string]string{"name": "Cart", "path": "/cart?step=2"}, &fr); code != http.StatusCreated || fr.ID != "cart" || fr.Name != "Cart" {
		t.Errorf("add a frame: %d %+v", code, fr)
	}
	if code := e.bridgeJSON("POST", "/api/brine/projects/"+o.ID+"/frames", map[string]string{"path": "//evil.example/"}, nil); code != http.StatusBadRequest {
		t.Errorf("a frame out of the app: %d", code)
	}
	if st = e.state(o.ID); st.Unsent.Files != 0 || len(st.Frames) != 3 {
		t.Errorf("frames are Vicent's own, not changes to send: %+v", st)
	}

	// While the agent works, the bundle and a new copy wait.
	if code := e.bridgeJSON("POST", "/api/brine/projects/"+o.ID+"/ask", map[string]string{"text": "SLEEP"}, nil); code != http.StatusAccepted {
		t.Fatalf("ask: %d", code)
	}
	if code := e.bridgeJSON("POST", "/api/brine/projects/"+o.ID+"/ask", map[string]string{"text": "more"}, nil); code != http.StatusConflict {
		t.Errorf("ask while busy: %d", code)
	}
	if resp, b := e.bridge("GET", "/api/brine/projects/"+o.ID+"/bundle", nil, ""); resp.StatusCode != http.StatusConflict || !strings.Contains(string(b), `"busy"`) {
		t.Errorf("bundle while busy: %d %s", resp.StatusCode, b)
	}
	if code, o5 := e.send(meta2, bundle2); code != http.StatusConflict || o5.Code != "busy" {
		t.Errorf("open while busy: %d %+v", code, o5)
	}
	if code := e.bridgeJSON("POST", "/api/brine/projects/"+o.ID+"/cancel", nil, nil); code != 200 {
		t.Errorf("cancel: %d", code)
	}
	for i := 0; e.state(o.ID).Busy; i++ {
		if i > 200 {
			t.Fatal("the run was not stopped")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestBridgeMonorepo(t *testing.T) {
	needNPM(t)
	e := startEmbedded(t)
	s := newSession(t, map[string]string{
		"package.json":              `{"name":"mono","private":true,"workspaces":["apps/*","packages/*"]}` + "\n",
		".gitignore":                "node_modules\n",
		"apps/web/package.json":     fakeApp,
		"apps/web/src/page.txt":     "page\n",
		"packages/ui/package.json":  `{"name":"ui","private":true}` + "\n",
		"packages/ui/src/button.js": "export const Button = 1;\n",
		"apps/api/server.js":        "// the backend\n",
	})
	base, bundle := s.snapshot()
	code, o := e.send(map[string]any{"link": "sess-2:apps/web", "name": "Web", "session": "Monorepo", "base": base, "dir": "apps/web", "paths": []string{"/"}}, bundle)
	if code != http.StatusCreated {
		t.Fatalf("open: %d %+v", code, o)
	}
	root := filepath.Join(e.data, "projects", "web")
	if _, err := os.Stat(filepath.Join(root, "apps/web/vicent.json")); err != nil {
		t.Fatal("vicent.json is not in the app's folder")
	}
	// The agent works from the repository's top, so shared code is in reach.
	st := e.askAndWait(o.ID, "WRITEFILE packages/ui/src/button.js restyled")
	if st.Run.State != "done" || st.Unsent.Files != 1 || st.Unsent.Names[0] != "packages/ui/src/button.js" {
		t.Fatalf("after the change: %+v\n%s", st, e.logs.String())
	}
	// The app runs from its own folder: the page of a frame answers.
	v := e.open(o.ID)
	if v.Dev.State == "failed" {
		t.Fatalf("the app did not start: %+v\n%s", v.Dev, e.logs.String())
	}
	// A folder that has no app is refused, and leaves nothing behind.
	code, bad := e.send(map[string]any{"link": "sess-2:apps/api", "name": "Api", "base": base, "dir": "apps/api"}, bundle)
	if code != http.StatusUnprocessableEntity || bad.Code != "no-app" {
		t.Errorf("a folder without package.json: %d %+v", code, bad)
	}
	if !strings.Contains(bad.Error, "index.html") || strings.Contains(bad.Error, "There is no package.json") {
		t.Errorf("the refusal does not say what would open: %q", bad.Error)
	}
	if _, err := os.Stat(filepath.Join(e.data, "projects", "api")); err == nil {
		t.Error("a refused copy left its folder")
	}
}

// A site of plain files (index.html, no package.json) opens; what a dev
// server or a build writes in it never goes back.
func TestBridgeStaticSite(t *testing.T) {
	e := startEmbedded(t)
	s := newSession(t, map[string]string{
		"index.html":      "<!doctype html><h1>Hi</h1>\n",
		"assets/site.css": "h1 { color: red; }\n",
		"assets/logo.svg": "<svg/>\n",
	})
	base, bundle := s.snapshot()
	code, o := e.send(map[string]any{"link": "sess-s:/", "name": "Site", "session": "Static", "base": base, "dir": "", "paths": []string{"/"}}, bundle)
	if code != http.StatusCreated {
		t.Fatalf("open: %d %+v", code, o)
	}
	root := filepath.Join(e.data, "projects", "site")
	cfg, err := os.ReadFile(filepath.Join(root, "vicent.json"))
	if err != nil || !strings.Contains(string(cfg), "vite@") {
		t.Errorf("vicent.json: %s %v", cfg, err)
	}
	if _, err := os.Stat(filepath.Join(root, "package.json")); err == nil {
		t.Error("a package.json was written in the site")
	}
	for _, f := range []string{"node_modules/.vite/deps/_metadata.json", ".vite/x", ".next/cache/x", "dist/index.html", "public/.astro/x"} {
		p := filepath.Join(root, filepath.FromSlash(f))
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte("{}"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if st := e.state(o.ID); st.Unsent.Files != 0 {
		t.Errorf("caches would go back: %+v", st.Unsent)
	}
}

// The agent is told, first thing, to answer in the language of the
// person's request; a request too short to tell keeps the last one's.
func TestAskInThePersonsLanguage(t *testing.T) {
	e := startEmbedded(t)
	s := newSession(t, map[string]string{"index.html": "<a>Como funciona</a>\n"})
	base, bundle := s.snapshot()
	code, o := e.send(map[string]any{"link": "sess-l:/", "name": "Lang", "base": base, "dir": "", "paths": []string{"/"}}, bundle)
	if code != http.StatusCreated {
		t.Fatalf("open: %d %+v", code, o)
	}
	file := filepath.Join(e.data, "projects", "lang", "agent-prompt.txt")
	for _, c := range []struct{ ask, want string }{
		{`DUMPPROMPT No botão "Como funciona" do topo, troca o texto para "Agende agora".`, "Answer the person in Brazilian Portuguese"},
		{"DUMPPROMPT ok", "Answer the person in Brazilian Portuguese"},
		{`DUMPPROMPT Change the button "Como funciona" to "Agende agora", please.`, "Answer the person in English"},
	} {
		if st := e.askAndWait(o.ID, c.ask); st.Run.State != "done" {
			t.Fatalf("%q: %+v", c.ask, st.Run)
		}
		b, _ := os.ReadFile(file)
		if i := strings.Index(string(b), c.want); i < 0 || i > strings.Index(string(b), "DUMPPROMPT") {
			t.Errorf("%q: the agent was told %q", c.ask, b)
		}
	}
}

func TestBridgeRefuses(t *testing.T) {
	e := startEmbedded(t)
	left := func(what string) {
		t.Helper()
		entries, _ := os.ReadDir(filepath.Join(e.data, "projects"))
		if len(entries) != 0 {
			t.Errorf("%s left a folder behind: %v", what, entries)
			for _, en := range entries {
				os.RemoveAll(filepath.Join(e.data, "projects", en.Name()))
			}
		}
	}
	meta := func(base string) map[string]any {
		return map[string]any{"link": "bad:/", "name": "Bad", "base": base, "paths": []string{"/"}}
	}
	// Links that lead out of the project.
	for name, target := range map[string]string{
		"an absolute link":           "/etc/passwd",
		"a link up and out":          "../../outside",
		"a link through a name, up":  "src/../../outside",
		"a link into the repository": ".git/config",
	} {
		s := newSession(t, map[string]string{"package.json": fakeApp, "src/a.txt": "a\n"})
		if err := os.Symlink(target, filepath.Join(s.dir, "leak")); err != nil {
			t.Fatal(err)
		}
		base, bundle := s.snapshot()
		code, o := e.send(meta(base), bundle)
		if code != http.StatusUnprocessableEntity || o.Code != "refused" || !strings.Contains(o.Error, "link") {
			t.Errorf("%s: %d %+v", name, code, o)
		}
		left(name)
	}
	// A link that stays inside is a link like any other.
	s := newSession(t, map[string]string{"package.json": fakeApp, "src/a.txt": "a\n"})
	if err := os.Symlink("../src/a.txt", filepath.Join(s.dir, "src", "b.txt")); err != nil {
		t.Fatal(err)
	}
	base, bundle := s.snapshot()
	if code, o := e.send(map[string]any{"link": "ok:/", "name": "Fine", "base": base}, bundle); code != http.StatusCreated {
		t.Errorf("a link inside the project: %d %+v", code, o)
	}
	os.RemoveAll(filepath.Join(e.data, "projects", "fine"))

	// A tree with a file called .git: git's own check of what comes in refuses it.
	blob := s.git("hash-object", "-w", filepath.Join(s.dir, "package.json"))
	mk := exec.Command("git", "mktree")
	mk.Dir = s.dir
	mk.Stdin = strings.NewReader("100644 blob " + blob + "\tpackage.json\n100644 blob " + blob + "\t.git\n")
	tree, err := mk.Output()
	if err != nil {
		t.Fatal(err)
	}
	evil := s.git("commit-tree", strings.TrimSpace(string(tree)), "-m", "evil")
	s.git("update-ref", "refs/heads/evil", evil)
	evilBundle := filepath.Join(t.TempDir(), "evil.bundle")
	s.git("bundle", "create", "-q", evilBundle, "refs/heads/evil")
	if code, o := e.send(meta(evil), evilBundle); code != http.StatusUnprocessableEntity || o.Code != "refused" {
		t.Errorf("a file called .git: %d %+v", code, o)
	}
	left("a file called .git")

	// The base must be in the bundle, and the bundle must be one.
	if code, o := e.send(meta(strings.Repeat("b", 40)), bundle); code != http.StatusUnprocessableEntity || !strings.Contains(o.Error, "base") {
		t.Errorf("a base that is not there: %d %+v", code, o)
	}
	left("a missing base")
	junk := filepath.Join(t.TempDir(), "junk")
	_ = os.WriteFile(junk, []byte("#!/bin/sh\necho not a bundle\n"), 0o644)
	if code, o := e.send(meta(base), junk); code != http.StatusUnprocessableEntity || o.Code != "refused" {
		t.Errorf("not a bundle: %d %+v", code, o)
	}
	left("what is not a bundle")

	// What is said about the copy is checked too.
	for name, m := range map[string]map[string]any{
		"no link":              {"name": "X", "base": base},
		"a base that is a ref": {"link": "x", "base": "refs/heads/main"},
		"a folder out":         {"link": "x", "base": base, "dir": "../other"},
		"a folder in .git":     {"link": "x", "base": base, "dir": ".git/hooks"},
		"a path out":           {"link": "x", "base": base, "paths": []string{"//evil.example"}},
	} {
		if code, o := e.send(m, bundle); code != http.StatusBadRequest {
			t.Errorf("%s: %d %+v", name, code, o)
		}
	}
	left("a bad request")
}

// stillsZip is the part "stills": one PNG per name.
func stillsZip(t *testing.T, files map[string][]byte) string {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, b := range files {
		w, _ := zw.Create(name)
		_, _ = w.Write(b)
	}
	_ = zw.Close()
	f := filepath.Join(t.TempDir(), "stills.zip")
	if err := os.WriteFile(f, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return f
}

// sendWith posts a copy with more parts after the bundle.
func (e *embedded) sendWith(meta map[string]any, bundle string, more map[string]string) (int, opened) {
	e.t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	mp, _ := mw.CreateFormField("meta")
	_ = json.NewEncoder(mp).Encode(meta)
	for name, file := range map[string]string{"bundle": bundle} {
		p, _ := mw.CreateFormFile(name, name)
		b, _ := os.ReadFile(file)
		_, _ = p.Write(b)
	}
	for name, file := range more {
		p, _ := mw.CreateFormFile(name, name)
		b, _ := os.ReadFile(file)
		_, _ = p.Write(b)
	}
	_ = mw.Close()
	resp, body := e.bridge("POST", "/api/brine/projects", &buf, mw.FormDataContentType())
	var o opened
	if err := json.Unmarshal(body, &o); err != nil {
		e.t.Fatalf("open: %d %s", resp.StatusCode, body)
	}
	return resp.StatusCode, o
}

type screenState struct {
	ID, Name, Path, View, Reason, Trouble string
	Still                                 bool
	Width, Height                         int
	Samples                               []string
	Detail                                string
	NoCLI                                 bool `json:"no_cli"`
}

func (e *embedded) screens(id string) map[string]screenState {
	e.t.Helper()
	var st struct {
		Frames []screenState `json:"frames"`
	}
	if code := e.bridgeJSON("GET", "/api/brine/projects/"+id, nil, &st); code != 200 {
		e.t.Fatalf("state: %d", code)
	}
	out := map[string]screenState{}
	for _, f := range st.Frames {
		out[f.ID] = f
	}
	return out
}

// A screen always opens: with the session's picture of it while the app
// is not up here, and when its page comes up broken.
func TestBridgeStills(t *testing.T) {
	needNPM(t)
	e := startEmbedded(t)
	// An app whose packages cannot be installed: it never starts here.
	s := newSession(t, map[string]string{
		"package.json": `{"name":"app","private":true,"scripts":{"dev":"exec \"$FAKEDEV\""},"dependencies":{"vicent-no-such-package-xyz":"file:./nowhere.tgz"}}` + "\n",
	})
	base, bundle := s.snapshot()
	png := []byte("\x89PNG\r\n\x1a\na picture")
	with := func(c byte) []byte { return append([]byte(string(png)), c) }
	stills := stillsZip(t, map[string][]byte{
		"0.png":        png,
		"1-phone.png":  with('p'),
		"7.png":        with('2'), // paths.json says which screen
		"2.png":        []byte("<html>not a picture</html>"),
		"3-phone.png":  with('n'),
		"8.png":        png, // of a path that is not a screen of this copy
		"login.png":    png, // not a name of the contract
		"../../up.png": png,
		"paths.json":   []byte(`{"0.png":"/","1-phone.png":"/login","7.png":"/login","3-phone.png":"/none","8.png":"/elsewhere"}`),
	})
	meta := map[string]any{"link": "still:/", "name": "Stills", "base": base, "paths": []string{"/", "/login", "/cart", "/none"}}
	code, o := e.sendWith(meta, bundle, map[string]string{"stills": stills})
	if code != http.StatusCreated {
		t.Fatalf("open: %d %+v", code, o)
	}
	sc := e.screens(o.ID)
	if !sc["home"].Still || !sc["login"].Still || sc["cart"].Still || !sc["none"].Still {
		t.Fatalf("which screens have a picture: %+v", sc)
	}
	// The page gets the picture, and only where there is one.
	resp, body := e.req("GET", e.ui, "/api/projects/"+o.ID+"/frames/login/still", nil, nil)
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "image/png" || body != string(png)+"2" {
		t.Errorf("the still of /login: %d %s %q", resp.StatusCode, resp.Header.Get("Content-Type"), body)
	}
	// A frame as wide as a computer gets the computer's picture; with only the phone's, that one.
	if _, body := e.req("GET", e.ui, "/api/projects/"+o.ID+"/frames/none/still", nil, nil); body != string(png)+"n" {
		t.Errorf("the only picture of /none was not served")
	}
	if n, _ := filepath.Glob(filepath.Join(e.data, "stills", o.ID, "*.png")); len(n) != 4 {
		t.Errorf("pictures kept: %v", n)
	}
	if resp, _ := e.req("GET", e.ui, "/api/projects/"+o.ID+"/frames/cart/still", nil, nil); resp.StatusCode != http.StatusNotFound {
		t.Errorf("a still that is not a picture: %d", resp.StatusCode)
	}
	if _, err := os.Stat(filepath.Join(e.data, "up.png")); err == nil {
		t.Error("a picture was written out of its folder")
	}
	// The app fails to install: every screen with a picture shows it, with why.
	for i := 0; ; i++ {
		sc = e.screens(o.ID)
		if sc["home"].Trouble == "build" {
			break
		}
		if i > 1200 {
			t.Fatalf("the install did not fail: %+v\n%s", sc, e.logs.String())
		}
		time.Sleep(100 * time.Millisecond)
	}
	if sc["home"].View != "still" || !strings.Contains(sc["home"].Reason, "did not start") || sc["home"].Detail == "" {
		t.Errorf("a screen of an app that did not start: %+v", sc["home"])
	}
	if sc["cart"].View == "still" || sc["cart"].Reason == "" {
		t.Errorf("a screen with no picture says why, and does not claim one: %+v", sc["cart"])
	}
	// A frame with no picture gets one from Brine later; only a PNG is taken.
	put := func(fid string, b []byte) int {
		resp, _ := e.bridge("PUT", "/api/brine/projects/"+o.ID+"/frames/"+fid+"/still", bytes.NewReader(b), "image/png")
		return resp.StatusCode
	}
	if c := put("cart", []byte("<html>")); c != http.StatusUnsupportedMediaType {
		t.Errorf("a still that is not a PNG: %d", c)
	}
	if c := put("nope", png); c != http.StatusNotFound {
		t.Errorf("a still for no frame: %d", c)
	}
	if c := put("cart", bytes.Repeat(png, 2<<20)); c != http.StatusRequestEntityTooLarge {
		t.Errorf("a still too large: %d", c)
	}
	if c := put("cart", with('c')); c != http.StatusNoContent {
		t.Fatalf("a still for a frame added later: %d", c)
	}
	if !e.screens(o.ID)["cart"].Still {
		t.Error("the frame does not say it has a picture now")
	}
	// Brine takes back a picture that became wrong; twice is no error.
	for i := 0; i < 2; i++ {
		if resp, _ := e.bridge("DELETE", "/api/brine/projects/"+o.ID+"/frames/cart/still", nil, ""); resp.StatusCode != http.StatusNoContent {
			t.Fatalf("drop %d: %d", i, resp.StatusCode)
		}
	}
	if e.screens(o.ID)["cart"].Still {
		t.Error("the frame still says it has a picture")
	}
	if c := put("cart", with('c')); c != http.StatusNoContent {
		t.Fatalf("the still again: %d", c)
	}
	// A phone-size frame of /login, which has an old phone picture: a fresh
	// picture from Brine (taken at the computer's size) replaces it there too.
	if c := e.json("POST", "/api/projects/"+o.ID+"/frames", map[string]any{"id": "login-phone", "name": "Login phone", "preset": "phone", "path": "/login"}, nil); c != 200 && c != 201 {
		t.Fatalf("phone frame: %d", c)
	}
	if sc := e.screens(o.ID); sc["login-phone"].Width != 390 || sc["login-phone"].Height != 844 || sc["login"].Width == 0 {
		t.Errorf("the frames' sizes: %+v %+v", sc["login-phone"], sc["login"])
	}
	if _, body := e.req("GET", e.ui, "/api/projects/"+o.ID+"/frames/login-phone/still", nil, nil); body != string(png)+"p" {
		t.Fatalf("the phone frame before: %q", body)
	}
	if c := put("login", with('N')); c != http.StatusNoContent {
		t.Fatalf("a fresh still of /login: %d", c)
	}
	if _, body := e.req("GET", e.ui, "/api/projects/"+o.ID+"/frames/login-phone/still", nil, nil); body != string(png)+"N" {
		t.Errorf("the phone frame still shows an old picture: %q", body)
	}
	if n, _ := filepath.Glob(filepath.Join(e.data, "stills", o.ID, "*.png")); len(n) != 4 {
		t.Errorf("pictures after the fresh one: %v", n)
	}
	// The session's code again, with a picture of "/" only: the pictures of
	// the frames that stay are kept until new ones come (/none's frame stays
	// too, though the session no longer names it).
	meta["paths"] = []string{"/", "/login", "/cart"}
	if code, o2 := e.sendWith(meta, bundle, map[string]string{"stills": stillsZip(t, map[string][]byte{"0.png": with('h')})}); code != http.StatusOK {
		t.Fatalf("again: %d %+v", code, o2)
	}
	if _, body := e.req("GET", e.ui, "/api/projects/"+o.ID+"/frames/login/still", nil, nil); body != string(png)+"N" {
		t.Errorf("the picture of a screen that stays was lost: %q", body)
	}
	if _, body := e.req("GET", e.ui, "/api/projects/"+o.ID+"/frames/home/still", nil, nil); body != string(png)+"h" {
		t.Errorf("the new picture of /: %q", body)
	}
	if n, _ := filepath.Glob(filepath.Join(e.data, "stills", o.ID, "*.png")); len(n) != 4 {
		t.Errorf("pictures kept after the session's code came again: %v", n)
	}
	// Nothing of this is in the project: it has no changes to send.
	if st := e.state(o.ID); st.Unsent.Files != 0 {
		t.Errorf("unsent: %+v", st.Unsent)
	}
}

// What the watch in a frame's page says decides how the frame is shown.
func TestBridgeScreenHealth(t *testing.T) {
	needNPM(t)
	e := startEmbedded(t)
	s := newSession(t, map[string]string{"package.json": fakeApp})
	base, bundle := s.snapshot()
	png := append([]byte("\x89PNG\r\n\x1a\n"), []byte("a picture")...)
	code, o := e.sendWith(map[string]any{"link": "health:/", "name": "Health", "base": base, "paths": []string{"/", "/account"}},
		bundle, map[string]string{"stills": stillsZip(t, map[string][]byte{"0.png": png, "1.png": png})})
	if code != http.StatusCreated {
		t.Fatalf("open: %d %+v", code, o)
	}
	e.waitRunning(o.ID)
	if sc := e.screens(o.ID); sc["home"].View != "live" || sc["account"].View != "live" {
		t.Fatalf("a running app's screens: %+v", sc)
	}
	report := func(frame string, rep map[string]any) screenState {
		t.Helper()
		var out struct {
			Screen screenState `json:"screen"`
		}
		if code := e.json("POST", "/api/projects/"+o.ID+"/frames/"+frame+"/health", rep, &out); code != 200 {
			t.Fatalf("health: %d", code)
		}
		return out.Screen
	}
	for name, c := range map[string]struct {
		rep     map[string]any
		view    string
		trouble string
		says    string
	}{
		"fine":            {map[string]any{"first": "/", "path": "/", "state": "complete"}, "live", "", ""},
		"a build error":   {map[string]any{"first": "/", "path": "/", "overlay": "Failed to resolve import \"./missing\"\n  at src/App.tsx"}, "still", "build", "Failed to resolve import"},
		"an error page":   {map[string]any{"first": "/", "path": "/", "page": "Internal Server Error"}, "still", "page", "Internal Server Error"},
		"an empty page":   {map[string]any{"first": "/", "path": "/", "blank": true}, "still", "blank", "empty"},
		"sent to sign in": {map[string]any{"first": "/", "path": "/login?next=%2F"}, "still", "sign-in", "sign in"},
		"data refused":    {map[string]any{"first": "/", "path": "/", "failed": []map[string]any{{"method": "GET", "url": "/api/me", "status": 401}}}, "still", "sign-in", "sign in"},
		"data failed":     {map[string]any{"first": "/", "path": "/", "failed": []map[string]any{{"method": "GET", "url": "/api/products?…", "status": 500}}}, "still", "requests", "GET /api/products?… (500)"},
		"sample data":     {map[string]any{"first": "/", "path": "/", "samples": []string{"GET /api/products"}}, "sample", "", "GET /api/products"},
	} {
		got := report("home", c.rep)
		if got.View != c.view || got.Trouble != c.trouble || !strings.Contains(got.Reason, c.says) {
			t.Errorf("%s: %+v", name, got)
		}
	}
	// What a page says is data: it is cut and cleaned, never shown as it came.
	got := report("home", map[string]any{"first": "/", "path": "/", "overlay": strings.Repeat("x", 5000) + "‮<script>", "failed": []map[string]any{{"method": "GET /etc", "url": "/a", "status": 500}}})
	if len(got.Reason) > 400 || strings.Contains(got.Reason, "‮") {
		t.Errorf("a long, odd report: %q", got.Reason)
	}
	// The other frame is its own.
	if sc := e.screens(o.ID); sc["account"].View != "live" {
		t.Errorf("the other frame: %+v", sc["account"])
	}
	// A server that sends to its sign-in page does it before the page's
	// code runs: the page only ever saw /login, and the frame's path says
	// it was meant to be somewhere else.
	if got := report("account", map[string]any{"first": "/login", "path": "/login"}); got.Trouble != "sign-in" {
		t.Errorf("sent to sign in by the server: %+v", got)
	}
}

func (e *embedded) waitRunning(id string) {
	e.t.Helper()
	for i := 0; ; i++ {
		st := e.state(id)
		if st.Dev.State == "running" {
			return
		}
		if st.Dev.State == "failed" || i > 1200 {
			e.t.Fatalf("the app did not start: %+v\n%s", st.Dev, e.logs.String())
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// The session's own ports, here: Brine opens the tunnel for a project that
// is open in Vicent, and it ends when the project closes.
func TestBridgeTunnel(t *testing.T) {
	needNPM(t)
	e := startEmbedded(t)
	s := newSession(t, map[string]string{"package.json": fakeApp})
	base, bundle := s.snapshot()
	code, o := e.send(map[string]any{"link": "tunnel:/", "name": "Tunnel", "base": base}, bundle)
	if code != http.StatusCreated {
		t.Fatalf("open: %d %+v", code, o)
	}
	e.waitRunning(o.ID)
	// The session's API: a server of the test's, reached by another port
	// than the one both ends call it by.
	backend, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer backend.Close()
	go func() {
		_ = http.Serve(backend, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "from the session") }))
	}()
	port := freePortNumber(t)
	hdr := http.Header{"X-Vicent-Embed": {embedSecret}}
	dial := func(p int) (net.Conn, error) { return net.Dial("tcp", backend.Addr().String()) }
	address := "ws://" + e.ui + "/api/brine/projects/" + o.ID + "/tunnel"

	// Without the secret there is no tunnel; nor for a browser.
	if _, err := tunneltest.Open(address, nil, dial); err == nil {
		t.Fatal("a tunnel without the secret")
	}
	if _, err := tunneltest.Open(address, http.Header{"X-Vicent-Embed": {embedSecret}, "Origin": {publicPreview}}, dial); err == nil {
		t.Fatal("a tunnel for a page")
	}
	peer, err := tunneltest.Open(address, hdr, dial)
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close()
	uiPort, _ := strconv.Atoi(e.ui[strings.LastIndex(e.ui, ":")+1:])
	framesPort, _ := strconv.Atoi(e.frames[strings.LastIndex(e.frames, ":")+1:])
	said := peer.Ports(port, uiPort, framesPort)
	for _, p := range said {
		if p.OK != (p.Port == port) {
			t.Errorf("port %d: %+v", p.Port, p)
		}
	}
	resp, err := http.Get("http://127.0.0.1:" + strconv.Itoa(port) + "/api/products")
	if err != nil {
		t.Fatalf("the session's port, from Vicent's side: %v", err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(b) != "from the session" {
		t.Errorf("through the tunnel: %q", b)
	}
	var st struct {
		Open   bool `json:"open"`
		Tunnel struct {
			Connected bool `json:"connected"`
			Ports     []struct {
				Port int  `json:"port"`
				OK   bool `json:"ok"`
			} `json:"ports"`
		} `json:"tunnel"`
	}
	e.bridgeJSON("GET", "/api/brine/projects/"+o.ID, nil, &st)
	if !st.Open || !st.Tunnel.Connected || len(st.Tunnel.Ports) != 3 {
		t.Errorf("state: %+v", st)
	}
	// Another project takes the frames: this one closes, and its tunnel with it.
	other, _ := e.newProject("Other")
	e.open(other)
	select {
	case <-peer.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("the tunnel outlived its project")
	}
	if c, err := net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(port), time.Second); err == nil {
		c.Close()
		t.Error("the session's port still answers here")
	}
	// A project that is not open has no tunnel.
	_, err = tunneltest.Open(address, hdr, dial)
	var he *ws.HandshakeError
	if !errors.As(err, &he) || he.Status != http.StatusConflict {
		t.Errorf("a tunnel for a closed project: %v", err)
	}
}

func freePortNumber(t *testing.T) int {
	addr := freeAddr(t)
	n, _ := strconv.Atoi(addr[strings.LastIndex(addr, ":")+1:])
	return n
}

// The app's settings: lent to the dev server, in memory, and nowhere else.
func TestBridgeSettings(t *testing.T) {
	needNPM(t)
	e := startEmbedded(t)
	s := newSession(t, map[string]string{"package.json": `{"name":"app","private":true,"scripts":{"dev":"echo starting with $API_KEY; exec \"$FAKEDEV\""}}` + "\n"})
	base, bundle := s.snapshot()
	code, o := e.send(map[string]any{"link": "env:/", "name": "Settings", "base": base}, bundle)
	if code != http.StatusCreated {
		t.Fatalf("open: %d %+v", code, o)
	}
	e.waitRunning(o.ID)
	// Made here, so that it is nowhere but where this test puts it.
	value := "kept-" + strings.Repeat("z9", 12)
	var out struct {
		Settings int      `json:"settings"`
		Skipped  []string `json:"skipped"`
	}
	vars := map[string]string{"API_KEY": value, "DATABASE_URL": "postgres://u:" + value + "@127.0.0.1:5432/db", "PATH": "/evil", "NODE_OPTIONS": "--require /evil.js", "VICENT_DATA_DIR": "/evil", "not a name": "x"}
	if code := e.bridgeJSON("POST", "/api/brine/projects/"+o.ID+"/env", map[string]any{"vars": vars}, &out); code != 200 || out.Settings != 2 || strings.Join(out.Skipped, ",") != "NODE_OPTIONS,PATH,VICENT_DATA_DIR" {
		t.Fatalf("env: %d %+v", code, out)
	}
	devEnv := func() string {
		t.Helper()
		for i := 0; ; i++ {
			resp, body := e.req("GET", e.frames, "/__env", nil, map[string]string{"Sec-Fetch-Dest": "iframe"})
			if resp.StatusCode == 200 {
				env, _, _ := strings.Cut(body, "--- request")
				return env
			}
			if i > 300 {
				t.Fatalf("the app did not come back: %d", resp.StatusCode)
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	// The app starts again with them.
	for i := 0; !strings.Contains(devEnv(), "API_KEY="+value); i++ {
		if i > 100 {
			t.Fatal("the dev server did not get the settings")
		}
		time.Sleep(100 * time.Millisecond)
	}
	if env := devEnv(); !strings.Contains(env, "DATABASE_URL=postgres://") || strings.Contains(env, "PATH=/evil") || strings.Contains(env, "/evil.js") {
		t.Errorf("the dev server's environment:\n%s", env)
	}
	// The agent's process does not have them.
	st := e.askAndWait(o.ID, "DUMPENV")
	root := filepath.Join(e.data, "projects", "settings")
	agentEnv, _ := os.ReadFile(filepath.Join(root, "agent-env.txt"))
	if len(agentEnv) == 0 || strings.Contains(string(agentEnv), value) || strings.Contains(string(agentEnv), "API_KEY=") {
		t.Errorf("the agent's environment has the settings (or was not read): %d bytes", len(agentEnv))
	}
	args := e.askAndWait(o.ID, "DUMPARGS")
	_ = args
	if b, _ := os.ReadFile(filepath.Join(root, "agent-args.txt")); !strings.Contains(string(b), "Read(//proc/**)") {
		t.Error("the agent may read /proc, where the dev server's environment is")
	}
	// Nowhere on the disk, in what Vicent says, or in what goes back.
	var where []string
	_ = filepath.WalkDir(e.data, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if b, err := os.ReadFile(p); err == nil && bytes.Contains(b, []byte(value)) {
			where = append(where, p)
		}
		return nil
	})
	if len(where) > 0 {
		t.Errorf("the settings were written to the disk: %v", where)
	}
	if strings.Contains(e.logs.String(), value) {
		t.Error("the settings are in Vicent's log")
	}
	for _, path := range []string{"/api/brine/projects/" + o.ID, "/api/projects/" + o.ID, "/api/projects/" + o.ID + "/chat", "/api/projects/" + o.ID + "/screens"} {
		var body string
		if strings.HasPrefix(path, "/api/brine") {
			_, b := e.bridge("GET", path, nil, "")
			body = string(b)
		} else {
			_, body = e.req("GET", e.ui, path, nil, nil)
		}
		if strings.Contains(body, value) || strings.Contains(body, "DATABASE_URL") {
			t.Errorf("GET %s tells the settings", path)
		}
	}
	// The dev server printed one: the line Vicent keeps has it struck out.
	var view struct {
		Dev struct {
			Log []string `json:"log"`
		} `json:"dev"`
		Brine struct {
			Settings int `json:"settings"`
		} `json:"brine"`
	}
	_, body := e.req("GET", e.ui, "/api/projects/"+o.ID, nil, nil)
	_ = json.Unmarshal([]byte(body), &view)
	if view.Brine.Settings != 2 || !strings.Contains(strings.Join(view.Dev.Log, "\n"), "starting with •••") {
		t.Errorf("the page's view: settings %d, log %q", view.Brine.Settings, view.Dev.Log)
	}
	resp, bun := e.bridge("GET", "/api/brine/projects/"+o.ID+"/bundle", nil, "")
	if st = e.state(o.ID); resp.StatusCode != 200 || bytes.Contains(bun, []byte(value)) || strings.Join(st.Unsent.Names, ",") != "agent-args.txt,agent-env.txt" {
		t.Errorf("the bundle: %d, unsent %+v", resp.StatusCode, st.Unsent)
	}
	// Taken back: the app starts again without them.
	if code := e.bridgeJSON("DELETE", "/api/brine/projects/"+o.ID+"/env", nil, &out); code != 200 || out.Settings != 0 {
		t.Fatalf("env taken back: %d %+v", code, out)
	}
	for i := 0; strings.Contains(devEnv(), "API_KEY="); i++ {
		if i > 100 {
			t.Fatal("the dev server kept the settings")
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// A screen that still fails is repaired in a layer of the preview alone:
// an API the pages ask, a service the app's server asks, a signed-in
// user. Once per cause, stoppable, and never in what goes back.
func TestBridgeRepair(t *testing.T) {
	needNPM(t)
	claude := t.TempDir()
	if err := os.WriteFile(filepath.Join(claude, ".credentials.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	plan := filepath.Join(t.TempDir(), "plan.json")
	api, db := freeAddr(t), freeAddr(t)
	_, apiPort, _ := net.SplitHostPort(api)
	_, dbPort, _ := net.SplitHostPort(db)
	write := func(v string) {
		if err := os.WriteFile(plan, []byte(v), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"answers":[{"method":"GET","path":"/api/products","body":"[{\"name\":\"Sourdough\"}]"},{"path":"/app.js","type":"text/javascript","body":"alert(1)"}],` +
		`"cookies":[{"name":"session","value":"sample"},{"name":"vicent-epoch","value":"x"}],` +
		`"services":[{"port":` + dbPort + `,"answers":[{"path":"/notes","body":"[\"a sample note\"]"}]},{"port":22,"answers":[]}],"note":"Sample notes and a sample user."}`)
	e := startEmbeddedWith(t, "CLAUDE_CONFIG_DIR="+claude, "FAKE_REPAIR="+plan)
	s := newSession(t, map[string]string{
		".gitignore":   "node_modules\n",
		"package.json": `{"name":"app","private":true,"scripts":{"dev":"FAKE_SIGNIN=1 FAKE_API_PORT=` + apiPort + ` FAKE_DB_PORT=` + dbPort + ` exec \"$FAKEDEV\""}}` + "\n",
	})
	base, bundle := s.snapshot()
	code, o := e.send(map[string]any{"link": "repair:/", "name": "Repair", "base": base, "paths": []string{"/", "/notes", "/account"}}, bundle)
	if code != http.StatusCreated {
		t.Fatalf("open: %d %+v", code, o)
	}
	e.waitRunning(o.ID)
	calls := func() int {
		b, _ := os.ReadFile(plan + ".calls")
		return strings.Count(string(b), "\n")
	}
	until := func(what string, ok func(map[string]screenState) bool) map[string]screenState {
		t.Helper()
		for i := 0; ; i++ {
			sc := e.screens(o.ID)
			if ok(sc) {
				return sc
			}
			if i > 600 {
				t.Fatalf("%s: %+v (repairs: %d)\n%s", what, sc, calls(), e.logs.String())
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	// The server's service and its sign-in: found by Vicent's own look, repaired by itself.
	sc := until("notes and account repaired", func(sc map[string]screenState) bool {
		return sc["notes"].View == "sample" && sc["account"].View == "sample"
	})
	if !strings.Contains(strings.Join(sc["notes"].Samples, ","), "port "+dbPort) || !strings.Contains(strings.Join(sc["account"].Samples, ","), "signed-in") {
		t.Errorf("what stands in is not said: %+v", sc)
	}
	resp, body := e.req("GET", e.frames, "/notes", nil, map[string]string{"Sec-Fetch-Dest": "iframe"})
	if resp.StatusCode != 200 || !strings.Contains(body, "a sample note") {
		t.Errorf("the notes page with the sample service: %d %s", resp.StatusCode, body)
	}
	// What the page asks and fails: told by the page's watch.
	report := map[string]any{"first": "/", "path": "/", "failed": []map[string]any{{"method": "GET", "url": "/api/products?page=1", "status": 502}}}
	before := calls()
	if code := e.json("POST", "/api/projects/"+o.ID+"/frames/home/health", report, nil); code != 200 {
		t.Fatalf("health: %d", code)
	}
	for i := 0; calls() == before; i++ {
		if i > 400 {
			t.Fatal("no repair for a failed request")
		}
		time.Sleep(50 * time.Millisecond)
	}
	for i := 0; ; i++ {
		resp, body = e.req("GET", e.frames, "/api/products?page=1", nil, nil)
		if resp.Header.Get("X-Vicent-Sample") != "" {
			break
		}
		if i > 400 {
			t.Fatalf("no sample for the failed request: %d %s", resp.StatusCode, body)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if resp.StatusCode != 200 || !strings.Contains(body, "Sourdough") || !strings.HasPrefix(resp.Header.Get("Content-Type"), "application/json") {
		t.Errorf("the sample answer: %d %q %s", resp.StatusCode, resp.Header.Get("Content-Type"), body)
	}
	// What a layer may not hold: a script, Vicent's own cookie, a port below 1024.
	if resp, body := e.req("GET", e.frames, "/app.js", nil, nil); strings.Contains(body, "alert(1)") && resp.Header.Get("Content-Type") != "application/json; charset=utf-8" {
		t.Errorf("a sample served as a script: %q", resp.Header.Get("Content-Type"))
	}
	layer, _ := os.ReadFile(filepath.Join(e.data, "samples", o.ID+".json"))
	if strings.Contains(string(layer), "vicent-epoch") || strings.Contains(string(layer), `"port":22`) {
		t.Errorf("the layer kept what it may not: %s", layer)
	}
	// Once per cause: the same failure again asks nobody.
	n := calls()
	_ = e.json("POST", "/api/projects/"+o.ID+"/frames/home/health", map[string]any{"first": "/", "path": "/"}, nil)
	_ = e.json("POST", "/api/projects/"+o.ID+"/frames/home/health", report, nil)
	time.Sleep(500 * time.Millisecond)
	if calls() != n {
		t.Errorf("the same cause was repaired again: %d calls, then %d", n, calls())
	}
	// Nothing of it is in the project, or in what goes back.
	if resp, _ := e.bridge("GET", "/api/brine/projects/"+o.ID+"/bundle", nil, ""); resp.StatusCode != http.StatusNoContent {
		t.Errorf("the repair made something to send back: %d", resp.StatusCode)
	}
	// "Try again" may repair once more, and the person can stop it.
	if err := os.WriteFile(plan+".sleep", nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if code := e.json("POST", "/api/projects/"+o.ID+"/repair", nil, nil); code != 200 {
		t.Fatalf("again: %d", code)
	}
	_ = e.json("POST", "/api/projects/"+o.ID+"/frames/home/health", report, nil)
	var st struct {
		Frames []struct {
			ID        string `json:"id"`
			Repairing bool   `json:"repairing"`
		} `json:"frames"`
	}
	repairing := func() bool {
		st.Frames = nil // "repairing" is left out when false
		_ = e.bridgeJSON("GET", "/api/brine/projects/"+o.ID, nil, &st)
		for _, f := range st.Frames {
			if f.Repairing {
				return true
			}
		}
		return false
	}
	for i := 0; !repairing(); i++ {
		if i > 400 {
			t.Fatal("no repair after Try again")
		}
		time.Sleep(50 * time.Millisecond)
	}
	if code := e.json("POST", "/api/projects/"+o.ID+"/repair/cancel", nil, nil); code != 200 || repairing() {
		t.Errorf("stop: %d, still repairing", code)
	}
	// The person takes the samples away.
	if code := e.json("DELETE", "/api/projects/"+o.ID+"/samples", nil, nil); code != 200 {
		t.Fatalf("remove: %d", code)
	}
	if resp, _ := e.req("GET", e.frames, "/api/products", nil, nil); resp.Header.Get("X-Vicent-Sample") != "" {
		t.Error("a sample answered after the samples were taken away")
	}
}

// Without a Claude account a failing screen still shows the session's
// picture, and says what Claude would do; nobody is asked.
func TestBridgeRepairNoClaude(t *testing.T) {
	needNPM(t)
	plan := filepath.Join(t.TempDir(), "plan.json")
	// No Claude at all, whatever the computer running the test has: on a
	// Mac, an installed claude counts as signed in (its sign-in is in the
	// Keychain), so its program is not given.
	e := startEmbeddedWith(t, "CLAUDE_CONFIG_DIR="+t.TempDir(), "HOME="+t.TempDir(), "VICENT_CLAUDE_BIN="+filepath.Join(t.TempDir(), "no-claude"),
		"FAKE_REPAIR="+plan, "ANTHROPIC_API_KEY=", "CLAUDE_CODE_OAUTH_TOKEN=")
	s := newSession(t, map[string]string{"package.json": `{"name":"app","private":true,"scripts":{"dev":"FAKE_SIGNIN=1 exec \"$FAKEDEV\""}}` + "\n"})
	base, bundle := s.snapshot()
	png := []byte("\x89PNG\r\n\x1a\nthe account")
	code, o := e.sendWith(map[string]any{"link": "noclaude:/", "name": "No Claude", "base": base, "paths": []string{"/", "/account"}}, bundle,
		map[string]string{"stills": stillsZip(t, map[string][]byte{"1.png": png})})
	if code != http.StatusCreated {
		t.Fatalf("open: %d %+v", code, o)
	}
	e.waitRunning(o.ID)
	for i := 0; ; i++ {
		sc := e.screens(o.ID)["account"]
		if sc.View == "still" && sc.Trouble == "sign-in" {
			if !strings.Contains(sc.Reason, "With Claude connected") || !sc.NoCLI {
				t.Errorf("the reason: %q", sc.Reason)
			}
			break
		}
		if i > 600 {
			t.Fatalf("account: %+v", sc)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if _, body := e.req("GET", e.ui, "/api/projects/"+o.ID+"/frames/account/still", nil, nil); body != string(png) {
		t.Error("the picture is not served")
	}
	if _, err := os.Stat(plan + ".calls"); err == nil {
		t.Error("a repair ran without Claude")
	}
}

// While Brine's tunnel to the session's server is still to come, a page's
// failed requests are not a trouble yet, and no repair starts; when the
// wait is over they are.
func TestTunnelAwaited(t *testing.T) {
	needNPM(t)
	plan := filepath.Join(t.TempDir(), "plan.json")
	e := startEmbeddedWith(t, "VICENT_TUNNEL_WAIT=4s", "FAKE_REPAIR="+plan)
	s := newSession(t, map[string]string{"package.json": `{"name":"app","private":true,"scripts":{"dev":"exec \"$FAKEDEV\""}}` + "\n"})
	base, bundle := s.snapshot()
	code, o := e.sendWith(map[string]any{"link": "tunnel:/", "name": "Tunnel", "base": base, "paths": []string{"/"}}, bundle, nil)
	if code != http.StatusCreated {
		t.Fatalf("open: %d %+v", code, o)
	}
	opened := time.Now()
	e.waitRunning(o.ID)
	report := map[string]any{"first": "/", "path": "/", "failed": []map[string]any{{"method": "GET", "url": "/api/products", "status": 502}}}
	if code := e.json("POST", "/api/projects/"+o.ID+"/frames/home/health", report, nil); code != 200 {
		t.Fatalf("health: %d", code)
	}
	if time.Since(opened) > 3*time.Second {
		t.Skip("the app took too long to start to see the wait")
	}
	sc := e.screens(o.ID)["home"]
	if sc.Trouble != "" || sc.View != "live" || !strings.Contains(sc.Reason, "Connecting to the session's server") {
		t.Fatalf("while the tunnel is awaited: %+v", sc)
	}
	if _, err := os.Stat(plan + ".calls"); err == nil {
		t.Error("a repair started while the tunnel was awaited")
	}
	// The wait is over: the page looks again, and the failure counts.
	time.Sleep(time.Until(opened.Add(5500 * time.Millisecond)))
	if sc := e.screens(o.ID)["home"]; sc.Reason != "" {
		t.Errorf("after the wait, what the page said is forgotten: %+v", sc)
	}
	_ = e.json("POST", "/api/projects/"+o.ID+"/frames/home/health", report, nil)
	if sc := e.screens(o.ID)["home"]; sc.Trouble != "requests" {
		t.Errorf("after the wait: %+v", sc)
	}
}

// While Vicent installs the app's packages, the lockfile the install
// writes is not a change made outside Vicent: the bundle for the session
// waits for the install, so it never carries it, and the head it names is
// the one Brine saw.
func TestBundleWaitsForInstall(t *testing.T) {
	bin := t.TempDir()
	// A slow npm that rewrites the lockfile, as a real install may.
	os.WriteFile(filepath.Join(bin, "npm"), []byte(`#!/bin/sh
case "$1" in
install|ci) echo '{"lockfileVersion":3,"rewritten":true}' > package-lock.json; sleep 3; mkdir -p node_modules ;;
run) exec "$FAKEDEV" ;;
esac
`), 0o755)
	e := startEmbeddedWith(t, "PATH="+bin+":"+os.Getenv("PATH"))
	s := newSession(t, map[string]string{
		"package.json":      `{"name":"app","private":true,"scripts":{"dev":"vite"}}` + "\n",
		"package-lock.json": `{"lockfileVersion":3}` + "\n",
	})
	base, bundle := s.snapshot()
	code, o := e.send(map[string]any{"link": "install:/", "name": "Install", "base": base, "paths": []string{"/"}}, bundle)
	if code != http.StatusCreated {
		t.Fatalf("open: %d %+v", code, o)
	}
	for i := 0; e.state(o.ID).Dev.State != "installing"; i++ {
		if i > 200 {
			t.Skip("the install was never seen running")
		}
		time.Sleep(25 * time.Millisecond)
	}
	resp, body := e.bridge("GET", "/api/brine/projects/"+o.ID+"/bundle", nil, "")
	if head := resp.Header.Get("X-Vicent-Head"); head != base || resp.StatusCode != http.StatusNoContent {
		t.Fatalf("the bundle during the install: %d head %s (base %s) %d bytes", resp.StatusCode, head, base, len(body))
	}
	if st := e.state(o.ID); st.Head != base || st.Unsent.Files != 0 {
		t.Fatalf("after the install: %+v", st)
	}
}

// The look after the wait for the tunnel forgets what was seen of sign-in;
// with no page open to look again, the daemon does, so a screen that asks
// to sign in is never left as fine.
func TestRecheckWithNoPage(t *testing.T) {
	needNPM(t)
	e := startEmbeddedWith(t, "VICENT_TUNNEL_WAIT=3s", "CLAUDE_CONFIG_DIR="+t.TempDir(), "HOME="+t.TempDir(), "VICENT_CLAUDE_BIN="+filepath.Join(t.TempDir(), "no-claude"))
	s := newSession(t, map[string]string{"package.json": `{"name":"app","private":true,"scripts":{"dev":"FAKE_SIGNIN=1 exec \"$FAKEDEV\""}}` + "\n"})
	base, bundle := s.snapshot()
	code, o := e.sendWith(map[string]any{"link": "recheck:/", "name": "Recheck", "base": base, "paths": []string{"/", "/account"}}, bundle, nil)
	if code != http.StatusCreated {
		t.Fatalf("open: %d %+v", code, o)
	}
	opened := time.Now()
	e.waitRunning(o.ID)
	for i := 0; e.screens(o.ID)["account"].Trouble != "sign-in"; i++ {
		if i > 200 {
			t.Fatalf("the daemon's look did not see the sign-in: %+v", e.screens(o.ID)["account"])
		}
		time.Sleep(20 * time.Millisecond)
	}
	if time.Since(opened) > 3*time.Second {
		t.Skip("the app took too long to start to see the look before the recheck")
	}
	// The recheck comes at 4 s; the daemon's look after it takes a moment.
	time.Sleep(time.Until(opened.Add(6 * time.Second)))
	if sc := e.screens(o.ID)["account"]; sc.Trouble != "sign-in" {
		t.Errorf("after the recheck with no page open: %+v", sc)
	}
}

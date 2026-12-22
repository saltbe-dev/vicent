package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/saltbe-dev/vicent/internal/agent"
	"github.com/saltbe-dev/vicent/internal/devserver"
	"github.com/saltbe-dev/vicent/internal/embed"
	"github.com/saltbe-dev/vicent/internal/events"
	"github.com/saltbe-dev/vicent/internal/gitx"
	"github.com/saltbe-dev/vicent/internal/project"
	"github.com/saltbe-dev/vicent/internal/shot"
	"github.com/saltbe-dev/vicent/internal/state"
	"github.com/saltbe-dev/vicent/internal/tunnel"
	"github.com/saltbe-dev/vicent/internal/webapp"
	"github.com/saltbe-dev/vicent/internal/ws"
)

// The bridge between a session of Brine and Vicent (docs/brine-embed.md,
// "The bridge"). A session's app opens in Vicent as a copy; what is changed
// here goes back when the person sends it, and enters the session's code
// only after they accept it there. Code crosses as git bundles, and only
// Brine's server calls these: its proxy answers 404 to a browser.

// BridgePath is where the bridge is served, in the embedded mode only.
const BridgePath = "/api/brine"

// BridgeAPI is the bridge's version.
const BridgeAPI = 1

// MaxBundle is the largest bundle a session may send.
var MaxBundle int64 = 1 << 30

const maxMeta = 64 << 10

func isBridge(p string) bool { return p == BridgePath || strings.HasPrefix(p, BridgePath+"/") }

// bridge serves /api/brine. The secret was checked already. A browser
// cannot be who asks: what a browser adds to a request by itself
// (Sec-Fetch-*) or an Origin that is not Vicent's own page is answered as
// Brine's proxy would, with 404.
func (s *Server) bridge() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+BridgePath, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]int{"api": BridgeAPI})
	})
	mux.HandleFunc("POST "+BridgePath+"/projects", s.bridgeOpen)
	mux.HandleFunc("PUT "+BridgePath+"/clis", s.bridgeCLIs)
	mux.HandleFunc("PUT "+BridgePath+"/projects/{id}/references/{ref}", s.bridgeRef)
	mux.HandleFunc("DELETE "+BridgePath+"/projects/{id}/references/{ref}", s.bridgeRemoveRef)
	mux.HandleFunc("GET "+BridgePath+"/projects/{id}", s.bridgeStatus)
	mux.HandleFunc("GET "+BridgePath+"/projects/{id}/bundle", s.bridgeBundle)
	mux.HandleFunc("POST "+BridgePath+"/projects/{id}/returned", s.bridgeReturned)
	mux.HandleFunc("POST "+BridgePath+"/projects/{id}/undone", s.bridgeUndone)
	mux.HandleFunc("POST "+BridgePath+"/projects/{id}/frames", s.bridgeFrame)
	mux.HandleFunc("POST "+BridgePath+"/projects/{id}/ask", s.bridgeAsk)
	mux.HandleFunc("POST "+BridgePath+"/projects/{id}/cancel", s.cancel)
	mux.HandleFunc("GET "+BridgePath+"/projects/{id}/frames/{fid}/shot", s.bridgeShot)
	mux.HandleFunc("PUT "+BridgePath+"/projects/{id}/frames/{fid}/still", s.bridgeStill)
	mux.HandleFunc("DELETE "+BridgePath+"/projects/{id}/frames/{fid}/still", s.bridgeDropStill)
	mux.HandleFunc("GET "+BridgePath+"/projects/{id}/tunnel", s.bridgeTunnel)
	mux.HandleFunc("POST "+BridgePath+"/projects/{id}/env", s.bridgeEnv)
	mux.HandleFunc("DELETE "+BridgePath+"/projects/{id}/env", s.bridgeEnv)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		h := r.Header
		browser := h.Get("Sec-Fetch-Site") != "" || h.Get("Sec-Fetch-Mode") != "" || h.Get("Sec-Fetch-Dest") != ""
		if o := h.Get("Origin"); o != "" && o != h.Get(embed.HeaderUIOrigin) {
			browser = true
		}
		if browser {
			writeErr(w, http.StatusNotFound, errors.New("not found"))
			return
		}
		if r.Method == http.MethodPost && r.URL.Path == BridgePath+"/projects" {
			s.working.Add(1)
			defer s.working.Add(-1)
		}
		mux.ServeHTTP(w, r)
	})
}

// coded is an error Brine tells apart by a word.
func coded(w http.ResponseWriter, status int, code, msg string, more ...map[string]any) {
	out := map[string]any{"error": msg, "code": code}
	for _, m := range more {
		for k, v := range m {
			out[k] = v
		}
	}
	writeJSON(w, status, out)
}

// linked is a project that came from a session, by its id.
func (s *Server) linked(w http.ResponseWriter, r *http.Request) (state.Project, bool) {
	p, err := s.project(r.PathValue("id"))
	if err == nil && p.Brine == nil {
		err = state.ErrNoProject
	}
	if err != nil {
		s.fail(w, err)
		return p, false
	}
	return p, true
}

// bridgeMeta is what a session says about the copy it sends.
type bridgeMeta struct {
	Link    string   `json:"link"`
	Name    string   `json:"name"`
	Session string   `json:"session"`
	Base    string   `json:"base"`
	Dir     string   `json:"dir"`
	Paths   []string `json:"paths"`
	Missing []string `json:"missing"`
	Replace bool     `json:"replace"`
}

var (
	// envName is the name of a file of environment variables: all that is
	// ever told about one.
	envName = regexp.MustCompile(`^\.env[A-Za-z0-9._-]{0,60}$`)
	spaces  = regexp.MustCompile(`\s+`)
)

func oneLine(s string, max int) string {
	s = strings.TrimSpace(spaces.ReplaceAllString(strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) || r == 0x2028 || r == 0x2029 || (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069) {
			return ' '
		}
		return r
	}, s), " "))
	if r := []rune(s); len(r) > max {
		s = string(r[:max-1]) + "…"
	}
	return s
}

// clean checks what came and puts it in order. What it keeps is shown to
// a person or used as a path, so nothing passes as it came.
func (m *bridgeMeta) clean() error {
	if m.Link == "" || len(m.Link) > 300 || oneLine(m.Link, 300) != m.Link {
		return errors.New("link: Brine's id for the session and the app is missing or not plain text")
	}
	if !gitx.IsCommit(m.Base) {
		return errors.New("base: not a commit id")
	}
	m.Session = oneLine(m.Session, 80)
	m.Dir = strings.Trim(m.Dir, "/")
	if m.Dir == "." {
		m.Dir = ""
	}
	if m.Dir != "" {
		if len(m.Dir) > 300 || path.Clean(m.Dir) != m.Dir || strings.ContainsAny(m.Dir, "\\\x00") {
			return errors.New("dir: the app's folder must be a plain path inside the repository")
		}
		for _, part := range strings.Split(m.Dir, "/") {
			if part == ".." || part == "." || strings.EqualFold(part, ".git") || part == "node_modules" || oneLine(part, 300) != part {
				return errors.New("dir: the app's folder must be a plain path inside the repository")
			}
		}
	}
	m.Name = oneLine(m.Name, 80)
	if m.Name == "" {
		m.Name = oneLine(path.Base(m.Dir), 80)
	}
	if m.Name == "" || m.Name == "." {
		m.Name = m.Session
	}
	if m.Name == "" {
		m.Name = "App"
	}
	if len(m.Paths) > 24 {
		return errors.New("paths: at most 24 screens at once")
	}
	seen := map[string]bool{}
	var paths []string
	for _, p := range m.Paths {
		f := project.Frame{ID: "x", Name: "x", Path: p, Width: 1440, Height: 900}
		if project.ValidateFrame(f) != nil {
			return errors.New("paths: a screen's path must start with one / and be a path of the app")
		}
		if !seen[p] {
			seen[p] = true
			paths = append(paths, p)
		}
	}
	if len(paths) == 0 {
		paths = []string{"/"}
	}
	m.Paths = paths
	var missing []string
	for _, n := range m.Missing {
		if envName.MatchString(n) && len(missing) < 20 {
			missing = append(missing, n)
		}
	}
	m.Missing = missing
	return nil
}

// sent is what a session sent, in files of Vicent's own. The caller
// removes them.
type sent struct {
	meta   bridgeMeta
	bundle string
	stills string
}

func (x sent) remove() {
	for _, f := range []string{x.bundle, x.stills} {
		if f != "" {
			os.Remove(f)
		}
	}
}

// readBridge reads the parts of what a session sends: "meta" first, then
// "bundle" and, when the session has pictures of its screens, "stills" (a
// zip), in either order.
func (s *Server) readBridge(w http.ResponseWriter, r *http.Request) (sent, error) {
	var x sent
	mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mt != "multipart/form-data" {
		return x, errors.New("send the parts meta (JSON), then bundle")
	}
	r.Body = http.MaxBytesReader(w, r.Body, MaxBundle+MaxStills+maxMeta+(2<<20))
	mr, err := r.MultipartReader()
	if err != nil {
		return x, err
	}
	part, err := mr.NextPart()
	if err != nil || part.FormName() != "meta" {
		return x, errors.New("the first part must be meta")
	}
	b, err := io.ReadAll(io.LimitReader(part, maxMeta+1))
	if err != nil || len(b) > maxMeta {
		return x, errors.New("meta is too large")
	}
	if err := json.Unmarshal(b, &x.meta); err != nil {
		return x, errors.New("meta is not JSON: " + err.Error())
	}
	if err := x.meta.clean(); err != nil {
		return x, err
	}
	tmp := filepath.Join(filepath.Dir(s.Home), "incoming")
	if err := os.MkdirAll(tmp, 0o700); err != nil {
		return x, err
	}
	save := func(part io.Reader, pattern string, max int64) (string, error) {
		f, err := os.CreateTemp(tmp, pattern)
		if err != nil {
			return "", err
		}
		n, err := io.Copy(f, io.LimitReader(part, max+1))
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		var tooBig *http.MaxBytesError
		if n > max || errors.As(err, &tooBig) {
			os.Remove(f.Name())
			return "", errTooBig
		}
		if err != nil {
			os.Remove(f.Name())
			return "", err
		}
		return f.Name(), nil
	}
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return x, err
		}
		switch name := part.FormName(); {
		case name == "bundle" && x.bundle == "":
			if x.bundle, err = save(part, "bundle-*", MaxBundle); err != nil {
				return x, err
			}
		case name == "stills" && x.stills == "":
			// Pictures that are too large are left out; the copy still opens.
			if x.stills, err = save(part, "stills-*", MaxStills+(1<<20)); err != nil && !errors.Is(err, errTooBig) {
				return x, err
			}
		}
	}
	if x.bundle == "" {
		return x, errors.New("the part bundle is missing")
	}
	return x, nil
}

var errTooBig = errors.New("this project is too large for Vicent to open")

func sizeWords(n int64) string {
	if n >= 1<<30 {
		return strconv.FormatInt(n>>30, 10) + " GB"
	}
	return strconv.FormatInt(n>>20, 10) + " MB"
}

// bridgeOpen takes the copy of a session's app: a new project, or the one
// this session and app already have, brought to the session's code. A
// project with changes not yet sent is left as it is (409) unless the
// person agreed to replace them.
func (s *Server) bridgeOpen(w http.ResponseWriter, r *http.Request) {
	x, err := s.readBridge(w, r)
	defer x.remove()
	m, bundle := x.meta, x.bundle
	switch {
	case errors.Is(err, errTooBig):
		coded(w, http.StatusRequestEntityTooLarge, "too-large", "This project is too large for Vicent to open: its history and files are more than "+sizeWords(MaxBundle)+".")
		return
	case err != nil:
		coded(w, http.StatusBadRequest, "bad-request", err.Error())
		return
	}
	unlock := lockProject("link\x00" + m.Link)
	defer unlock()
	ctx := r.Context()
	if p, ok := s.Store.ByLink(m.Link); ok {
		if s.bridgeUpdate(ctx, w, p, m, bundle) {
			s.takeStills(p, x)
			s.finishUpdate(w, p)
		}
		return
	}
	root := freeDir(s.Home, m.Name)
	p, err := s.bridgeNew(ctx, root, m, bundle)
	if err != nil {
		_ = os.RemoveAll(root)
		bridgeFail(w, err)
		return
	}
	s.takeStills(p, x)
	s.Hub.Publish(events.Event{Type: "projects"})
	s.warm(p)
	writeJSON(w, http.StatusCreated, map[string]string{"id": p.ID, "path": "/p/" + p.ID})
}

func bridgeFail(w http.ResponseWriter, err error) {
	var bad gitx.ErrBundle
	switch {
	case errors.As(err, &bad):
		coded(w, http.StatusUnprocessableEntity, "refused", upper(err.Error())+".")
	case errors.Is(err, webapp.ErrNoApp):
		coded(w, http.StatusUnprocessableEntity, "no-app", "Vicent found no page to open in this session. It opens a site that has an index.html, or a web app that has a package.json (Vite, Next.js, Astro…). Ask the session's agent to add one, then open it in Vicent again.")
	case errors.Is(err, errBusy):
		coded(w, http.StatusConflict, "busy", "The agent is working on this project in Vicent. Wait for it to finish, or stop it there.")
	default:
		coded(w, http.StatusInternalServerError, "failed", "Vicent could not open the session's code: "+err.Error())
	}
}

func upper(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// take reads the bundle into root's repository and checks base's tree.
func take(ctx context.Context, root, bundle, base string) error {
	if err := gitx.Fetch(ctx, root, bundle, base); err != nil {
		return err
	}
	return gitx.CheckTree(ctx, root, base)
}

// appDir is the app's folder in root, when the commit has an app there: a
// package.json, or the index.html of a static site.
func appDir(ctx context.Context, root string, m bridgeMeta) (string, error) {
	dir := filepath.Join(root, filepath.FromSlash(m.Dir))
	if gitx.Has(ctx, root, m.Base, path.Join(m.Dir, "package.json")) {
		return dir, nil
	}
	for _, d := range webapp.StaticDirs {
		if gitx.Has(ctx, root, m.Base, path.Join(m.Dir, d, "index.html")) {
			return dir, nil
		}
	}
	return "", webapp.ErrNoApp
}

// caches are what dev servers and builds write in an app: never part of
// what goes back. Folders of builds are left alone when the session keeps
// them in git.
var (
	caches = []string{"node_modules/.vite/", "node_modules/.cache/", ".vite/", ".next/", ".nuxt/", ".astro/", ".svelte-kit/", ".turbo/", ".parcel-cache/", ".angular/", ".output/"}
	builds = []string{"dist", "build", "out"}
)

// ownFiles are what Vicent writes in a session's app for itself: never
// part of what goes back. The packages it installs are among them, when
// the app does not keep its own out of git already.
func ownFiles(ctx context.Context, root string, m bridgeMeta, hadConfig bool) []string {
	own := []string{"node_modules/.vicent/", "node_modules/.vicent-install", "*.vicent-tmp", project.File + ".tmp"}
	if !hadConfig {
		own = append(own, "/"+path.Join(m.Dir, project.File))
	}
	if !gitx.Has(ctx, root, m.Base, "node_modules") && !gitx.Has(ctx, root, m.Base, path.Join(m.Dir, "node_modules")) {
		own = append(own, "node_modules/")
	}
	own = append(own, caches...)
	for _, b := range builds {
		if !gitx.Has(ctx, root, m.Base, path.Join(m.Dir, b)) {
			own = append(own, "/"+path.Join(m.Dir, b)+"/")
		}
	}
	return own
}

func (s *Server) bridgeNew(ctx context.Context, root string, m bridgeMeta, bundle string) (state.Project, error) {
	var none state.Project
	if err := os.MkdirAll(root, 0o755); err != nil {
		return none, err
	}
	if err := gitx.InitEmpty(ctx, root); err != nil {
		return none, err
	}
	if err := take(ctx, root, bundle, m.Base); err != nil {
		return none, err
	}
	dir, err := appDir(ctx, root, m)
	if err != nil {
		return none, err
	}
	hadConfig := gitx.Has(ctx, root, m.Base, path.Join(m.Dir, project.File))
	if err := gitx.Exclude(root, ownFiles(ctx, root, m, hadConfig)...); err != nil {
		return none, err
	}
	if err := gitx.Checkout(ctx, root, m.Base); err != nil {
		return none, err
	}
	if err := gitx.CheckLinks(root); err != nil {
		return none, err
	}
	if !hadConfig {
		cfg := &project.Config{Version: 1, Name: m.Name, Dev: project.Dev{Command: []string{"npm", "run", "dev"}}, Frames: []project.Frame{}}
		if app, err := webapp.Detect(root, dir); err == nil {
			cfg.Dev.Command = app.Dev
		}
		for _, p := range m.Paths {
			addScreen(cfg, "", p)
		}
		if err := project.Save(dir, cfg); err != nil {
			return none, err
		}
	}
	p, err := s.Store.AddLinked(m.Name, dir, root, state.Brine{Link: m.Link, Session: m.Session, Base: m.Base, App: m.Dir, Missing: m.Missing})
	if err != nil {
		return none, err
	}
	if g, err := gitx.Snapshot(root); err == nil {
		_ = s.Store.SetGuard(p.ID, string(g))
	}
	return p, nil
}

// takeStills keeps the pictures of the screens that came with a copy. The
// pictures of screens that stay are kept until new ones come; those of
// screens the project no longer has go.
func (s *Server) takeStills(p state.Project, x sent) {
	if x.stills != "" {
		if _, err := s.keepStills(p.ID, x.stills, x.meta.Paths); err != nil && s.Log != nil {
			s.Log.Info("the pictures of the screens were not kept", "project", p.ID, "reason", err.Error())
		}
	}
	routes := append([]string{}, x.meta.Paths...)
	if cfg, err := project.Load(p.Dir); err == nil {
		for _, f := range cfg.Frames {
			routes = append(routes, f.Path)
		}
	}
	s.pruneStills(p.ID, routes)
}

// bridgeUpdate brings the project a session already has to the session's
// code as it is now. It reports whether it did; when not, it has answered.
func (s *Server) bridgeUpdate(ctx context.Context, w http.ResponseWriter, p state.Project, m bridgeMeta, bundle string) bool {
	if s.running(p.ID) {
		bridgeFail(w, errBusy)
		return false
	}
	if err := gitOK(p); err != nil {
		s.fail(w, err)
		return false
	}
	unlock := lockProject(p.ID)
	defer unlock()
	root := p.Repo()
	un, err := gitx.Since(ctx, root, p.Brine.Base)
	if err != nil {
		bridgeFail(w, err)
		return false
	}
	if un.Files > 0 && !m.Replace {
		coded(w, http.StatusConflict, "unsent", "This app is open in Vicent with changes that were not sent to the session yet.",
			map[string]any{"id": p.ID, "path": "/p/" + p.ID, "files": un.Files, "names": un.Names})
		return false
	}
	if err := take(ctx, root, bundle, m.Base); err != nil {
		bridgeFail(w, err)
		return false
	}
	if _, err := appDir(ctx, root, m); err != nil {
		bridgeFail(w, err)
		return false
	}
	// What is dropped is not lost: it is committed and kept under a name
	// of Vicent's own, where a person who knows git can find it.
	if _, err := gitx.Commit(ctx, root, "Changes made outside Vicent", ""); err != nil {
		bridgeFail(w, err)
		return false
	}
	old, err := gitx.Head(ctx, root)
	if err != nil {
		bridgeFail(w, err)
		return false
	}
	if un.Files > 0 {
		_ = gitx.Keep(ctx, root, old)
	}
	l := s.liveOf(p.ID)
	if l != nil {
		l.dev.Stop()
	}
	hadConfig := gitx.Has(ctx, root, m.Base, path.Join(m.Dir, project.File))
	err = gitx.Exclude(root, ownFiles(ctx, root, m, hadConfig)...)
	if err == nil {
		err = gitx.Checkout(ctx, root, m.Base)
	}
	if err == nil {
		if err = gitx.CheckLinks(root); err != nil {
			// Back to what was there, which was checked when it came.
			_ = gitx.Checkout(ctx, root, old)
			_ = gitx.SetBase(ctx, root, p.Brine.Base)
		}
	}
	if err != nil {
		if l != nil {
			l.dev.Start()
		}
		bridgeFail(w, err)
		return false
	}
	if !hadConfig {
		if cfg, err := project.Load(p.Dir); err == nil {
			changed := false
			for _, path := range m.Paths {
				changed = addScreen(cfg, "", path) || changed
			}
			if changed {
				_ = project.Save(p.Dir, cfg)
			}
		}
	}
	_ = s.Store.SetBrine(p.ID, func(b *state.Brine) {
		b.Base, b.Missing = m.Base, m.Missing
		b.Accepted = nil // the copy is the session's code again
		if m.Session != "" {
			b.Session = m.Session
		}
	})
	if g, err := gitx.Snapshot(root); err == nil {
		_ = s.Store.SetGuard(p.ID, string(g))
	}
	if l != nil {
		l.dev.Start()
	}
	return true
}

// finishUpdate tells the page and Brine that a project has the session's
// code now.
func (s *Server) finishUpdate(w http.ResponseWriter, p state.Project) {
	s.Hub.Publish(events.Event{Type: "projects"})
	s.Hub.Publish(events.Event{Type: "history", Project: p.ID})
	s.Hub.Publish(events.Event{Type: "brine", Project: p.ID})
	s.publishFrames(p.ID, p.Dir)
	if cur, err := s.Store.Project(p.ID); err == nil {
		s.warm(cur)
	}
	writeJSON(w, http.StatusOK, map[string]string{"id": p.ID, "path": "/p/" + p.ID})
}

// warm starts installing and running the app right away, so that the
// person finds it further along when the page opens. It gives way when
// another project is in the middle of a request.
func (s *Server) warm(p state.Project) {
	if _, err := s.open(p); err != nil && s.Log != nil {
		s.Log.Info("the session's app waits for the frames' port", "project", p.ID, "reason", err.Error())
	}
}

// screenName is what a route is called on the canvas: "/" is Home,
// "/settings/profile" is "Settings profile".
func screenName(route string) string {
	p, _, _ := strings.Cut(route, "?")
	p, _, _ = strings.Cut(p, "#")
	words := strings.FieldsFunc(p, func(r rune) bool { return r == '/' || r == '-' || r == '_' || r == '.' })
	if len(words) == 0 {
		return "Home"
	}
	name := strings.Join(words, " ")
	return oneLine(strings.ToUpper(name[:1])+name[1:], 80)
}

// addScreen puts a route on the canvas, unless a frame shows it already.
// It reports whether it added one.
func addScreen(cfg *project.Config, name, route string) bool {
	for _, f := range cfg.Frames {
		if f.Path == route {
			return false
		}
	}
	if name = oneLine(name, 80); name == "" {
		name = screenName(route)
	}
	f := project.Frame{ID: freeID(cfg, name), Name: name, Path: route, Width: 1440, Height: 900}
	if len(cfg.Frames) > 0 {
		f.X, f.Y = cfg.NextSpot()
	}
	if project.ValidateFrame(f) != nil || len(cfg.Frames) >= 200 {
		return false
	}
	cfg.Frames = append(cfg.Frames, f)
	return true
}

// bridgeView is what Brine's server reads about a project.
type bridgeView struct {
	ID      string      `json:"id"`
	Link    string      `json:"link"`
	Session string      `json:"session"`
	Base    string      `json:"base"`
	Head    string      `json:"head"`
	Busy    bool        `json:"busy"`
	Dev     bridgeDev   `json:"dev"`
	Unsent  gitx.Unsent `json:"unsent"`
	Frames  []screen    `json:"frames"`
	Run     *lastRun    `json:"run"`
	// Open: the project has the frames' port now (one project at a time).
	Open bool `json:"open"`
	// Tunnel is the way to the session's own ports.
	Tunnel tunnelView `json:"tunnel"`
	// Settings is how many of the app's settings Vicent holds now (never
	// which, never their values).
	Settings int `json:"settings"`
}

type bridgeDev struct {
	State   string `json:"state"`
	Message string `json:"message"`
}

type screenView struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Path string `json:"path"`
}

// devWords says a dev server's state in a sentence.
func devWords(st devserver.Status) string {
	switch st.State {
	case devserver.StateInstalling:
		return "Installing the app's packages."
	case devserver.StateStarting:
		return "Starting the app."
	case devserver.StateRunning:
		return "The app is running."
	case devserver.StateFailed:
		return "The app did not start: " + st.Error
	}
	return "The app is not open in Vicent now."
}

func (s *Server) bridgeStatus(w http.ResponseWriter, r *http.Request) {
	p, ok := s.linked(w, r)
	if !ok {
		return
	}
	v := bridgeView{ID: p.ID, Link: p.Brine.Link, Session: p.Brine.Session, Base: p.Brine.Base, Frames: s.screensOf(p),
		Dev: bridgeDev{State: devserver.StateStopped}, Unsent: gitx.Unsent{Names: []string{}}}
	if gitOK(p) == nil {
		v.Head, _ = gitx.Head(r.Context(), p.Repo())
		if un, err := gitx.Since(r.Context(), p.Repo(), p.Brine.Base); err == nil {
			v.Unsent = un
		}
	}
	v.Tunnel = tunnelOf(s.liveOf(p.ID))
	v.Settings = len(s.settingsOf(p.ID))
	if l := s.liveOf(p.ID); l != nil {
		v.Open = true
		st := l.dev.Status()
		v.Dev.State = st.State
		l.mu.Lock()
		v.Busy = l.run != nil
		if l.last != nil {
			last := *l.last
			v.Run = &last
		}
		l.mu.Unlock()
		v.Dev.Message = devWords(st)
	} else {
		v.Dev.Message = devWords(devserver.Status{})
	}
	writeJSON(w, http.StatusOK, v)
}

// bridgeBundle answers the commits made in Vicent since the base, as a
// git bundle. Changes not yet in a commit become one first.
func (s *Server) bridgeBundle(w http.ResponseWriter, r *http.Request) {
	p, ok := s.linked(w, r)
	if !ok {
		return
	}
	if s.running(p.ID) {
		bridgeFail(w, errBusy)
		return
	}
	if err := gitOK(p); err != nil {
		s.fail(w, err)
		return
	}
	// What Vicent's own install is writing is not the app's change.
	if l := s.liveOf(p.ID); l != nil {
		waitInstalled(r.Context(), l)
	}
	unlock := lockProject(p.ID)
	defer unlock()
	root := p.Repo()
	if c, err := gitx.Commit(r.Context(), root, "Changes made outside Vicent", ""); err != nil {
		bridgeFail(w, err)
		return
	} else if c != "" {
		s.Hub.Publish(events.Event{Type: "history", Project: p.ID})
	}
	head, err := gitx.Head(r.Context(), root)
	if err != nil {
		bridgeFail(w, err)
		return
	}
	w.Header().Set("X-Vicent-Head", head)
	w.Header().Set("X-Vicent-Base", p.Brine.Base)
	if head == p.Brine.Base {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	tmp := filepath.Join(filepath.Dir(s.Home), "incoming")
	if err := os.MkdirAll(tmp, 0o700); err != nil {
		bridgeFail(w, err)
		return
	}
	out := filepath.Join(tmp, "out-"+p.ID+"-"+strconv.FormatInt(time.Now().UnixNano(), 36)+".bundle")
	defer os.Remove(out)
	if err := gitx.Bundle(r.Context(), root, p.Brine.Base, out); err != nil {
		bridgeFail(w, err)
		return
	}
	f, err := os.Open(out)
	if err != nil {
		bridgeFail(w, err)
		return
	}
	defer f.Close()
	if st, err := f.Stat(); err == nil {
		w.Header().Set("Content-Length", strconv.FormatInt(st.Size(), 10))
	}
	w.Header().Set("Content-Type", "application/x-git-bundle")
	_, _ = io.Copy(w, f)
}

// bridgeReturned records that the person accepted Vicent's changes in the
// session, up to a commit: from there on, that is what both sides have.
func (s *Server) bridgeReturned(w http.ResponseWriter, r *http.Request) {
	p, ok := s.linked(w, r)
	if !ok {
		return
	}
	var in struct {
		Head string `json:"head"`
	}
	if err := readJSON(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	if err := gitOK(p); err != nil {
		s.fail(w, err)
		return
	}
	unlock := lockProject(p.ID)
	defer unlock()
	root := p.Repo()
	head, err := gitx.Head(r.Context(), root)
	if err != nil {
		bridgeFail(w, err)
		return
	}
	if !gitx.Between(r.Context(), root, p.Brine.Base, in.Head, head) {
		coded(w, http.StatusConflict, "not-sent", "head is not a commit Vicent sent for this project since its base.")
		return
	}
	if err := gitx.SetBase(r.Context(), root, in.Head); err != nil {
		bridgeFail(w, err)
		return
	}
	if err := s.Store.SetBrine(p.ID, func(b *state.Brine) {
		if b.Base != in.Head {
			b.Accepted = append(b.Accepted, state.Accepted{Head: in.Head, Before: b.Base})
			if len(b.Accepted) > maxAccepted {
				b.Accepted = b.Accepted[len(b.Accepted)-maxAccepted:]
			}
		}
		b.Base, b.Returned = in.Head, time.Now().UTC()
	}); err != nil {
		s.fail(w, err)
		return
	}
	s.Hub.Publish(events.Event{Type: "brine", Project: p.ID, Data: "returned"})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "base": in.Head})
}

// maxAccepted is how many acceptances back one can still be undone.
const maxAccepted = 32

// bridgeUndone is told that the person undid, in the session, an
// acceptance of Vicent's changes: the base goes back to what it was before
// it, so those changes (and any accepted after them) count as not sent, and
// can be sent again.
func (s *Server) bridgeUndone(w http.ResponseWriter, r *http.Request) {
	p, ok := s.linked(w, r)
	if !ok {
		return
	}
	var in struct {
		Head string `json:"head"`
	}
	if err := readJSON(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	if err := gitOK(p); err != nil {
		s.fail(w, err)
		return
	}
	unlock := lockProject(p.ID)
	defer unlock()
	at := -1
	for i, a := range p.Brine.Accepted {
		if a.Head == in.Head {
			at = i
		}
	}
	if at < 0 || !gitx.IsCommit(in.Head) {
		coded(w, http.StatusConflict, "not-returned", "head is not an acceptance Vicent knows of for this project since the copy last came.")
		return
	}
	before := p.Brine.Accepted[at].Before
	if err := gitx.SetBase(r.Context(), p.Repo(), before); err != nil {
		bridgeFail(w, err)
		return
	}
	if err := s.Store.SetBrine(p.ID, func(b *state.Brine) {
		b.Base = before
		b.Accepted = b.Accepted[:min(at, len(b.Accepted))]
		if len(b.Accepted) == 0 {
			b.Returned = time.Time{}
		}
	}); err != nil {
		s.fail(w, err)
		return
	}
	s.Hub.Publish(events.Event{Type: "brine", Project: p.ID, Data: "undone"})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "base": before})
}

// bridgeFrame finds the frame that shows a screen of the app, or adds it.
func (s *Server) bridgeFrame(w http.ResponseWriter, r *http.Request) {
	p, ok := s.linked(w, r)
	if !ok {
		return
	}
	var in struct {
		Name string `json:"name"`
		Path string `json:"path"`
	}
	if err := readJSON(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	if project.ValidateFrame(project.Frame{ID: "x", Name: "x", Path: in.Path, Width: 1440, Height: 900}) != nil {
		coded(w, http.StatusBadRequest, "bad-request", "path: a screen's path must start with one / and be a path of the app")
		return
	}
	unlock := lockProject(p.ID)
	defer unlock()
	cfg, err := project.Load(p.Dir)
	if err != nil {
		s.fail(w, err)
		return
	}
	status := http.StatusOK
	if addScreen(cfg, in.Name, in.Path) {
		if err := project.Save(p.Dir, cfg); err != nil {
			s.fail(w, err)
			return
		}
		status = http.StatusCreated
		s.publishFrames(p.ID, p.Dir)
	}
	for _, f := range cfg.Frames {
		if f.Path == in.Path {
			writeJSON(w, status, screenView{ID: f.ID, Name: f.Name, Path: f.Path})
			return
		}
	}
	coded(w, http.StatusConflict, "full", "The canvas has as many frames as it can hold.")
}

// bridgeAsk gives the agent a request that came through Brine's own agent,
// on the person's behalf.
func (s *Server) bridgeAsk(w http.ResponseWriter, r *http.Request) {
	p, ok := s.linked(w, r)
	if !ok {
		return
	}
	var in struct {
		Text  string `json:"text"`
		Frame string `json:"frame"`
	}
	if err := readJSON(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	text := strings.TrimSpace(in.Text)
	if text == "" || len(text) > 8000 {
		coded(w, http.StatusBadRequest, "bad-request", "text: say what to change (at most 8000 characters)")
		return
	}
	prompt := text
	if in.Frame != "" {
		cfg, err := project.Load(p.Dir)
		if err != nil {
			s.fail(w, err)
			return
		}
		i := cfg.Find(in.Frame)
		if i < 0 {
			s.fail(w, project.ErrNoFrame)
			return
		}
		f := cfg.Frames[i]
		prompt = "About the frame " + strconv.Quote(f.Name) + " (" + f.ID + ", page " + f.Path + "):\n\n" + text
	}
	prompt = s.inLanguage(p, prompt, text, r)
	rn, err := s.begin(p, prompt, text, text, false)
	switch {
	case errors.Is(err, errBusy), errors.As(err, new(ErrOtherBusy)):
		coded(w, http.StatusConflict, "busy", upper(err.Error()))
		return
	case err != nil:
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"run": lastRun{ID: rn.id, State: "running"}})
}

// bridgeShot is a picture of a frame as it is now.
func (s *Server) bridgeShot(w http.ResponseWriter, r *http.Request) {
	p, ok := s.linked(w, r)
	if !ok {
		return
	}
	if s.Shooter == nil {
		coded(w, http.StatusNotImplemented, "no-browser", "There is no browser where Vicent runs, so it cannot take a picture of a frame.")
		return
	}
	cfg, err := project.Load(p.Dir)
	if err != nil {
		s.fail(w, err)
		return
	}
	i := cfg.Find(r.PathValue("fid"))
	if i < 0 {
		s.fail(w, project.ErrNoFrame)
		return
	}
	f := cfg.Frames[i]
	l, err := s.open(p)
	if err != nil {
		if errors.As(err, new(ErrOtherBusy)) {
			coded(w, http.StatusConflict, "busy", upper(err.Error()))
			return
		}
		s.fail(w, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Minute)
	defer cancel()
	if err := waitRunning(ctx, l.dev); err != nil {
		coded(w, http.StatusConflict, "not-running", upper(err.Error()))
		return
	}
	got, err := s.Shooter.Shoot(ctx, l.preview.Origin(), []shot.Frame{{ID: f.ID, Path: f.Path, Width: f.Width, Height: f.Height}})
	if err != nil || len(got) != 1 {
		if errors.Is(err, shot.ErrNoBrowser) {
			coded(w, http.StatusNotImplemented, "no-browser", "There is no browser where Vicent runs, so it cannot take a picture of a frame.")
			return
		}
		coded(w, http.StatusInternalServerError, "failed", "Vicent could not take the picture.")
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Content-Length", strconv.Itoa(len(got[0].PNG)))
	_, _ = w.Write(got[0].PNG)
}

// tunnelView is the tunnel to a session's ports, as it is now.
type tunnelView struct {
	Connected bool          `json:"connected"`
	Ports     []tunnel.Port `json:"ports"`
}

func tunnelOf(l *live) tunnelView {
	v := tunnelView{Ports: []tunnel.Port{}}
	if l == nil {
		return v
	}
	l.mu.Lock()
	t := l.tunnel
	l.mu.Unlock()
	if t != nil {
		v.Connected = true
		v.Ports = t.Ports()
	}
	return v
}

// closeTunnel ends the project's tunnel, if it has one.
func (l *live) closeTunnel() {
	l.mu.Lock()
	t := l.tunnel
	l.tunnel = nil
	l.mu.Unlock()
	if t != nil {
		t.Close()
	}
}

// bridgeTunnel is Vicent's end of the tunnel to the session's own ports
// (internal/tunnel). Brine opens it, for a project that is open here, and
// it lasts while the project is: one project at a time has the frames, so
// one session at a time has its ports here.
func (s *Server) bridgeTunnel(w http.ResponseWriter, r *http.Request) {
	p, ok := s.linked(w, r)
	if !ok {
		return
	}
	l := s.liveOf(p.ID)
	if l == nil {
		coded(w, http.StatusConflict, "not-open", "This project is not open in Vicent now, so its session's ports are not listened on.")
		return
	}
	conn, err := ws.Upgrade(w, r)
	if err != nil {
		return
	}
	t := tunnel.New(conn)
	own := map[int]string{s.Port: "Vicent's own port"}
	if s.Shared != nil {
		own[s.Shared.Port] = "Vicent's own port"
	}
	t.Skip = func(port int) string {
		if why := own[port]; why != "" {
			return why
		}
		if st := l.dev.Status(); st.Port == port && st.State != devserver.StateStopped {
			return "the copy of the app runs on this port in Vicent"
		}
		// The session's own service takes the place of a sample of it.
		l.services.Stop(port)
		return ""
	}
	t.OnPorts = func([]tunnel.Port) {
		s.Hub.Publish(events.Event{Type: "brine", Project: p.ID, Data: "tunnel"})
		// What failed before the session's server was reachable may work now.
		go s.recheck(p, l)
		go func() { // a sample service comes back where the session's port went
			if s.liveOf(p.ID) == l {
				s.applyLayer(l)
			}
		}()
	}
	l.mu.Lock()
	old := l.tunnel
	l.tunnel = t
	l.mu.Unlock()
	if old != nil {
		old.Close()
	}
	// The project may have closed between the look and now.
	if s.liveOf(p.ID) != l {
		l.closeTunnel()
		return
	}
	_ = t.Serve()
	l.mu.Lock()
	if l.tunnel == t {
		l.tunnel = nil
	}
	l.mu.Unlock()
	s.Hub.Publish(events.Event{Type: "brine", Project: p.ID, Data: "tunnel"})
}

// The app's settings (docs/brine-embed.md, "The app's settings"): the
// variables of its .env files, read in the session's container when the
// person agreed, lent to the copy's dev server. They are held in memory
// only: never written to a file, to git, to a log, to an event or to the
// chat, and never given to the agent's process.

var settingName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,127}$`)

// notSettings are variables that say how a program runs, not what an app
// is set to: they are left out, whoever sends them.
var notSettings = map[string]bool{"PATH": true, "HOME": true, "USER": true, "SHELL": true, "PWD": true, "NODE_OPTIONS": true,
	"LD_PRELOAD": true, "LD_LIBRARY_PATH": true, "LD_AUDIT": true, "DYLD_INSERT_LIBRARIES": true, "BASH_ENV": true, "ENV": true,
	"NODE_PATH": true, "NPM_CONFIG_USERCONFIG": true, "GIT_DIR": true}

const (
	maxSettings     = 300
	maxSettingValue = 32 << 10
)

func (s *Server) settingsOf(id string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.settings[id]
}

// bridgeEnv takes the app's settings (POST), or gives them up (DELETE, or
// an empty POST), and starts the app again with what it has now.
func (s *Server) bridgeEnv(w http.ResponseWriter, r *http.Request) {
	p, ok := s.linked(w, r)
	if !ok {
		return
	}
	var in struct {
		Vars map[string]string `json:"vars"`
	}
	if r.Method == http.MethodPost {
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20))
		if err := dec.Decode(&in); err != nil {
			// Not the decoder's own words: they may quote what was sent.
			coded(w, http.StatusBadRequest, "bad-request", "vars: send {\"vars\": {\"NAME\": \"value\"}}")
			return
		}
	}
	var env, skipped []string
	for name, value := range in.Vars {
		if !settingName.MatchString(name) || notSettings[strings.ToUpper(name)] || strings.HasPrefix(strings.ToUpper(name), "VICENT_") ||
			len(value) > maxSettingValue || strings.ContainsRune(value, 0) || len(env) >= maxSettings {
			if settingName.MatchString(name) {
				skipped = append(skipped, name)
			}
			continue
		}
		env = append(env, name+"="+value)
	}
	sort.Strings(env)
	sort.Strings(skipped)
	s.mu.Lock()
	if s.settings == nil {
		s.settings = map[string][]string{}
	}
	had := len(s.settings[p.ID])
	if len(env) == 0 {
		delete(s.settings, p.ID)
	} else {
		s.settings[p.ID] = env
	}
	l := s.live[p.ID]
	s.mu.Unlock()
	if l != nil && (had > 0 || len(env) > 0) {
		l.dev.SetSecret(env)
		go l.dev.Restart()
	}
	s.Hub.Publish(events.Event{Type: "brine", Project: p.ID, Data: "settings"})
	if skipped == nil {
		skipped = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "settings": len(env), "skipped": skipped})
}

// guestOf is what the agent is told about a project that came from a
// session.
func guestOf(p state.Project) *agent.Guest {
	if p.Brine == nil {
		return nil
	}
	g := &agent.Guest{Session: p.Brine.Session, App: p.Brine.App}
	if app, err := webapp.Detect(p.Repo(), p.Dir); err == nil {
		g.Kind, g.Static = app.Label, app.Kind == webapp.Static
	}
	return g
}

package api

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/saltbe-dev/vicent/internal/agent"
	"github.com/saltbe-dev/vicent/internal/devserver"
	"github.com/saltbe-dev/vicent/internal/events"
	"github.com/saltbe-dev/vicent/internal/folders"
	"github.com/saltbe-dev/vicent/internal/gitx"
	"github.com/saltbe-dev/vicent/internal/preview"
	"github.com/saltbe-dev/vicent/internal/project"
	"github.com/saltbe-dev/vicent/internal/sample"
	"github.com/saltbe-dev/vicent/internal/state"
	"github.com/saltbe-dev/vicent/internal/tokens"
	"github.com/saltbe-dev/vicent/internal/tunnel"
	"github.com/saltbe-dev/vicent/internal/webapp"
)

// live is an open project: its dev server, its preview, its agent run and
// conversation.
type live struct {
	id      string
	dir     string
	dev     *devserver.Server
	preview *preview.Preview

	mu   sync.Mutex
	run  *run
	last *lastRun
	// tunnel is the way to the session's own ports, while Brine keeps it.
	tunnel *tunnel.Tunnel
	// opened is when the project opened here (the tunnel comes after).
	opened time.Time
	// health is what is known about each frame's page (screens.go).
	health map[string]health
	// layer is what stands in, in the preview only, for what the app could
	// not get here (repair.go); services are its services while they run,
	// repair the repair on its way, note what the last one said.
	layer    *sample.Layer
	services sample.Services
	repair   *repairRun
	note     string
	// needed is, per frame, the trouble it had before samples stood in.
	needed map[string]string
	chat   []agent.Message
	// limited is the request a plan's limit stopped (models.go).
	limited *limited
	cfgMod  time.Time
	tokMod  time.Time
}

const maxChat = 300

func (l *live) addMessage(m agent.Message) {
	l.mu.Lock()
	l.chat = append(l.chat, m)
	if len(l.chat) > maxChat {
		l.chat = l.chat[len(l.chat)-maxChat:]
	}
	l.mu.Unlock()
}

// project returns a project whose folder is still allowed.
func (s *Server) project(id string) (state.Project, error) {
	p, err := s.Store.Project(id)
	if err != nil {
		return p, err
	}
	if _, err := folders.Check(s.Store.Folders(), p.Dir); err != nil {
		return p, err
	}
	return p, nil
}

func (s *Server) fail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, state.ErrNoProject), errors.Is(err, project.ErrNoFrame), errors.Is(err, os.ErrNotExist):
		writeErr(w, http.StatusNotFound, err)
	case errors.Is(err, folders.ErrNotAllowed):
		writeErr(w, http.StatusForbidden, err)
	case errors.As(err, new(ErrOtherBusy)):
		writeErr(w, http.StatusConflict, err)
	case errors.Is(err, errBusy), errors.Is(err, project.ErrExists), errors.Is(err, project.ErrNotEmpty), errors.Is(err, gitx.ErrConflict):
		writeErr(w, http.StatusConflict, err)
	case errors.Is(err, gitx.ErrTampered):
		writeErr(w, http.StatusLocked, err)
	default:
		writeErr(w, http.StatusBadRequest, err)
	}
}

func (s *Server) getFolders(w http.ResponseWriter, r *http.Request) {
	s.writeFolders(w)
}

func (s *Server) writeFolders(w http.ResponseWriter) {
	allowed := nonNil(s.Store.Folders())
	writeJSON(w, http.StatusOK, map[string]any{"folders": allowed, "suggested": SuggestFolders(allowed)})
}

// Suggested is a folder the person could allow with one click.
type Suggested struct {
	Path string `json:"path"`
	Name string `json:"name"`
	// Exists is false for the one Vicent offers to make.
	Exists bool `json:"exists"`
}

// ownFolder is the folder Vicent offers to make in the home folder.
const ownFolder = "Vicent"

// usual are the folders people keep work in. Only these names are looked
// at: Vicent does not list the home folder, which it has not been allowed.
var usual = []string{"Design", "Projects", "Documents", "Pictures", "Videos", "Movies", "Desktop"}

// SuggestFolders answers Vicent's own folder (made on request) and the
// usual folders that exist, without the ones already allowed.
func SuggestFolders(allowed []string) []Suggested {
	out := []Suggested{}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return out
	}
	if rh, err := folders.Resolve(home); err == nil {
		home = rh
	}
	has := func(p string) bool {
		for _, a := range allowed {
			if a == p {
				return true
			}
		}
		return false
	}
	for _, name := range append([]string{ownFolder}, usual...) {
		p := filepath.Join(home, name)
		st, err := os.Stat(p)
		exists := err == nil && st.IsDir()
		if has(p) || (!exists && (name != ownFolder || err == nil)) {
			continue
		}
		out = append(out, Suggested{Path: p, Name: name, Exists: exists})
	}
	return out
}

// makeOwnFolder makes Vicent's own folder in the home folder, the only one
// Vicent makes outside an allowed folder, and only when asked.
func makeOwnFolder(in string) error {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return errors.New("Vicent could not find your home folder. Type a folder's full path instead.")
	}
	if rh, err := folders.Resolve(home); err == nil {
		home = rh
	}
	if filepath.Clean(in) != filepath.Join(home, ownFolder) {
		return errors.New("Vicent only makes its own folder, " + filepath.Join(home, ownFolder) + ". Make other folders yourself, then allow them.")
	}
	if err := os.Mkdir(filepath.Join(home, ownFolder), 0o755); err != nil && !errors.Is(err, os.ErrExist) {
		return errors.New("Vicent could not make " + filepath.Join(home, ownFolder) + ". Make it yourself, then allow it.")
	}
	return nil
}

func nonNil(l []string) []string {
	if l == nil {
		return []string{}
	}
	return l
}

func (s *Server) allowFolder(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Path string `json:"path"`
		// Make asks for Vicent's own folder to be made first.
		Make bool `json:"make"`
	}
	if err := readJSON(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	if in.Make {
		if err := makeOwnFolder(in.Path); err != nil {
			s.fail(w, err)
			return
		}
	}
	p, err := AllowablePath(in.Path)
	if err != nil {
		s.fail(w, err)
		return
	}
	if err := s.Store.AllowFolder(p); err != nil {
		s.fail(w, err)
		return
	}
	s.writeFolders(w)
}

// AllowablePath checks a folder the person wants to allow: it must exist,
// and be neither the root nor the home folder itself (too wide).
func AllowablePath(in string) (string, error) {
	in = strings.TrimSpace(in)
	if strings.HasPrefix(in, "~") {
		home, _ := os.UserHomeDir()
		in = filepath.Join(home, strings.TrimPrefix(in, "~"))
	}
	if in == "" || !filepath.IsAbs(in) {
		return "", errors.New("Give the folder's full path, like /home/you/design.")
	}
	p, err := folders.Resolve(in)
	if err != nil {
		return "", err
	}
	st, err := os.Stat(p)
	if err != nil || !st.IsDir() {
		return "", errors.New("There is no folder at " + p + ". Check the spelling, or make the folder first.")
	}
	home, _ := os.UserHomeDir()
	if rh, err := folders.Resolve(home); err == nil && rh == p {
		return "", errors.New("That is your whole home folder. Allow a folder inside it, so Vicent stays out of the rest.")
	}
	if filepath.Dir(p) == p {
		return "", errors.New("That is the whole disk. Allow one folder, so Vicent stays out of the rest.")
	}
	return p, nil
}

func (s *Server) removeFolder(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Path string `json:"path"`
	}
	if err := readJSON(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	if err := s.Store.RemoveFolder(in.Path); err != nil {
		s.fail(w, err)
		return
	}
	s.writeFolders(w)
}

type projectView struct {
	state.Project
	Allowed bool `json:"allowed"`
	// From is the Brine session the project is a copy from.
	From string `json:"from,omitempty"`
}

func (s *Server) listProjects(w http.ResponseWriter, r *http.Request) {
	out := []projectView{}
	for _, p := range s.Store.Projects() {
		_, err := folders.Check(s.Store.Folders(), p.Dir)
		pv := projectView{Project: p, Allowed: err == nil}
		if p.Brine != nil {
			pv.From = p.Brine.Session
		}
		pv.Session, pv.Guard, pv.Brine, pv.Root = "", "", nil, ""
		out = append(out, pv)
	}
	writeJSON(w, http.StatusOK, map[string]any{"projects": out})
}

// newProject makes a project from Vicent's template in a new folder inside
// an allowed one.
func (s *Server) newProject(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
		Dir  string `json:"dir"`
	}
	if err := readJSON(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	p, err := s.CreateProject(r.Context(), in.Name, in.Dir)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, p)
}

// CreateProject scaffolds the template in dir (new or empty, inside an
// allowed folder), commits it and records the project.
func (s *Server) CreateProject(ctx context.Context, name, dir string) (state.Project, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 80 {
		return state.Project{}, errors.New("give the project a name (at most 80 characters)")
	}
	if dir == "" && s.Home != "" {
		// Inside Brine the project goes into Vicent's own folder: nobody types a path.
		dir = freeDir(s.Home, name)
	}
	if !filepath.IsAbs(dir) {
		return state.Project{}, errors.New("Give the folder's full path, like /home/you/design.")
	}
	d, err := folders.Check(s.Store.Folders(), dir)
	if err != nil {
		return state.Project{}, err
	}
	if err := project.Scaffold(d, name); err != nil {
		return state.Project{}, err
	}
	if _, err := gitx.Init(ctx, d, "New project “"+name+"”"); err != nil {
		return state.Project{}, err
	}
	p, err := s.Store.AddProject(name, d)
	if err != nil {
		return p, err
	}
	if g, err := gitx.Snapshot(d); err == nil {
		_ = s.Store.SetGuard(p.ID, string(g))
	}
	s.Hub.Publish(events.Event{Type: "projects"})
	return p, nil
}

func (s *Server) importProject(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Dir string `json:"dir"`
	}
	if err := readJSON(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	p, err := s.ImportProject(r.Context(), in.Dir)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, p)
}

// ImportProject records an existing web project (inside an allowed folder),
// writing a vicent.json with one frame when it has none.
func (s *Server) ImportProject(ctx context.Context, dir string) (state.Project, error) {
	if !filepath.IsAbs(dir) {
		return state.Project{}, errors.New("Give the folder's full path, like /home/you/design.")
	}
	d, err := folders.Check(s.Store.Folders(), dir)
	if err != nil {
		return state.Project{}, err
	}
	if st, err := os.Stat(d); err != nil || !st.IsDir() {
		return state.Project{}, errors.New("There is no folder at " + d + ". Check the spelling, or make the folder first.")
	}
	cfg, err := project.Load(d)
	if errors.Is(err, os.ErrNotExist) {
		if _, err := os.Stat(filepath.Join(d, "package.json")); err != nil {
			return state.Project{}, errors.New("this folder has no package.json: Vicent opens web projects (Vite, Next, Slidev…)")
		}
		cfg = project.Default(filepath.Base(d))
		if err := project.Save(d, cfg); err != nil {
			return state.Project{}, err
		}
	} else if err != nil {
		return state.Project{}, err
	}
	if !gitx.IsRepo(d) {
		if _, err := gitx.Init(ctx, d, "Start of the design history"); err != nil {
			return state.Project{}, err
		}
	} else if dirty, err := gitx.Dirty(ctx, d); err == nil && dirty {
		if _, err := gitx.Commit(ctx, d, "Add vicent.json", ""); err != nil {
			return state.Project{}, err
		}
	}
	p, err := s.Store.AddProject(cfg.Name, d)
	if err != nil {
		return p, err
	}
	if p.Guard == "" {
		if g, err := gitx.Snapshot(d); err == nil {
			_ = s.Store.SetGuard(p.ID, string(g))
		}
	}
	s.Hub.Publish(events.Event{Type: "projects"})
	return p, nil
}

// view is what the UI gets about an open project.
type view struct {
	Project  state.Project    `json:"project"`
	Config   *project.Config  `json:"config"`
	Dev      devserver.Status `json:"dev"`
	Preview  string           `json:"preview,omitempty"`
	Run      *runView         `json:"run,omitempty"`
	Presets  []project.Preset `json:"presets"`
	Tampered bool             `json:"tampered,omitempty"`
	// Brine is set for the copy of a session's app.
	Brine *linkView `json:"brine,omitempty"`
	// Screens say how each frame is shown (screens.go).
	Screens []screen `json:"screens"`
}

// linkView is what the page shows about where a project came from.
type linkView struct {
	Session string      `json:"session"`
	Unsent  gitx.Unsent `json:"unsent"`
	// Missing are names of settings files the app expects that did not come.
	Missing  []string   `json:"missing"`
	Returned *time.Time `json:"returned,omitempty"`
	// App is what serves it ("Next.js"), when Vicent knows.
	App string `json:"app,omitempty"`
	// Direct: elements carry their place in the source, so a click's worth
	// of change is written at once. Without it such changes go to the agent.
	Direct bool `json:"direct"`
	// Tunnel is the way to the session's own ports.
	Tunnel tunnelView `json:"tunnel"`
	// Settings is how many of the app's settings Vicent holds now.
	Settings int `json:"settings"`
}

func (s *Server) linkOf(ctx context.Context, p state.Project) *linkView {
	if p.Brine == nil {
		return nil
	}
	v := &linkView{Session: p.Brine.Session, Missing: nonNil(p.Brine.Missing), Unsent: gitx.Unsent{Names: []string{}}}
	if !p.Brine.Returned.IsZero() {
		t := p.Brine.Returned
		v.Returned = &t
	}
	if gitOK(p) == nil {
		if un, err := gitx.Since(ctx, p.Repo(), p.Brine.Base); err == nil {
			v.Unsent = un
		}
	}
	if app, err := webapp.Detect(p.Repo(), p.Dir); err == nil {
		v.App, v.Direct = app.Label, app.Wrapped
	}
	v.Tunnel = tunnelOf(s.liveOf(p.ID))
	v.Settings = len(s.settingsOf(p.ID))
	return v
}

func (s *Server) viewOf(r *http.Request, p state.Project) (view, error) {
	cfg, err := project.Load(p.Dir)
	if err != nil {
		return view{}, err
	}
	v := view{Project: p, Config: cfg, Presets: project.Presets, Dev: devserver.Status{State: devserver.StateStopped}}
	v.Tampered = gitOK(p) != nil
	v.Brine = s.linkOf(r.Context(), p)
	v.Project.Session, v.Project.Guard, v.Project.Brine, v.Project.Root = "", "", nil, ""
	s.mu.Lock()
	l := s.live[p.ID]
	s.mu.Unlock()
	if l != nil {
		v.Dev = l.dev.Status()
		v.Preview = l.preview.Origin()
		if s.Embed != nil {
			// The frames as the browser reaches them: through Brine's proxy.
			v.Preview = originsOf(r).Preview
		}
		l.mu.Lock()
		if l.run != nil {
			rv := l.run.view()
			v.Run = &rv
		}
		l.mu.Unlock()
	}
	v.Screens = s.screensOf(p)
	return v, nil
}

func (s *Server) getProject(w http.ResponseWriter, r *http.Request) {
	p, err := s.project(r.PathValue("id"))
	if err != nil {
		s.fail(w, err)
		return
	}
	v, err := s.viewOf(r, p)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// openProject starts the project's dev server and preview.
func (s *Server) openProject(w http.ResponseWriter, r *http.Request) {
	p, err := s.project(r.PathValue("id"))
	if err != nil {
		s.fail(w, err)
		return
	}
	if _, err := s.open(p); err != nil {
		s.fail(w, err)
		return
	}
	v, err := s.viewOf(r, p)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (s *Server) open(p state.Project) (*live, error) {
	cfg, err := project.Load(p.Dir)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if l := s.live[p.ID]; l != nil {
		l.dev.Start()
		return l, nil
	}
	var pv *preview.Preview
	if s.Shared != nil {
		// Inside Brine one project has the frames' port: this one takes it
		// from the one that had it.
		if err := s.handOver(p); err != nil {
			return nil, err
		}
		pv = s.Shared
		pv.SetProject(p.ID)
	} else if pv, err = preview.Open(s.UIOrigin(), CookieName); err != nil {
		return nil, err
	}
	l := &live{id: p.ID, dir: p.Dir, preview: pv, opened: time.Now()}
	if p.Brine != nil && s.Embed != nil {
		// Brine opens the tunnel to the session's ports after the project
		// opens: when the wait is over, the pages look again.
		time.AfterFunc(tunnelWait+time.Second, func() {
			if s.liveOf(p.ID) == l {
				s.recheck(p, l)
			}
		})
	}
	if st, err := os.Stat(filepath.Join(p.Dir, project.File)); err == nil {
		l.cfgMod = st.ModTime()
	}
	if st, err := os.Stat(filepath.Join(p.Dir, tokens.File)); err == nil {
		l.tokMod = st.ModTime()
	}
	l.dev = &devserver.Server{Dir: p.Dir, Command: cfg.Dev.Command, Port: cfg.Dev.Port, OnChange: func(st devserver.Status) {
		if st.State == devserver.StateRunning {
			pv.SetUpstream(st.Port)
		} else {
			pv.SetUpstream(0)
		}
		if p.Brine != nil {
			s.devChanged(p, l, st)
		}
		st.Log = nil
		s.Hub.Publish(events.Event{Type: "dev", Project: p.ID, Data: st})
	}, OnInstalled: func(ctx context.Context) { s.keepInstall(ctx, p) }}
	s.guestDev(l.dev, p)
	l.dev.Secret = s.settings[p.ID]
	s.live[p.ID] = l
	s.openLayer(p, l)
	l.dev.Start()
	if s.Shared != nil {
		s.Hub.Publish(events.Event{Type: "open", Data: map[string]string{"project": p.ID, "name": p.Name}})
	}
	return l, nil
}

// guestDev sets a dev server up for an app Vicent did not make: its own
// package manager, a workspace's top to install in, the port given the way
// its tool takes it. The copy of a session's app is always started this
// way (unless it brought a vicent.json of its own); any other project
// keeps its vicent.json's command, and gets only the package manager.
func (s *Server) guestDev(d *devserver.Server, p state.Project) {
	root := p.Repo()
	app, err := webapp.Detect(root, p.Dir)
	if err == nil && app.Kind == webapp.Static {
		app.Dev = webapp.StaticDev(app.Site, s.ownVite())
	}
	if p.Brine != nil {
		d.Stamp = true
		own := false
		if rel, rerr := filepath.Rel(root, filepath.Join(p.Dir, project.File)); rerr == nil {
			own = gitx.Tracked(context.Background(), root, filepath.ToSlash(rel))
		}
		if err != nil && !own {
			d.Prepare = func() error { return err }
			return
		}
		if !own {
			d.Command, d.Env, d.Port = app.Dev, app.Env, 0
		}
	}
	if err != nil {
		return
	}
	if p.Brine != nil || app.Manager != "npm" || app.InstallDir != p.Dir {
		d.Installs, d.InstallDir = app.Install, app.InstallDir
	}
	for _, a := range d.Command {
		if a == webapp.ViteConfig {
			d.Prepare = func() error { return webapp.WriteViteConfig(root, p.Dir) }
		}
	}
}

// ownVite is the newest Vite installed in one of Vicent's own projects
// (made from its template), to serve a static site with no download.
func (s *Server) ownVite() string {
	var dirs []string
	for _, p := range s.Store.Projects() {
		if p.Brine == nil {
			dirs = append(dirs, p.Dir)
		}
	}
	return webapp.FindVite(dirs...)
}

// ErrOtherBusy is another project still working when this one asks for the
// frames' port.
type ErrOtherBusy struct{ Name string }

func (e ErrOtherBusy) Error() string {
	return "“" + e.Name + "” is still working on a request. Wait for it to finish, or stop it there, then open this project."
}

// handOver closes the project that has the frames' port, for p to take it.
// A project in the middle of a request keeps the port. s.mu is held.
func (s *Server) handOver(p state.Project) error {
	for id, l := range s.live {
		if id == p.ID {
			continue
		}
		l.mu.Lock()
		busy := l.run != nil
		l.mu.Unlock()
		if busy {
			name := id
			if other, err := s.Store.Project(id); err == nil {
				name = other.Name
			}
			return ErrOtherBusy{Name: name}
		}
	}
	for id, l := range s.live {
		if id == p.ID {
			continue
		}
		delete(s.live, id)
		s.Shared.SetProject("")
		// Its dev server stops in the background: the port is already free of it.
		l.closeTunnel()
		l.closeLayer()
		go l.dev.Stop()
		s.Hub.Publish(events.Event{Type: "dev", Project: id, Data: devserver.Status{State: devserver.StateStopped}})
	}
	return nil
}

func (s *Server) liveOf(id string) *live {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.live[id]
}

func (s *Server) closeLive(id string) {
	s.mu.Lock()
	l := s.live[id]
	delete(s.live, id)
	s.mu.Unlock()
	if l == nil {
		return
	}
	l.mu.Lock()
	if l.run != nil {
		l.run.cancel()
	}
	l.mu.Unlock()
	l.closeTunnel()
	l.closeLayer()
	l.dev.Stop()
	if l.preview.Shared() {
		if l.preview.Project() == id {
			l.preview.SetProject("")
		}
		return
	}
	_ = l.preview.Close()
}

// Close stops every dev server, preview and run.
func (s *Server) Close() {
	s.mu.Lock()
	ids := make([]string, 0, len(s.live))
	for id := range s.live {
		ids = append(ids, id)
	}
	s.mu.Unlock()
	for _, id := range ids {
		s.closeLive(id)
	}
	if s.Shared != nil {
		_ = s.Shared.Close()
	}
}

// trustProject accepts the project's .git as it is now, after a person
// checked it.
func (s *Server) trustProject(w http.ResponseWriter, r *http.Request) {
	p, err := s.project(r.PathValue("id"))
	if err != nil {
		s.fail(w, err)
		return
	}
	g, err := gitx.Snapshot(p.Repo())
	if err != nil {
		s.fail(w, err)
		return
	}
	if err := s.Store.SetGuard(p.ID, string(g)); err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// Watch tells the UI when an open project's vicent.json changes on disk
// (the agent, or a person in an editor).
func (s *Server) Watch(ctx context.Context) {
	t := time.NewTicker(700 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		s.mu.Lock()
		ls := make([]*live, 0, len(s.live))
		for _, l := range s.live {
			ls = append(ls, l)
		}
		s.mu.Unlock()
		for _, l := range ls {
			if s.modified(l, project.File, &l.cfgMod) {
				s.publishFrames(l.id, l.dir)
			}
			if s.modified(l, tokens.File, &l.tokMod) {
				s.publishTokens(l.id, l.dir)
			}
		}
	}
}

// modified reports whether a project file changed since last seen.
func (s *Server) modified(l *live, file string, seen *time.Time) bool {
	var mod time.Time
	if st, err := os.Stat(filepath.Join(l.dir, file)); err == nil {
		mod = st.ModTime()
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	changed := !mod.Equal(*seen)
	*seen = mod
	return changed
}

func (s *Server) publishFrames(id, dir string) {
	cfg, err := project.Load(dir)
	if err != nil {
		s.Hub.Publish(events.Event{Type: "config-error", Project: id, Data: err.Error()})
		return
	}
	s.Hub.Publish(events.Event{Type: "frames", Project: id, Data: cfg.Frames})
}

func (s *Server) presets(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, project.Presets)
}

// installFiles are what installing the packages may write outside
// node_modules.
var installFiles = map[string]bool{"package-lock.json": true}

// waitInstalled waits (a few minutes at most) while Vicent installs the
// app's packages: the install writes a lockfile that keepInstall takes back
// or records once it ends, so what is changed meanwhile is not the app's.
// It must be called without the project's lock, which keepInstall takes.
func waitInstalled(ctx context.Context, l *live) {
	deadline := time.Now().Add(5 * time.Minute)
	for l.dev.Status().State == devserver.StateInstalling && time.Now().Before(deadline) && ctx.Err() == nil {
		time.Sleep(100 * time.Millisecond)
	}
}

// keepInstall records what Vicent's install of the packages wrote, so it
// does not show up as a change made outside Vicent: in the project's first
// commit while the project is new, else as a step of its own.
//
// It waits for the project's lock on the dev server's own goroutine: who
// holds the lock may be stopping that server (an update from Brine, a
// delete), so a stop (ctx) leaves it with nothing to do.
func (s *Server) keepInstall(stop context.Context, p state.Project) {
	unlock := lockProject(p.ID)
	defer unlock()
	if stop.Err() != nil || gitOK(p) != nil {
		return
	}
	ctx := context.Background()
	if p.Brine != nil {
		s.undoInstall(ctx, p)
		return
	}
	changed, err := gitx.Changed(ctx, p.Dir)
	if err != nil || len(changed) == 0 {
		return
	}
	for _, f := range changed {
		if !installFiles[f] {
			return // someone else's changes too: leave them to be seen
		}
	}
	if h, err := gitx.Log(ctx, p.Dir, 1); err == nil && len(h) == 1 && isStart(h[0].Subject) {
		if gitx.Amend(ctx, p.Dir, changed...) == nil {
			s.Hub.Publish(events.Event{Type: "history", Project: p.ID})
		}
		return
	}
	if _, err := gitx.Commit(ctx, p.Dir, "Install packages", ""); err == nil {
		s.Hub.Publish(events.Event{Type: "history", Project: p.ID})
	}
}

// undoInstall takes back what installing the packages wrote in the copy
// of a session's app: a lockfile it changed goes back to what the session
// has, one it made is kept out of git. An install is Vicent's own need,
// never a change to send.
func (s *Server) undoInstall(ctx context.Context, p state.Project) {
	root := p.Repo()
	changed, err := gitx.Changed(ctx, root)
	if err != nil {
		return
	}
	excluded := false
	for _, f := range changed {
		lock := false
		for _, name := range webapp.AllLockfiles {
			lock = lock || filepath.Base(f) == name
		}
		if !lock {
			continue
		}
		if gitx.Tracked(ctx, root, f) {
			_ = gitx.Restore(ctx, root, f)
		} else if gitx.Exclude(root, "/"+f) == nil {
			excluded = true
		}
	}
	if excluded {
		if g, err := gitx.Snapshot(root); err == nil {
			_ = s.Store.SetGuard(p.ID, string(g))
		}
	}
}

// isStart is the subject of the commit Vicent makes when it creates or
// imports a project.
func isStart(subject string) bool {
	s, ok := strings.CutPrefix(subject, gitx.Prefix)
	return ok && (strings.HasPrefix(s, "New project “") || s == "Start of the design history" || s == "Add vicent.json")
}

var notSlug = regexp.MustCompile(`[^a-z0-9]+`)

// freeDir is a folder in home named after a project, not yet there.
func freeDir(home, name string) string {
	base := strings.Trim(notSlug.ReplaceAllString(strings.ToLower(name), "-"), "-")
	if len(base) > 40 {
		base = strings.Trim(base[:40], "-")
	}
	if base == "" {
		base = "project"
	}
	dir := filepath.Join(home, base)
	for n := 2; ; n++ {
		if _, err := os.Lstat(dir); errors.Is(err, os.ErrNotExist) {
			return dir
		}
		dir = filepath.Join(home, base+"-"+strconv.Itoa(n))
	}
}

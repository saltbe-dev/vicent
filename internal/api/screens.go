package api

import (
	"context"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/saltbe-dev/vicent/internal/devserver"
	"github.com/saltbe-dev/vicent/internal/events"
	"github.com/saltbe-dev/vicent/internal/project"
	"github.com/saltbe-dev/vicent/internal/state"
)

// A screen always opens (docs/brine-embed.md): a frame is never left as an
// error or a blank page. Each frame is shown one of three ways:
//
//	live    the app's own page, running here
//	sample  the same, with sample data standing in for what failed
//	still   a picture of the screen as the session shows it
//
// and, when it is not plainly live, a reason in a person's words. That a
// dev server answers is not that a screen works: the watch in the page
// (preview/watch.js) says what it sees, and the daemon looks at the page's
// answer itself when no page is open.

// Ways a frame is shown.
const (
	ViewLive   = "live"
	ViewSample = "sample"
	ViewStill  = "still"
)

// Kinds of trouble a screen can be in.
const (
	TroubleBuild    = "build"    // the dev server drew an error over the page
	TroublePage     = "page"     // the page that came is an error page
	TroubleBlank    = "blank"    // nothing on it
	TroubleSignIn   = "sign-in"  // the app sent the person to its sign-in
	TroubleRequests = "requests" // it asked for data and got errors
)

// failedRequest is a request of a page that did not get an answer it could use.
type failedRequest struct {
	Method string `json:"method"`
	URL    string `json:"url"`
	Status int    `json:"status"`
}

// health is what is known about one frame's page.
type health struct {
	// Trouble is "" when the page is fine.
	Trouble string
	Reason  string
	Detail  string
	Failed  []failedRequest
	Errors  []string
	// Samples are the requests answered with sample data.
	Samples []string
	// Page: a page in a browser said so (else the daemon's own look).
	Page bool
	// Connecting: requests failed while the tunnel to the session's
	// server was still to come; not a trouble yet.
	Connecting bool
	At         time.Time
}

// screen is one frame as the page and Brine are told about it.
type screen struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Path   string `json:"path"`
	View   string `json:"view"`
	Reason string `json:"reason"`
	// Width and Height are the frame's size, for a picture taken at it.
	Width  int `json:"width"`
	Height int `json:"height"`
	// Still: there is a picture of this screen from the session.
	Still bool `json:"still"`
	// Trouble is the kind of trouble, when there is one.
	Trouble string `json:"trouble,omitempty"`
	// Samples are the requests answered with sample data.
	Samples []string `json:"samples,omitempty"`
	// Failed are the requests that got no usable answer.
	Failed []failedRequest `json:"failed,omitempty"`
	// Repairing: Vicent is looking for what this screen needs.
	Repairing bool `json:"repairing,omitempty"`
	// Detail is what the app itself said of the trouble, for "Show details".
	Detail string `json:"detail,omitempty"`
	// NoCLI: a repair would be tried, but no AI CLI is signed in.
	NoCLI bool `json:"no_cli,omitempty"`
}

// watchReport is what the watch in a page says (preview/watch.js). It
// comes from the project's page: every word of it is data.
type watchReport struct {
	First   string          `json:"first"`
	Path    string          `json:"path"`
	State   string          `json:"state"`
	Overlay string          `json:"overlay"`
	ErrPage string          `json:"page"`
	Blank   bool            `json:"blank"`
	Errors  []string        `json:"errors"`
	Failed  []failedRequest `json:"failed"`
	Samples []string        `json:"samples"`
}

var (
	signInPath = regexp.MustCompile(`(?i)(^|/)(log-?in|sign-?in|signin|auth|sso|session/new|account/login|users/sign_in)(/|$|\?)`)
	methodRe   = regexp.MustCompile(`^[A-Z]{1,8}$`)
)

func firstLine(s string, max int) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	return oneLine(s, max)
}

// judge turns a page's report into what is known about the frame.
// path is the frame's own: a page that ended somewhere else was sent there.
func judge(rep watchReport, path string) health {
	h := health{Page: true, At: time.Now()}
	for i, e := range rep.Errors {
		if i < 5 {
			h.Errors = append(h.Errors, oneLine(e, 300))
		}
	}
	signIn := false
	for i, f := range rep.Failed {
		if i >= 12 {
			break
		}
		f.Method, f.URL = oneLine(f.Method, 8), oneLine(f.URL, 200)
		if !methodRe.MatchString(f.Method) || f.URL == "" || f.Status < 0 || f.Status > 999 {
			continue
		}
		h.Failed = append(h.Failed, f)
		signIn = signIn || f.Status == 401 || f.Status == 403
	}
	for i, s := range rep.Samples {
		if i < 20 {
			h.Samples = append(h.Samples, oneLine(s, 220))
		}
	}
	// Where the page was asked to be: the frame's path, or (a link followed
	// inside the frame) where it first loaded. A server sends to its sign-in
	// page before any of the page's code runs, so the frame's path counts.
	first, now := oneLine(rep.First, 300), oneLine(rep.Path, 300)
	if path != "" && !signInPath.MatchString(path) {
		first = path
	}
	switch {
	case rep.Overlay != "":
		h.Trouble, h.Detail = TroubleBuild, oneLine(rep.Overlay, 400)
		h.Reason = "The app has an error on this screen: " + firstLine(rep.Overlay, 160)
	case rep.ErrPage != "":
		h.Trouble, h.Detail = TroublePage, oneLine(rep.ErrPage, 300)
		h.Reason = "The app answered with an error page: " + firstLine(rep.ErrPage, 120)
	case now != first && signInPath.MatchString(now) && !signInPath.MatchString(first):
		h.Trouble = TroubleSignIn
		h.Reason = "The app asks to sign in before it shows this screen."
	case rep.Blank:
		h.Trouble = TroubleBlank
		h.Reason = "The screen came up empty here."
		if len(h.Errors) > 0 {
			h.Detail = h.Errors[0]
		}
	case signIn:
		h.Trouble = TroubleSignIn
		h.Reason = "The app asks to sign in before it gives this screen its data."
	case len(h.Failed) > 0:
		h.Trouble = TroubleRequests
		h.Reason = "This screen asked for data and got no answer it could use: " + failedWords(h.Failed) + "."
	}
	return h
}

func failedWords(list []failedRequest) string {
	var w []string
	for i, f := range list {
		if i == 3 {
			w = append(w, "and "+strconv.Itoa(len(list)-3)+" more")
			break
		}
		s := f.Method + " " + f.URL
		if f.Status > 0 {
			s += " (" + strconv.Itoa(f.Status) + ")"
		} else {
			s += " (no answer)"
		}
		w = append(w, s)
	}
	return strings.Join(w, ", ")
}

// screenOf decides how one frame is shown.
func (s *Server) screenOf(p state.Project, l *live, f project.Frame) screen {
	sc := screen{ID: f.ID, Name: f.Name, Path: f.Path, View: ViewLive, Width: f.Width, Height: f.Height, Still: s.hasStill(p.ID, f.Path)}
	still := func(reason string) {
		sc.Reason = reason
		if sc.Still {
			sc.View = ViewStill
		}
	}
	if l == nil {
		still("The app is not open in Vicent now.")
		return sc
	}
	dev := l.dev.Status()
	l.mu.Lock()
	h, known := l.health[f.ID]
	l.mu.Unlock()
	switch dev.State {
	case devserver.StateInstalling:
		still("Vicent is installing the app's packages.")
		return sc
	case devserver.StateStarting:
		still("Vicent is starting the app.")
		return sc
	case devserver.StateFailed:
		sc.Trouble, sc.Detail = TroubleBuild, oneLine(dev.Error, 400)
		still("The app did not start here: " + firstLine(dev.Error, 200))
		return sc
	case devserver.StateStopped:
		still("The app is not running in Vicent now.")
		return sc
	}
	l.mu.Lock()
	sc.Repairing = l.repair != nil && l.repair.frames[f.ID]
	note := l.note
	tried := l.layer != nil && l.layer.HasTried(causeOf(f, h))
	l.mu.Unlock()
	if !known {
		return sc
	}
	sc.Samples, sc.Failed = h.Samples, h.Failed
	if h.Trouble != "" {
		sc.Trouble, sc.Detail = h.Trouble, h.Detail
		reason := h.Reason
		switch {
		case sc.Repairing:
			reason += " Vicent is looking for sample data to show it with."
		case tried && note != "":
			reason += " " + note
		case p.Brine != nil && causeOf(f, h) != "" && !tried && !s.repairable():
			sc.NoCLI = true
			reason += " With Claude connected, Vicent can look for sample data to show it with."
		}
		still(reason)
		return sc
	}
	if h.Connecting {
		sc.Reason = h.Reason
	}
	sc.Samples = append(sc.Samples, l.standIns(f)...)
	if len(sc.Samples) > 0 {
		sc.View = ViewSample
		sc.Reason = "Sample data stands in for what the app could not get here: " + strings.Join(firstN(sc.Samples, 3), ", ") + "."
	}
	return sc
}

func firstN(l []string, n int) []string {
	if len(l) <= n {
		return l
	}
	return append(append([]string{}, l[:n]...), "and "+strconv.Itoa(len(l)-n)+" more")
}

func (s *Server) screensOf(p state.Project) []screen {
	out := []screen{}
	cfg, err := project.Load(p.Dir)
	if err != nil {
		return out
	}
	l := s.liveOf(p.ID)
	for _, f := range cfg.Frames {
		out = append(out, s.screenOf(p, l, f))
	}
	return out
}

func (s *Server) publishScreens(p state.Project) {
	s.Hub.Publish(events.Event{Type: "screens", Project: p.ID, Data: s.screensOf(p)})
}

func (s *Server) listScreens(w http.ResponseWriter, r *http.Request) {
	p, err := s.project(r.PathValue("id"))
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"screens": s.screensOf(p)})
}

// frameHealth takes what the watch in a frame's page said, passed on by
// Vicent's own page.
func (s *Server) frameHealth(w http.ResponseWriter, r *http.Request) {
	p, err := s.project(r.PathValue("id"))
	if err != nil {
		s.fail(w, err)
		return
	}
	var rep watchReport
	if err := readJSON(r, &rep); err != nil {
		s.fail(w, err)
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
	l := s.liveOf(p.ID)
	if l == nil {
		writeJSON(w, http.StatusOK, map[string]any{"screens": s.screensOf(p)})
		return
	}
	h := judge(rep, cfg.Frames[i].Path)
	if h.Trouble == TroubleRequests && s.awaitingTunnel(p, l) {
		h.Trouble, h.Reason, h.Connecting = "", "Connecting to the session's server…", true
	}
	if s.setHealth(l, cfg.Frames[i].ID, h) {
		s.publishScreens(p)
		s.troubled(p, l, cfg.Frames[i], h)
	}
	writeJSON(w, http.StatusOK, map[string]any{"screen": s.screenOf(p, l, cfg.Frames[i])})
}

// setHealth records a frame's health and reports whether it changed what
// is shown.
func (s *Server) setHealth(l *live, frame string, h health) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.health == nil {
		l.health = map[string]health{}
	}
	old, had := l.health[frame]
	// The daemon's own look does not undo what a page saw a moment ago.
	if had && old.Page && !h.Page && time.Since(old.At) < 30*time.Second {
		return false
	}
	l.health[frame] = h
	return !had || old.Trouble != h.Trouble || old.Reason != h.Reason || strings.Join(old.Samples, "\n") != strings.Join(h.Samples, "\n")
}

// tunnelWait is how long a session's project waits for Brine's tunnel
// to its server before a page's failed requests count as trouble
// (VICENT_TUNNEL_WAIT, a Go duration, changes it: for tests).
var tunnelWait = func() time.Duration {
	if d, err := time.ParseDuration(os.Getenv("VICENT_TUNNEL_WAIT")); err == nil && d >= 0 {
		return d
	}
	return 20 * time.Second
}()

// awaitingTunnel: the project came from a session, runs inside Brine, and
// the tunnel to the session's server is not up yet, but may still come.
func (s *Server) awaitingTunnel(p state.Project, l *live) bool {
	if p.Brine == nil || s.Embed == nil {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.tunnel == nil && time.Since(l.opened) < tunnelWait
}

// recheck forgets what was seen of requests and sign-in of their requests (the session's
// server may answer now, or the wait for it is over) and asks the page
// to load the frames in trouble again.
func (s *Server) recheck(p state.Project, l *live) {
	ids := []string{}
	l.mu.Lock()
	for id, h := range l.health {
		if h.Connecting || h.Trouble == TroubleRequests || h.Trouble == TroubleSignIn {
			delete(l.health, id)
			ids = append(ids, id)
		}
	}
	l.mu.Unlock()
	sort.Strings(ids)
	s.publishScreens(p)
	s.Hub.Publish(events.Event{Type: "recheck", Project: p.ID, Data: ids})
	// With no page open nothing would look again, and what was forgotten
	// would read as fine for good: the daemon looks itself.
	if len(ids) > 0 {
		if st := l.dev.Status(); st.State == devserver.StateRunning {
			s.probe(p, l, st.Port)
		}
	}
}

// forgetHealth drops what was known: the app starts again, or its code changed.
func (l *live) forgetHealth() {
	l.mu.Lock()
	l.health = nil
	l.mu.Unlock()
}

var probeClient = &http.Client{Timeout: 45 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

// probe is the daemon's own look at every frame's page, for when no page
// is open in a browser (a request that came through Brine's agent): the
// answer's status, and where it sends the person.
func (s *Server) probe(p state.Project, l *live, port int) {
	cfg, err := project.Load(p.Dir)
	if err != nil {
		return
	}
	changed := false
	for _, f := range cfg.Frames {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://localhost:"+strconv.Itoa(port)+f.Path, nil)
		if err != nil {
			cancel()
			continue
		}
		req.Header.Set("Accept", "text/html")
		// As the preview does: a sample user's cookie (repair.go).
		l.mu.Lock()
		if l.layer != nil {
			for _, c := range l.layer.Cookies {
				req.AddCookie(&http.Cookie{Name: c.Name, Value: c.Value})
			}
		}
		l.mu.Unlock()
		h := health{At: time.Now()}
		resp, err := probeClient.Do(req)
		switch {
		case err != nil:
			cancel()
			continue // the server went away: its state says so
		case resp.StatusCode >= 500:
			h.Trouble = TroublePage
			h.Reason = "The app answered with an error for this screen (" + strconv.Itoa(resp.StatusCode) + ")."
		case resp.StatusCode == 401 || resp.StatusCode == 403:
			h.Trouble = TroubleSignIn
			h.Reason = "The app asks to sign in before it shows this screen."
		case resp.StatusCode >= 300 && resp.StatusCode < 400:
			if loc := resp.Header.Get("Location"); signInPath.MatchString(loc) && !signInPath.MatchString(f.Path) {
				h.Trouble = TroubleSignIn
				h.Reason = "The app asks to sign in before it shows this screen."
			}
		}
		resp.Body.Close()
		cancel()
		if s.setHealth(l, f.ID, h) {
			changed = true
			s.troubled(p, l, f, h)
		}
	}
	if changed {
		s.publishScreens(p)
	}
}

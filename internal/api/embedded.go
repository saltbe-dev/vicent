package api

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/saltbe-dev/vicent/internal/embed"
	"github.com/saltbe-dev/vicent/internal/folders"
	"github.com/saltbe-dev/vicent/internal/preview"
	"github.com/saltbe-dev/vicent/internal/web"
)

// Vicent inside Brine (docs/brine-embed.md). Brine's proxy is the only way
// to the UI's port: it proves itself with a secret on every request and
// names the origins the browser sees. With the secret the person is signed
// in (Brine did that); without it everything is refused but the health
// check.

// HealthPath answers whether Vicent is up, to anyone who can reach the port.
const HealthPath = "/healthz"

// Embedded turns the embedded mode on: the secret, the one preview for the
// open project, and folders of Vicent's own in dataDir (made and allowed),
// so nobody has to type a path.
func (s *Server) Embedded(c *embed.Config, dataDir string) error {
	home, err := s.ownFolder(filepath.Join(dataDir, "projects"))
	if err != nil {
		return err
	}
	media, err := s.ownFolder(filepath.Join(dataDir, "media"))
	if err != nil {
		return err
	}
	pv, err := preview.OpenShared(c.PreviewListen, CookieName)
	if err != nil {
		return err
	}
	s.Embed, s.Shared, s.Home, s.Media = c, pv, home, media
	return nil
}

// ownFolder makes a folder of Vicent's own and allows it.
func (s *Server) ownFolder(dir string) (string, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	real, err := folders.Resolve(dir)
	if err != nil {
		return "", err
	}
	return real, s.Store.AllowFolder(real)
}

type originsKey struct{}

// originsOf is the origins Brine's proxy gave for this request (zero
// outside the embedded mode, and on the control socket).
func originsOf(r *http.Request) embed.Origins {
	o, _ := r.Context().Value(originsKey{}).(embed.Origins)
	return o
}

func (s *Server) webEmbedded(api http.Handler) http.Handler {
	ui := web.HandlerFramed(func(r *http.Request) (string, string) {
		o := originsOf(r)
		return o.Preview, o.Parent
	})
	bridge := s.bridge()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if r.URL.Path == HealthPath {
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
				return
			}
			w.Header().Set("Cache-Control", "no-store")
			// Whether Vicent is in the middle of something, so that Brine
			// knows when stopping it would cost the person work. No more
			// than that: this answers without the secret.
			writeJSON(w, http.StatusOK, map[string]bool{"ok": true, "busy": s.Busy()})
			return
		}
		if !s.hostOK(r.Host) {
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}
		if !s.Embed.Authorized(r) {
			w.Header().Set("Cache-Control", "no-store")
			writeErr(w, http.StatusForbidden, errors.New("this Vicent runs inside Brine: open it from Brine's Vicent tab"))
			return
		}
		if isBridge(r.URL.Path) {
			// Brine's server, not a page: no origins to check.
			bridge.ServeHTTP(w, r)
			return
		}
		o, err := embed.OriginsOf(r)
		if err != nil {
			w.Header().Set("Cache-Control", "no-store")
			writeErr(w, http.StatusBadRequest, errors.New("Brine's proxy did not say where this page is shown ("+err.Error()+")"))
			return
		}
		if !sameSite(r, o) {
			w.Header().Set("Cache-Control", "no-store")
			writeErr(w, http.StatusForbidden, errors.New("this page of Vicent is shown only inside Brine's Vicent tab"))
			return
		}
		r = r.WithContext(contextWith(r, o))
		if longWork(r) {
			s.working.Add(1)
			defer s.working.Add(-1)
		}
		if !strings.HasPrefix(r.URL.Path, "/api/") {
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
				return
			}
			ui.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		// A change must come from Vicent's own page, at the origin the proxy
		// names. A page of a project (the frames' origin) or any other page
		// that reaches the proxy cannot make one.
		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Header.Get("Origin") != o.UI {
			writeErr(w, http.StatusForbidden, errors.New("cross-origin request refused"))
			return
		}
		if r.URL.Path == "/api/me" {
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "embedded": true, "parent": o.Parent, "preview": o.Preview})
			return
		}
		if r.URL.Path == "/api/auth" {
			writeErr(w, http.StatusNotFound, errors.New("there is no sign-in inside Brine"))
			return
		}
		api.ServeHTTP(w, r)
	})
}

func contextWith(r *http.Request, o embed.Origins) context.Context {
	return context.WithValue(r.Context(), originsKey{}, o)
}

// sameSite is whether the browser says the request comes from Vicent's own
// page (Sec-Fetch-Site: same-origin). The one exception is Brine's page
// loading the UI into its frame: a navigation of an iframe, from another
// origin by nature. A stream of events or a WebSocket is never that, and a
// WebSocket also names Vicent's origin.
//
// A browser sends Sec-Fetch-Site only to a page it trusts (HTTPS, or
// 127.0.0.1): over plain HTTP on a local network it sends none, and then
// this has nothing to check. The secret, the Origin of a change and
// frame-ancestors still hold there.
func sameSite(r *http.Request, o embed.Origins) bool {
	socket := strings.EqualFold(r.Header.Get("Upgrade"), "websocket")
	if socket && r.Header.Get("Origin") != o.UI {
		return false
	}
	if origin := r.Header.Get("Origin"); origin != "" && origin != o.UI {
		return false
	}
	site := r.Header.Values("Sec-Fetch-Site")
	if len(site) == 0 {
		return true
	}
	if len(site) == 1 && site[0] == "same-origin" {
		return true
	}
	stream := socket || strings.Contains(r.Header.Get("Accept"), "text/event-stream") || r.URL.Path == "/api/events"
	return len(site) == 1 && !stream && !strings.HasPrefix(r.URL.Path, "/api/") &&
		(r.Method == http.MethodGet || r.Method == http.MethodHead) &&
		r.Header.Get("Sec-Fetch-Mode") == "navigate" && r.Header.Get("Sec-Fetch-Dest") == "iframe"
}

// longWork is whether a request is work in itself while it lasts: a file
// on its way in, an export being made, the AI asked something.
func longWork(r *http.Request) bool {
	p := r.URL.Path
	switch r.Method {
	case http.MethodPost:
		return p == "/api/video/upload" || p == "/api/image/photos" || p == "/api/image/presets" || p == "/api/image/suggest"
	case http.MethodGet:
		return strings.HasPrefix(p, "/api/projects/") && strings.HasSuffix(p, "/export")
	}
	return false
}

// Busy is whether Vicent is in the middle of something a person would
// lose or wait for again if it stopped now: the agent working, an export,
// a file being sent, a video being prepared.
func (s *Server) Busy() bool {
	if s.working.Load() > 0 {
		return true
	}
	s.mu.Lock()
	lives := make([]*live, 0, len(s.live))
	for _, l := range s.live {
		lives = append(lives, l)
	}
	s.mu.Unlock()
	for _, l := range lives {
		l.mu.Lock()
		running := l.run != nil
		l.mu.Unlock()
		if running {
			return true
		}
	}
	if vs := s.Videos; vs != nil {
		vs.mu.Lock()
		busy := false
		for _, c := range vs.chats {
			busy = busy || (c != nil && c.run != nil)
		}
		for _, x := range vs.exports {
			busy = busy || x.Running
		}
		vs.mu.Unlock()
		if busy {
			return true
		}
		for _, v := range vs.Store.List() {
			if v.State == "preparing" {
				return true
			}
		}
	}
	if im := s.Images; im != nil {
		im.mu.Lock()
		busy := im.describe != nil && im.describe.Running
		for _, b := range im.batches {
			busy = busy || b.Running
		}
		im.mu.Unlock()
		if busy {
			return true
		}
	}
	return false
}

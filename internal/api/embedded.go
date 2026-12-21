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
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if r.URL.Path == HealthPath {
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
				return
			}
			w.Header().Set("Cache-Control", "no-store")
			writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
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
		o, err := embed.OriginsOf(r)
		if err != nil {
			w.Header().Set("Cache-Control", "no-store")
			writeErr(w, http.StatusBadRequest, errors.New("Brine's proxy did not say where this page is shown ("+err.Error()+")"))
			return
		}
		r = r.WithContext(contextWith(r, o))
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

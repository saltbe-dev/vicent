// Package api is vicent-core's API: the web UI's (on 127.0.0.1, signed in
// with a cookie) and the control socket's (the owner of this computer: the
// CLI, the desktop app and the agent's MCP server).
package api

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/saltbe-dev/vicent/internal/agent"
	"github.com/saltbe-dev/vicent/internal/embed"
	"github.com/saltbe-dev/vicent/internal/events"
	"github.com/saltbe-dev/vicent/internal/preview"
	"github.com/saltbe-dev/vicent/internal/shot"
	"github.com/saltbe-dev/vicent/internal/state"
	"github.com/saltbe-dev/vicent/internal/web"
)

// CookieName is the UI's sign-in cookie.
const CookieName = "vicent_ui"

// Server is the API.
type Server struct {
	// langs is the language of each project's last request that Vicent
	// was sure of (project ID → "pt").
	langs  sync.Map
	Store  *state.Store
	Hub    *events.Hub
	Runner *agent.Runner
	// CLIs are the AI CLIs Vicent can start (set on first use).
	CLIs *agent.CLIs
	// sheetWait: projects whose brand sheet waits for a signed-in CLI (id → refs.Ref).
	sheetWait sync.Map
	// Data is Vicent's own folder (state, trash); "" in some tests.
	Data string
	// Shooter renders frames to images (nil: no browser).
	Shooter *shot.Shooter
	// Images is the preset library and its photos (nil: not available).
	Images *Images
	// Videos is the video track (nil: not available).
	Videos *Videos
	Log    *slog.Logger
	// Key signs the UI in: the sign-in link carries it, the cookie is
	// derived from it.
	Key []byte
	// Port is the web port (set before serving).
	Port int
	// Embed is set when Vicent runs inside Brine (embedded.go): Brine's
	// proxy is then the only way in, and it signs the person in.
	Embed *embed.Config
	// Shared is the embedded mode's one preview, for the project that is open.
	Shared *preview.Preview
	// Home is the embedded mode's folder for projects, made and allowed at start.
	Home string
	// Media is the embedded mode's folder for what the browser sends (videos).
	Media string

	mu   sync.Mutex
	live map[string]*live
	// working counts requests that are work while they last (embedded.go).
	working atomic.Int32
	// settings are the settings of apps that came from sessions, lent by
	// the person (brine.go): in memory only, by project.
	settings map[string][]string
}

// New makes a server.
func New(st *state.Store, hub *events.Hub, runner *agent.Runner, key []byte, log *slog.Logger) *Server {
	clis := &agent.CLIs{Bin: func(id string) string {
		if runner == nil {
			return ""
		}
		return runner.BinOf(id)
	}}
	if runner != nil {
		clis.CodexEnv = runner.CodexEnv
	}
	return &Server{Store: st, Hub: hub, Runner: runner, CLIs: clis, Key: key, Log: log, live: map[string]*live{}}
}

// UIOrigin is the web UI's origin.
func (s *Server) UIOrigin() string { return "http://127.0.0.1:" + strconv.Itoa(s.Port) }

func (s *Server) cookieValue() string {
	m := hmac.New(sha256.New, s.Key)
	m.Write([]byte("vicent ui cookie v1"))
	return hex.EncodeToString(m.Sum(nil))
}

// SignInToken is what the sign-in link carries.
func (s *Server) SignInToken() string { return hex.EncodeToString(s.Key) }

func (s *Server) routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/folders", s.getFolders)
	mux.HandleFunc("POST /api/folders", s.allowFolder)
	mux.HandleFunc("DELETE /api/folders", s.removeFolder)
	mux.HandleFunc("GET /api/projects", s.listProjects)
	mux.HandleFunc("POST /api/projects", s.newProject)
	mux.HandleFunc("POST /api/projects/import", s.importProject)
	mux.HandleFunc("GET /api/projects/{id}", s.getProject)
	mux.HandleFunc("DELETE /api/projects/{id}", s.deleteProject)
	mux.HandleFunc("PATCH /api/projects/{id}", s.renameProject)
	mux.HandleFunc("GET /api/trash", s.listTrash)
	mux.HandleFunc("POST /api/trash/{id}/restore", s.restoreProject)
	mux.HandleFunc("DELETE /api/trash/{id}", s.deleteForGood)
	mux.HandleFunc("POST /api/projects/{id}/open", s.openProject)
	mux.HandleFunc("POST /api/projects/{id}/trust", s.trustProject)
	mux.HandleFunc("GET /api/projects/{id}/frames", s.listFrames)
	mux.HandleFunc("POST /api/projects/{id}/frames", s.addFrame)
	mux.HandleFunc("PATCH /api/projects/{id}/frames/{fid}", s.updateFrame)
	mux.HandleFunc("DELETE /api/projects/{id}/frames/{fid}", s.removeFrame)
	mux.HandleFunc("GET /api/projects/{id}/screens", s.listScreens)
	mux.HandleFunc("POST /api/projects/{id}/frames/{fid}/health", s.frameHealth)
	mux.HandleFunc("GET /api/projects/{id}/frames/{fid}/still", s.still)
	mux.HandleFunc("POST /api/projects/{id}/repair", s.repairAgain)
	mux.HandleFunc("POST /api/projects/{id}/repair/cancel", s.repairCancel)
	mux.HandleFunc("DELETE /api/projects/{id}/samples", s.samplesRemove)
	mux.HandleFunc("GET /api/projects/{id}/shots", s.shots)
	mux.HandleFunc("GET /api/projects/{id}/export", s.export)
	mux.HandleFunc("GET /api/projects/{id}/tokens", s.listTokens)
	mux.HandleFunc("PATCH /api/projects/{id}/tokens", s.setToken)
	mux.HandleFunc("GET /api/projects/{id}/components", s.listComponents)
	mux.HandleFunc("POST /api/projects/{id}/ask", s.ask)
	mux.HandleFunc("GET /api/projects/{id}/routes", s.appRoutes)
	mux.HandleFunc("POST /api/attach/{scope}", s.addAttachment)
	mux.HandleFunc("GET /api/attach/{scope}/{aid}", s.getAttachment)
	mux.HandleFunc("DELETE /api/attach/{scope}/{aid}", s.removeAttachment)
	mux.HandleFunc("POST /api/projects/{id}/continue", s.continueWith)
	mux.HandleFunc("GET /api/models", s.getModels)
	mux.HandleFunc("GET /api/projects/{id}/references", s.listRefs)
	mux.HandleFunc("POST /api/projects/{id}/references", s.addRef)
	mux.HandleFunc("POST /api/projects/{id}/references/{ref}/refresh", s.refreshRef)
	mux.HandleFunc("DELETE /api/projects/{id}/references/{ref}", s.removeRef)
	mux.HandleFunc("GET /api/projects/{id}/reference-files", s.refFiles)
	mux.HandleFunc("GET /api/projects/{id}/reference-search", s.refSearch)
	mux.HandleFunc("GET /api/projects/{id}/reference-read", s.refRead)
	mux.HandleFunc("POST /api/projects/{id}/reference-use", s.refUse)
	mux.HandleFunc("POST /api/projects/{id}/brand-sheet", s.saveSheet)
	mux.HandleFunc("POST /api/projects/{id}/offer-reference", s.offerRef)
	mux.HandleFunc("PUT /api/projects/{id}/brand", s.useSheet)
	mux.HandleFunc("PUT /api/brands/{bid}", s.editSheet)
	mux.HandleFunc("DELETE /api/brands/{bid}", s.deleteSheet)
	mux.HandleFunc("PUT /api/models", s.setModel)
	mux.HandleFunc("POST /api/projects/{id}/quick", s.quickEdit)
	mux.HandleFunc("POST /api/projects/{id}/figma", s.importFigma)
	mux.HandleFunc("POST /api/projects/{id}/cancel", s.cancel)
	mux.HandleFunc("GET /api/projects/{id}/chat", s.getChat)
	mux.HandleFunc("GET /api/projects/{id}/history", s.history)
	mux.HandleFunc("POST /api/projects/{id}/undo", s.undo)
	mux.HandleFunc("GET /api/events", s.events)
	mux.HandleFunc("GET /api/presets", s.presets)
	mux.HandleFunc("GET /api/status", s.status)
	s.imageRoutes(mux)
	s.videoRoutes(mux)
}

// Control is the control socket's handler: no sign-in (the socket is the
// owner's alone).
func (s *Server) Control() http.Handler {
	mux := http.NewServeMux()
	s.routes(mux)
	mux.HandleFunc("GET /api/sign-in", func(w http.ResponseWriter, r *http.Request) {
		if s.Embed != nil {
			writeErr(w, http.StatusConflict, errors.New("this Vicent runs inside Brine: open it from Brine's Vicent tab, there is no sign-in link"))
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"url": s.UIOrigin() + "/auth#t=" + s.SignInToken()})
	})
	return mux
}

// Web is the web UI's handler.
func (s *Server) Web() http.Handler {
	api := http.NewServeMux()
	s.routes(api)
	if s.Embed != nil {
		return s.webEmbedded(api)
	}
	ui := web.Handler()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.hostOK(r.Host) {
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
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
		if r.Method != http.MethodGet && r.Method != http.MethodHead && !s.sameOrigin(r) {
			writeErr(w, http.StatusForbidden, errors.New("cross-origin request refused"))
			return
		}
		if r.URL.Path == "/api/auth" && r.Method == http.MethodPost {
			s.auth(w, r)
			return
		}
		if !s.signedIn(r) {
			writeErr(w, http.StatusUnauthorized, errors.New("not signed in: open the link from `vicent ui`"))
			return
		}
		if r.URL.Path == "/api/me" {
			writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
			return
		}
		api.ServeHTTP(w, r)
	})
}

// hostOK refuses names other than this computer's (DNS rebinding).
func (s *Server) hostOK(hostport string) bool {
	h, p, err := net.SplitHostPort(hostport)
	return err == nil && p == strconv.Itoa(s.Port) && (h == "127.0.0.1" || h == "localhost")
}

// sameOrigin: a change must come from the UI itself. Cookies are shared by
// every port of a host, so a preview's page could otherwise post with it.
func (s *Server) sameOrigin(r *http.Request) bool {
	o := r.Header.Get("Origin")
	if o == "" {
		return false
	}
	return o == s.UIOrigin() || o == "http://localhost:"+strconv.Itoa(s.Port)
}

func (s *Server) signedIn(r *http.Request) bool {
	c, err := r.Cookie(CookieName)
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(c.Value), []byte(s.cookieValue())) == 1
}

func (s *Server) auth(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Token string `json:"token"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if subtle.ConstantTimeCompare([]byte(in.Token), []byte(s.SignInToken())) != 1 {
		time.Sleep(300 * time.Millisecond)
		writeErr(w, http.StatusUnauthorized, errors.New("this sign-in link is not valid: run `vicent ui` for a new one"))
		return
	}
	http.SetCookie(w, &http.Cookie{Name: CookieName, Value: s.cookieValue(), Path: "/", HttpOnly: true,
		SameSite: http.SameSiteStrictMode, MaxAge: 400 * 24 * 3600})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, http.StatusInternalServerError, errors.New("streaming not supported"))
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	c, done := s.Hub.Subscribe()
	defer done()
	fmt.Fprint(w, ": hello\n\n")
	fl.Flush()
	t := time.NewTicker(25 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case b := <-c:
			fmt.Fprintf(w, "data: %s\n\n", b)
			fl.Flush()
		case <-t.C:
			fmt.Fprint(w, ": ping\n\n")
			fl.Flush()
		}
	}
}

func readJSON(r *http.Request, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20))
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("bad request: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, err error) {
	writeJSON(w, code, map[string]string{"error": err.Error()})
}

// Package web serves the UI's files, built from ui/ into web/ui.
package web

import (
	"embed"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strings"
)

//go:embed all:ui
var files embed.FS

func init() {
	// The UI's own font; Go's table does not know the type.
	_ = mime.AddExtensionType(".woff2", "font/woff2")
}

// Framing says, for one request, which origin the UI's frames come from and
// which page may frame the UI itself.
type Framing func(r *http.Request) (frames, ancestors string)

// Handler serves the UI: a file when there is one, else index.html (the
// UI's own router takes the path). Its frames are previews on this
// computer, and no page may frame it.
func Handler() http.Handler {
	return HandlerFramed(func(*http.Request) (string, string) { return "http://127.0.0.1:*", "'none'" })
}

// HandlerFramed is Handler with the frames' origin and the page that may
// frame the UI decided per request (inside Brine: docs/brine-embed.md).
func HandlerFramed(framing Framing) http.Handler {
	root, _ := fs.Sub(files, "ui")
	fsrv := http.FileServer(http.FS(root))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		frames, ancestors := framing(r)
		h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self' data:; connect-src 'self'; frame-src "+frames+"; frame-ancestors "+ancestors+"; base-uri 'none'; form-action 'self'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		p := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if p != "" {
			if st, err := fs.Stat(root, p); err == nil && !st.IsDir() {
				if strings.HasPrefix(p, "assets/") {
					h.Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				fsrv.ServeHTTP(w, r)
				return
			}
		}
		b, err := fs.ReadFile(root, "index.html")
		if err != nil {
			b, _ = fs.ReadFile(root, "placeholder.html")
		}
		h.Set("Content-Type", "text/html; charset=utf-8")
		h.Set("Cache-Control", "no-store")
		_, _ = w.Write(b)
	})
}

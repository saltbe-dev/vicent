// Package preview shows a design project's dev server inside Vicent's
// canvas, every frame an iframe of it.
//
// The site is the project's own code, but the agent writes it, so it is
// kept apart from Vicent's UI: each project's preview listens on a port of
// its own (its own origin), may be framed only by the UI, never sees the
// UI's cookie, and cannot install a service worker or pin HTTPS on the host.
// Into each page loaded in a frame goes Brine's selector (brine/pick.js), so
// the person can point at an element or drag one; it talks only to the UI.
package preview

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// PickPath serves the selector.
const PickPath = "/__vicent/pick.js"

//go:embed brine/pick.js
var pickJS []byte

const pickTag = `<script src="` + PickPath + `"></script>`

// maxInject is the largest page the selector is put into.
const maxInject = 8 << 20

// Preview is one project's preview origin.
type Preview struct {
	Port int
	// UIOrigin is the only page that may frame it.
	UIOrigin string
	// Cookie is the name of the UI's cookie: removed from every request.
	Cookie string

	upstream atomic.Int64
	srv      *http.Server
	ln       net.Listener
}

// Open listens on 127.0.0.1 (a free port) and serves the preview.
func Open(uiOrigin, cookie string) (*Preview, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	p := &Preview{Port: ln.Addr().(*net.TCPAddr).Port, UIOrigin: uiOrigin, Cookie: cookie, ln: ln}
	p.srv = &http.Server{Handler: p, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = p.srv.Serve(ln) }()
	return p, nil
}

// Origin is the preview's own origin.
func (p *Preview) Origin() string { return "http://127.0.0.1:" + strconv.Itoa(p.Port) }

// SetUpstream points the preview at the dev server's port (0: none).
func (p *Preview) SetUpstream(port int) { p.upstream.Store(int64(port)) }

// Close stops serving.
func (p *Preview) Close() error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return p.srv.Shutdown(ctx)
}

func (p *Preview) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	host, port, err := net.SplitHostPort(r.Host)
	if err != nil || port != strconv.Itoa(p.Port) || (host != "127.0.0.1" && host != "localhost") {
		http.Error(w, "forbidden host", http.StatusForbidden) // DNS rebinding
		return
	}
	if r.URL.Path == PickPath {
		servePick(w, r)
		return
	}
	if r.Header.Get("Service-Worker") != "" {
		http.Error(w, "service workers are not allowed in Vicent's preview", http.StatusForbidden)
		return
	}
	up := int(p.upstream.Load())
	if up == 0 {
		p.notRunning(w)
		return
	}
	p.proxy(up).ServeHTTP(w, r)
}

func servePick(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/javascript; charset=utf-8")
	h.Set("Cache-Control", "no-cache")
	h.Set("X-Content-Type-Options", "nosniff")
	if r.Method == http.MethodGet {
		_, _ = w.Write(pickJS)
	}
}

// notRunning is the page a frame shows until the dev server answers; it
// tries again by itself.
func (p *Preview) notRunning(w http.ResponseWriter) {
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors "+p.UIOrigin)
	w.WriteHeader(http.StatusServiceUnavailable)
	fmt.Fprint(w, `<!doctype html><meta charset="utf-8"><meta http-equiv="refresh" content="2">`+
		`<body style="font:14px system-ui;color:#71717a;display:grid;place-items:center;height:100vh;margin:0">`+
		`Starting the project…</body>`)
}

// transport passes Accept-Encoding as the browser sent it (none for a
// framed page, so the selector can go in).
var transport = &http.Transport{
	Proxy:                 nil,
	DisableCompression:    true,
	MaxIdleConnsPerHost:   16,
	IdleConnTimeout:       30 * time.Second,
	ResponseHeaderTimeout: 2 * time.Minute, // a first page can compile for a while
}

func (p *Preview) proxy(up int) http.Handler {
	local := "localhost:" + strconv.Itoa(up)
	own := p.Origin()
	return &httputil.ReverseProxy{
		Transport:     transport,
		FlushInterval: -1, // HMR and streams pass at once
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.Out.URL.Scheme, pr.Out.URL.Host, pr.Out.Host = "http", local, local
			if pr.In.Header.Get("Origin") != "" {
				pr.Out.Header.Set("Origin", "http://"+local)
			}
			if ref := pr.In.Header.Get("Referer"); ref != "" {
				if rest, ok := strings.CutPrefix(ref, own); ok && (rest == "" || rest[0] == '/') {
					pr.Out.Header.Set("Referer", "http://"+local+rest)
				} else {
					pr.Out.Header.Del("Referer")
				}
			}
			dropCookie(pr.Out.Header, p.Cookie)
			if frameNavigation(pr.In) {
				pr.Out.Header.Del("Accept-Encoding") // a plain body, so the selector can go in
			}
		},
		ModifyResponse: func(resp *http.Response) error {
			p.modify(resp, up)
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			if errors.Is(err, context.Canceled) {
				return
			}
			p.notRunning(w)
		},
	}
}

// dropCookie removes the UI's cookie: cookies are shared by every port of a
// host, and the site must never see it.
func dropCookie(h http.Header, name string) {
	vals := h.Values("Cookie")
	if len(vals) == 0 {
		return
	}
	var keep []string
	for _, v := range vals {
		for _, part := range strings.Split(v, ";") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			k, _, _ := strings.Cut(part, "=")
			if strings.TrimSpace(k) == name {
				continue
			}
			keep = append(keep, part)
		}
	}
	h.Del("Cookie")
	if len(keep) > 0 {
		h.Set("Cookie", strings.Join(keep, "; "))
	}
}

func (p *Preview) modify(resp *http.Response, up int) {
	h := resp.Header
	if loc := h.Get("Location"); loc != "" {
		h.Set("Location", rewriteLocation(loc, up))
	}
	for _, k := range []string{"Clear-Site-Data", "Strict-Transport-Security", "Alt-Svc", "Service-Worker-Allowed", "X-Frame-Options"} {
		h.Del(k)
	}
	// The site may not set the UI's cookie either.
	if sc := h.Values("Set-Cookie"); len(sc) > 0 {
		h.Del("Set-Cookie")
		for _, c := range sc {
			k, _, _ := strings.Cut(c, "=")
			if strings.TrimSpace(k) != p.Cookie {
				h.Add("Set-Cookie", c)
			}
		}
	}
	// Only Vicent's UI may frame it: its own frame-ancestors go, ours comes.
	csp := h.Values("Content-Security-Policy")
	h.Del("Content-Security-Policy")
	for _, v := range csp {
		if v = withoutFrameAncestors(v); v != "" {
			h.Add("Content-Security-Policy", v)
		}
	}
	h.Add("Content-Security-Policy", "frame-ancestors "+p.UIOrigin)
	injectPick(resp)
}

func withoutFrameAncestors(csp string) string {
	var keep []string
	for _, d := range strings.Split(csp, ";") {
		d = strings.TrimSpace(d)
		f := strings.Fields(d)
		if len(f) == 0 || strings.EqualFold(f[0], "frame-ancestors") {
			continue
		}
		keep = append(keep, d)
	}
	return strings.Join(keep, "; ")
}

// rewriteLocation turns a redirect to the dev server's own address into a path.
func rewriteLocation(loc string, up int) string {
	u, err := url.Parse(loc)
	if err != nil || u.Host == "" {
		return loc
	}
	switch strings.ToLower(u.Hostname()) {
	case "localhost", "127.0.0.1", "::1":
	default:
		return loc
	}
	if u.Port() != strconv.Itoa(up) {
		return loc
	}
	out := u.EscapedPath()
	if out == "" {
		out = "/"
	}
	if u.RawQuery != "" {
		out += "?" + u.RawQuery
	}
	if u.Fragment != "" {
		out += "#" + u.EscapedFragment()
	}
	return out
}

// frameNavigation is a page loaded in one of the canvas' frames.
func frameNavigation(r *http.Request) bool {
	return r.Method == http.MethodGet && r.Header.Get("Sec-Fetch-Dest") == "iframe"
}

// injectPick puts the selector's tag into an HTML page loaded in a frame.
func injectPick(resp *http.Response) {
	if !frameNavigation(resp.Request) || resp.StatusCode != http.StatusOK || resp.Body == nil {
		return
	}
	if ce := resp.Header.Get("Content-Encoding"); ce != "" && ce != "identity" {
		return
	}
	mt, _, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if err != nil || mt != "text/html" {
		return
	}
	orig := resp.Body
	body, err := io.ReadAll(io.LimitReader(orig, maxInject+1))
	if err != nil || len(body) > maxInject {
		// Too large (or broken): passed on as it came, without the selector.
		resp.Body = struct {
			io.Reader
			io.Closer
		}{io.MultiReader(bytes.NewReader(body), orig), orig}
		return
	}
	orig.Close()
	out := Inject(body)
	resp.Body = io.NopCloser(bytes.NewReader(out))
	resp.ContentLength = int64(len(out))
	resp.Header.Set("Content-Length", strconv.Itoa(len(out)))
	resp.Header.Del("ETag")
	resp.Header.Del("Last-Modified")
}

// Inject puts the selector's tag right after <head> (else <html>, else at
// the start), so it runs before the page's own scripts.
func Inject(page []byte) []byte {
	lower := bytes.ToLower(page)
	at := 0
	for _, tag := range []string{"<head", "<html"} {
		if i := indexTag(lower, tag); i >= 0 {
			if j := bytes.IndexByte(lower[i:], '>'); j >= 0 {
				at = i + j + 1
				break
			}
		}
	}
	out := make([]byte, 0, len(page)+len(pickTag))
	out = append(out, page[:at]...)
	out = append(out, pickTag...)
	return append(out, page[at:]...)
}

// indexTag finds "<head" as a tag, not "<header".
func indexTag(b []byte, tag string) int {
	off := 0
	for {
		i := bytes.Index(b[off:], []byte(tag))
		if i < 0 {
			return -1
		}
		i += off
		if n := i + len(tag); n < len(b) && (b[n] == '>' || b[n] == ' ' || b[n] == '\t' || b[n] == '\n' || b[n] == '\r' || b[n] == '/') {
			return i
		}
		off = i + len(tag)
	}
}

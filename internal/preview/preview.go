// Package preview shows a design project's dev server inside Vicent's
// canvas, every frame an iframe of it.
//
// The site is the project's own code, but the agent writes it, so it is
// kept apart from Vicent's UI: each project's preview listens on a port of
// its own (its own origin), may be framed only by the UI, never sees the
// UI's cookie, and cannot install a service worker or pin HTTPS on the host.
// Into each page loaded in a frame goes Vicent's selector (pick.js), so the
// person can point at an element or drag one; it talks only to the UI.
//
// Inside Brine (docs/brine-embed.md) there is one preview for whichever
// project is open, on a fixed port behind Brine's proxy: see shared.go.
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
	"sync"
	"sync/atomic"
	"time"

	"github.com/saltbe-dev/vicent/internal/embed"
	"github.com/saltbe-dev/vicent/internal/sample"
)

// PickPath serves the selector.
const PickPath = "/__vicent/pick.js"

//go:embed pick.js
var pickJS []byte

// WatchPath serves the watch: what tells Vicent that a screen did not come
// up as a screen.
const WatchPath = "/__vicent/watch.js"

//go:embed watch.js
var watchJS []byte

// The watch goes first: it must see the page's own first requests.
const pickTag = `<script src="` + WatchPath + `"></script><script src="` + PickPath + `"></script>`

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
	// stand is what stands in for what the app cannot get here (SetStand).
	stand atomic.Pointer[sample.Layer]
	srv   *http.Server
	ln    net.Listener

	// The embedded mode's one preview (shared.go).
	shared  bool
	mu      sync.Mutex
	project string
	epoch   string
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

// SetStand gives the preview a project's sample layer (nil: none): an
// answer for a request the app failed, a cookie of a sample user. It is
// applied here, where requests pass, and is in no file of the project. The
// layer given is not changed afterwards: a new one takes its place.
func (p *Preview) SetStand(l *sample.Layer) { p.stand.Store(l) }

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
		serveScript(w, r, pickJS)
		return
	}
	if r.URL.Path == WatchPath {
		serveScript(w, r, watchJS)
		return
	}
	if p.shared && r.URL.Path == GuardPath {
		p.serveGuard(w, r)
		return
	}
	if r.Header.Get("Service-Worker") != "" {
		http.Error(w, "service workers are not allowed in Vicent's preview", http.StatusForbidden)
		return
	}
	v := p.visit(r)
	r = r.WithContext(context.WithValue(r.Context(), visitKey{}, v))
	up := int(p.upstream.Load())
	if up == 0 {
		p.notRunning(w, v)
		return
	}
	p.proxy(up).ServeHTTP(w, r)
}

// visit is what the preview decided about one request before passing it on.
type visit struct {
	// ancestors is who may frame the answer.
	ancestors string
	// guard: the page gets the script that empties the storage a project
	// before this one left (shared.go).
	guard bool
	// stale: the request's cookies are from a project before this one.
	// None of them goes on, and a page's answer takes them back.
	stale bool
	names []string
	epoch string
}

type visitKey struct{}

func visitOf(r *http.Request) visit {
	v, _ := r.Context().Value(visitKey{}).(visit)
	return v
}

func (p *Preview) visit(r *http.Request) visit {
	if !p.shared {
		return visit{ancestors: p.UIOrigin}
	}
	return p.sharedVisit(r)
}

func serveScript(w http.ResponseWriter, r *http.Request, js []byte) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/javascript; charset=utf-8")
	h.Set("Cache-Control", "no-cache")
	h.Set("X-Content-Type-Options", "nosniff")
	if r.Method == http.MethodGet {
		_, _ = w.Write(js)
	}
}

// notRunning is the page a frame shows until the dev server answers; it
// tries again by itself.
func (p *Preview) notRunning(w http.ResponseWriter, v visit) {
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors "+v.ancestors)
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
			if l := p.stand.Load(); l != nil {
				for _, c := range l.Cookies {
					if _, err := pr.In.Cookie(c.Name); err != nil {
						pr.Out.AddCookie(&http.Cookie{Name: c.Name, Value: c.Value})
					}
				}
			}
			// The proxy's headers are for Vicent, not for the project's code.
			embed.StripHeaders(pr.Out.Header)
			v := visitOf(pr.In)
			if p.shared {
				if v.stale {
					pr.Out.Header.Del("Cookie")
				} else {
					dropCookie(pr.Out.Header, EpochCookie)
				}
			}
			if frameNavigation(pr.In) || (v.guard && navigation(pr.In)) {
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
			p.notRunning(w, visitOf(r))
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
	// A request for data that the app failed here gets its sample, when
	// there is one: never a page, never a request that worked.
	if l := p.stand.Load(); l != nil && sample.Failed(resp.StatusCode) && !navigation(resp.Request) {
		if a, ok := sample.Match(l.Answers, resp.Request.Method, resp.Request.URL.Path); ok {
			resp.Body.Close()
			body := a.Body
			if resp.Request.Method == http.MethodHead {
				body = ""
			}
			resp.Body = io.NopCloser(strings.NewReader(body))
			resp.StatusCode, resp.Status = a.Status, strconv.Itoa(a.Status)+" "+http.StatusText(a.Status)
			resp.ContentLength = int64(len(a.Body))
			for _, k := range []string{"Content-Encoding", "Transfer-Encoding", "Etag", "Last-Modified", "Www-Authenticate", "Set-Cookie", "Location"} {
				h.Del(k)
			}
			h.Set("Content-Type", a.Type)
			h.Set("Content-Length", strconv.Itoa(len(a.Body)))
			h.Set("Cache-Control", "no-store")
			h.Set(sample.Header, "1")
		}
	}
	if loc := h.Get("Location"); loc != "" {
		h.Set("Location", rewriteLocation(loc, up))
	}
	for _, k := range []string{"Clear-Site-Data", "Strict-Transport-Security", "Alt-Svc", "Service-Worker-Allowed", "X-Frame-Options"} {
		h.Del(k)
	}
	// The site may not set the UI's cookie either (nor the preview's own).
	if sc := h.Values("Set-Cookie"); len(sc) > 0 {
		h.Del("Set-Cookie")
		for _, c := range sc {
			k, _, _ := strings.Cut(c, "=")
			if k = strings.TrimSpace(k); k != p.Cookie && k != EpochCookie {
				h.Add("Set-Cookie", c)
			}
		}
	}
	v := visitOf(resp.Request)
	if p.shared {
		p.sharedAnswer(resp, v)
	}
	// Only Vicent's UI may frame it: its own frame-ancestors go, ours comes.
	csp := h.Values("Content-Security-Policy")
	h.Del("Content-Security-Policy")
	for _, v := range csp {
		if v = withoutFrameAncestors(v); v != "" {
			h.Add("Content-Security-Policy", v)
		}
	}
	h.Add("Content-Security-Policy", "frame-ancestors "+v.ancestors)
	injectPick(resp, v)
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

// navigation is a page loaded in a frame or in a tab.
func navigation(r *http.Request) bool {
	if r.Method != http.MethodGet {
		return false
	}
	d := r.Header.Get("Sec-Fetch-Dest")
	return d == "iframe" || d == "document" || r.Header.Get("Sec-Fetch-Mode") == "navigate"
}

// injectPick puts the selector's tag into an HTML page loaded in a frame
// (and, in the shared preview, the storage guard's into every page).
func injectPick(resp *http.Response, v visit) {
	tags := ""
	if v.guard && navigation(resp.Request) {
		tags = guardTag
	}
	if frameNavigation(resp.Request) {
		tags += pickTag
	}
	if tags == "" || resp.StatusCode != http.StatusOK || resp.Body == nil {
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
	out := inject(body, tags)
	resp.Body = io.NopCloser(bytes.NewReader(out))
	resp.ContentLength = int64(len(out))
	resp.Header.Set("Content-Length", strconv.Itoa(len(out)))
	resp.Header.Del("ETag")
	resp.Header.Del("Last-Modified")
}

// Inject puts the selector's tag right after <head> (else <html>, else at
// the start), so it runs before the page's own scripts.
func Inject(page []byte) []byte { return inject(page, pickTag) }

func inject(page []byte, tags string) []byte {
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
	out := make([]byte, 0, len(page)+len(tags))
	out = append(out, page[:at]...)
	out = append(out, tags...)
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

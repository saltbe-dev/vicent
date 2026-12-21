package preview

import (
	"crypto/rand"
	"encoding/hex"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/saltbe-dev/vicent/internal/embed"
)

// Inside Brine there is one preview, on a fixed port behind Brine's proxy,
// for whichever project is open: opening another project gives the port to
// that one. Every project is then served from the same origin, and a
// browser keeps storage by origin, so the preview itself keeps one
// project's code from finding what the project before it left there:
//
//   - Each time the port changes hands it takes a new epoch. A page loaded
//     through the proxy first runs the guard (GuardPath), which compares
//     the epoch with the one written in the origin's localStorage. When
//     they differ it stops the page before any of its code runs, empties
//     localStorage, sessionStorage, IndexedDB and the caches, writes the
//     epoch and loads the page again.
//   - Cookies go on to the dev server only from a browser that holds the
//     epoch's cookie. A page's answer to one that does not takes back the
//     cookies it sent and gives it the epoch's cookie.
//
// Service workers are refused in every preview, so none outlives a project.

const (
	// GuardPath serves the storage guard.
	GuardPath = "/__vicent/guard.js"
	// EpochCookie marks a browser as holding the cookies of the project
	// that has the port now.
	EpochCookie = "__vicent_epoch"

	guardTag = `<script src="` + GuardPath + `"></script>`
)

// OpenShared listens on addr (127.0.0.1:7634) and serves no project yet.
func OpenShared(addr, cookie string) (*Preview, error) {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	p := &Preview{Port: ln.Addr().(*net.TCPAddr).Port, Cookie: cookie, ln: ln, shared: true}
	p.newEpoch("")
	p.srv = &http.Server{Handler: p, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = p.srv.Serve(ln) }()
	return p, nil
}

// Shared reports whether this is the embedded mode's one preview.
func (p *Preview) Shared() bool { return p.shared }

// SetProject gives the port to a project ("" for none). Nothing is served
// until SetUpstream points at its dev server.
func (p *Preview) SetProject(id string) {
	p.mu.Lock()
	same := p.project == id
	p.mu.Unlock()
	if same {
		return
	}
	p.upstream.Store(0)
	p.newEpoch(id)
}

// Project is the project that has the port ("" for none).
func (p *Preview) Project() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.project
}

func (p *Preview) newEpoch(id string) {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	p.mu.Lock()
	p.project, p.epoch = id, hex.EncodeToString(b)
	p.mu.Unlock()
}

func (p *Preview) currentEpoch() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.epoch
}

// sharedVisit decides about a request to the shared preview. Only the UI's
// origin the proxy names may frame the answer; a request that did not come
// through the proxy (Vicent's own browser, taking a picture) is framed by
// no one and gets no guard: it has no storage to keep.
func (p *Preview) sharedVisit(r *http.Request) visit {
	v := visit{ancestors: "'none'", epoch: p.currentEpoch(), stale: true}
	if ui, ok := embed.Origin(r.Header.Get(embed.HeaderUIOrigin)); ok {
		v.ancestors = ui
		// A frame is inside Vicent's UI, which is inside Brine's page, and
		// a browser asks every page around a frame: both are named.
		if parent, ok := embed.Origin(r.Header.Get(embed.HeaderParentOrigin)); ok && parent != ui {
			v.ancestors += " " + parent
		}
		v.guard = true
	}
	for _, c := range r.Cookies() {
		if c.Name == EpochCookie {
			if c.Value == v.epoch {
				v.stale = false
			}
			continue
		}
		if c.Name != p.Cookie {
			v.names = append(v.names, c.Name)
		}
	}
	return v
}

// sharedAnswer finishes an answer of the shared preview: a page loaded by
// a browser that does not hold this epoch's cookie takes back the cookies
// it sent and gets the cookie.
func (p *Preview) sharedAnswer(resp *http.Response, v visit) {
	h := resp.Header
	if !v.guard || !v.stale || !navigation(resp.Request) {
		return
	}
	for _, n := range v.names {
		if !cookieName(n) {
			continue
		}
		h.Add("Set-Cookie", n+"=; Path=/; Max-Age=0")
	}
	h.Add("Set-Cookie", EpochCookie+"="+v.epoch+"; Path=/; HttpOnly; SameSite=Lax")
	h.Set("Cache-Control", "no-store")
}

// cookieName reports whether n can be written into a Set-Cookie header.
func cookieName(n string) bool {
	if n == "" || len(n) > 200 {
		return false
	}
	return !strings.ContainsAny(n, " \t\r\n;,=\"")
}

// serveGuard is the script that runs first in every page loaded through
// the proxy: see the top of this file.
func (p *Preview) serveGuard(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/javascript; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	if r.Method == http.MethodGet {
		_, _ = w.Write([]byte(Guard(p.currentEpoch())))
	}
}

// Guard is the guard's script for an epoch.
func Guard(epoch string) string {
	return "(function(){var E=" + strconv.Quote(epoch) + `,K="__vicent_epoch";
var me=document.currentScript;if(me&&me.parentNode)me.parentNode.removeChild(me);
try{if(localStorage.getItem(K)===E)return;}catch(e){return;}
// Another project had this origin: nothing of this page runs until what it left is gone.
try{window.stop();}catch(e){}
var over=false;
function done(){if(over)return;over=true;
try{localStorage.setItem(K,E);if(localStorage.getItem(K)!==E)return;}catch(e){return;}
location.reload();}
try{localStorage.clear();}catch(e){}
try{sessionStorage.clear();}catch(e){}
var jobs=[];
try{if(window.indexedDB&&indexedDB.databases)jobs.push(indexedDB.databases().then(function(l){return Promise.all(l.map(function(d){return new Promise(function(r){var q=indexedDB.deleteDatabase(d.name);q.onsuccess=q.onerror=q.onblocked=function(){r();};});}));}));}catch(e){}
try{if(window.caches)jobs.push(caches.keys().then(function(k){return Promise.all(k.map(function(n){return caches.delete(n);}));}));}catch(e){}
Promise.all(jobs).then(done,done);setTimeout(done,3000);
})();
`
}

package preview

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
)

const uiOrigin = "https://box.example.ts.net:5001"

// shared starts the embedded mode's preview over a site that says which
// project it is and what the request brought.
func shared(t *testing.T) (*Preview, func(name string) int, func(path string, hdr map[string]string) *http.Response) {
	t.Helper()
	site := func(name string) int {
		up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var seen []string
			for k := range r.Header {
				if strings.HasPrefix(strings.ToLower(k), "x-vicent-") {
					seen = append(seen, k)
				}
			}
			w.Header().Set("Content-Type", "text/html")
			w.Header().Add("Set-Cookie", "session="+name+"; Path=/; HttpOnly")
			w.Header().Add("Set-Cookie", EpochCookie+"=forged; Path=/")
			w.Header().Set("Content-Security-Policy", "frame-ancestors *")
			fmt.Fprintf(w, "<html><head></head><body>%s cookie=%q headers=%v</body></html>", name, r.Header.Get("Cookie"), seen)
		}))
		t.Cleanup(up.Close)
		u, _ := url.Parse(up.URL)
		port, _ := strconv.Atoi(u.Port())
		return port
	}
	p, err := OpenShared("127.0.0.1:0", "vicent_ui")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { p.Close() })
	do := func(path string, hdr map[string]string) *http.Response {
		req, _ := http.NewRequest("GET", p.Origin()+path, nil)
		for k, v := range hdr {
			req.Header.Set(k, v)
		}
		resp, err := http.DefaultTransport.RoundTrip(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}
	return p, site, do
}

func body(resp *http.Response) string {
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	return string(b)
}

func cookies(resp *http.Response) map[string]*http.Cookie {
	out := map[string]*http.Cookie{}
	for _, c := range resp.Cookies() {
		out[c.Name] = c
	}
	return out
}

// Through Brine's proxy: only the UI's origin it names may frame a page, and
// nothing of the contract's headers reaches the project's code, whatever
// the browser forged.
func TestSharedFramingAndHeaders(t *testing.T) {
	p, site, do := shared(t)
	p.SetProject("a")
	p.SetUpstream(site("A"))
	frame := map[string]string{"Sec-Fetch-Dest": "iframe", embed_ui: uiOrigin, "X-Vicent-Embed": "the-secret", "X-Vicent-Parent-Origin": "https://box.example.ts.net", "x-vicent-made-up": "1"}
	resp := do("/", frame)
	b := body(resp)
	// The UI and Brine's page around it: a browser checks every page a frame is in.
	if csp := strings.Join(resp.Header.Values("Content-Security-Policy"), " | "); csp != "frame-ancestors "+uiOrigin+" https://box.example.ts.net" {
		t.Errorf("CSP: %q", csp)
	}
	// Without Brine's origin, or with one that is none, only the UI is named.
	for _, parent := range []string{"", "*", "https://evil.example https://other.example", "https://evil.example; frame-ancestors *"} {
		resp := do("/", map[string]string{"Sec-Fetch-Dest": "iframe", embed_ui: uiOrigin, "X-Vicent-Parent-Origin": parent})
		body(resp)
		if csp := strings.Join(resp.Header.Values("Content-Security-Policy"), " | "); csp != "frame-ancestors "+uiOrigin {
			t.Errorf("parent %q: CSP %q", parent, csp)
		}
	}
	if !strings.Contains(b, "headers=[]") {
		t.Errorf("the project's server saw the proxy's headers: %s", b)
	}
	if strings.Contains(b, "the-secret") {
		t.Error("the secret reached the project's server")
	}
	if !strings.Contains(b, guardTag+pickTag) {
		t.Errorf("no guard and selector in the page: %s", b)
	}
	// A header that is no origin names no one: nobody may frame the page.
	for _, bad := range []string{"", "*", "https://evil.example; script-src *", "null"} {
		resp := do("/", map[string]string{"Sec-Fetch-Dest": "iframe", embed_ui: bad})
		body(resp)
		if csp := strings.Join(resp.Header.Values("Content-Security-Policy"), " | "); csp != "frame-ancestors 'none'" {
			t.Errorf("UI origin %q: CSP %q", bad, csp)
		}
	}
	// The API is not on this port, with or without the secret.
	resp = do("/api/projects", map[string]string{"X-Vicent-Embed": "the-secret", embed_ui: uiOrigin})
	if b := body(resp); !strings.Contains(b, "A cookie=") {
		t.Errorf("/api on the frames' port did not go to the project: %s", b)
	}
	// Wrong host (DNS rebinding).
	req, _ := http.NewRequest("GET", p.Origin()+"/", nil)
	req.Host = "evil.example"
	r2, err := http.DefaultTransport.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	if r2.StatusCode != http.StatusForbidden {
		t.Errorf("foreign host: %d", r2.StatusCode)
	}
	r2.Body.Close()
}

const embed_ui = "X-Vicent-UI-Origin"

// One project's code does not get what the project before it left in the
// browser: its cookies do not go on, and the page starts with the guard
// of a new epoch.
func TestSharedSwitchKeepsProjectsApart(t *testing.T) {
	p, site, do := shared(t)
	nav := map[string]string{"Sec-Fetch-Dest": "iframe", "Sec-Fetch-Mode": "navigate", embed_ui: uiOrigin}
	with := func(c string) map[string]string {
		m := map[string]string{"Cookie": c}
		for k, v := range nav {
			m[k] = v
		}
		return m
	}
	p.SetProject("a")
	p.SetUpstream(site("A"))
	epochA := p.currentEpoch()
	resp := do("/", nav)
	body(resp)
	ck := cookies(resp)
	if ck[EpochCookie] == nil || ck[EpochCookie].Value != epochA || !ck[EpochCookie].HttpOnly {
		t.Fatalf("no epoch cookie for the first page: %+v", resp.Header.Values("Set-Cookie"))
	}
	if ck["session"] == nil || ck["session"].Value != "A" {
		t.Errorf("the project's own cookie was not set: %v", resp.Header.Values("Set-Cookie"))
	}
	// With the epoch's cookie, the project's cookies go on (and ours do not).
	jarA := EpochCookie + "=" + epochA + "; session=A; vicent_ui=x"
	if b := body(do("/", with(jarA))); !strings.Contains(b, `cookie="session=A"`) {
		t.Errorf("same project: %s", b)
	}
	guardA := body(do(GuardPath, nil))
	if !strings.Contains(guardA, strconv.Quote(epochA)) || !strings.Contains(guardA, "localStorage.clear()") || !strings.Contains(guardA, "window.stop()") {
		t.Errorf("guard: %s", guardA)
	}

	// Another project takes the port.
	p.SetProject("b")
	if b := body(do("/", with(jarA))); !strings.Contains(b, "Starting the project") {
		t.Errorf("the old project still answers after the switch: %s", b)
	}
	p.SetUpstream(site("B"))
	epochB := p.currentEpoch()
	if epochB == epochA {
		t.Fatal("the epoch did not change")
	}
	resp = do("/", with(jarA))
	b := body(resp)
	if !strings.Contains(b, `B cookie=""`) {
		t.Errorf("project B got project A's cookies: %s", b)
	}
	ck = cookies(resp)
	var tookBack bool
	for _, sc := range resp.Header.Values("Set-Cookie") {
		if strings.HasPrefix(sc, "session=;") && strings.Contains(sc, "Max-Age=0") {
			tookBack = true
		}
		if strings.Contains(sc, "forged") {
			t.Errorf("the project set the epoch's cookie: %s", sc)
		}
	}
	if !tookBack {
		t.Errorf("A's cookie was not taken back: %v", resp.Header.Values("Set-Cookie"))
	}
	if ck[EpochCookie] == nil || ck[EpochCookie].Value != epochB {
		t.Errorf("no new epoch cookie: %v", resp.Header.Values("Set-Cookie"))
	}
	// A request that is no page (a script, a fetch) with the old cookies: nothing goes on either.
	if b := body(do("/x.js", map[string]string{"Cookie": jarA, embed_ui: uiOrigin})); !strings.Contains(b, `cookie=""`) {
		t.Errorf("a fetch carried the old cookies: %s", b)
	}
	if g := body(do(GuardPath, nil)); !strings.Contains(g, strconv.Quote(epochB)) {
		t.Error("the guard still has the old epoch")
	}
	// Opening the same project again changes nothing.
	p.SetProject("b")
	if p.currentEpoch() != epochB {
		t.Error("the same project took a new epoch")
	}
	// Not through the proxy (Vicent's own browser): no guard, framed by no one.
	resp = do("/", map[string]string{"Sec-Fetch-Dest": "document"})
	if b := body(resp); strings.Contains(b, GuardPath) {
		t.Errorf("a guard for Vicent's own browser: %s", b)
	}
	if csp := strings.Join(resp.Header.Values("Content-Security-Policy"), "|"); csp != "frame-ancestors 'none'" {
		t.Errorf("CSP: %s", csp)
	}
}

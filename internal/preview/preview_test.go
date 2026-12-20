package preview

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
)

// The selector is Vicent's own, and speaks under Vicent's name.
func TestPick(t *testing.T) {
	js := string(pickJS)
	for _, want := range []string{"vicentPick", "__vicentPick", `createElement("vicent-pick")`} {
		if !strings.Contains(js, want) {
			t.Errorf("pick.js has no %s", want)
		}
	}
	if strings.Contains(js, "brinePick") {
		t.Error("pick.js still speaks as Brine's selector")
	}
}

func TestInject(t *testing.T) {
	cases := map[string]string{
		`<!doctype html><html><head><title>x</title></head><body></body></html>`: `<!doctype html><html><head>` + pickTag + `<title>x</title>`,
		`<HTML lang="en"><HEAD data-x="1"><meta charset=utf-8>`:                  `<HEAD data-x="1">` + pickTag + `<meta`,
		`<html><header>no head</header></html>`:                                  `<html>` + pickTag + `<header>`,
		`<p>fragment</p>`:                                                        pickTag + `<p>fragment</p>`,
	}
	for in, want := range cases {
		if got := string(Inject([]byte(in))); !strings.Contains(got, want) {
			t.Errorf("Inject(%q) = %q, want it to contain %q", in, got, want)
		}
	}
}

func setup(t *testing.T, site http.HandlerFunc) (*Preview, func(method, path string, hdr map[string]string) *http.Response) {
	t.Helper()
	up := httptest.NewServer(site)
	t.Cleanup(up.Close)
	u, _ := url.Parse(up.URL)
	port, _ := strconv.Atoi(u.Port())
	p, err := Open("http://127.0.0.1:7633", "vicent_ui")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { p.Close() })
	p.SetUpstream(port)
	do := func(method, path string, hdr map[string]string) *http.Response {
		req, _ := http.NewRequest(method, p.Origin()+path, nil)
		for k, v := range hdr {
			if k == "Host" {
				req.Host = v
				continue
			}
			req.Header.Set(k, v)
		}
		resp, err := http.DefaultTransport.RoundTrip(req)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { resp.Body.Close() })
		return resp
	}
	return p, do
}

func TestProxy(t *testing.T) {
	var seen *http.Request
	_, do := setup(t, func(w http.ResponseWriter, r *http.Request) {
		seen = r
		h := w.Header()
		switch r.URL.Path {
		case "/redirect":
			http.Redirect(w, r, "http://localhost:"+strings.Split(r.Host, ":")[1]+"/frames/home?a=1", http.StatusFound)
			return
		case "/data.json":
			h.Set("Content-Type", "application/json")
			io.WriteString(w, `{"html":"<head>"}`)
			return
		}
		h.Set("Content-Type", "text/html")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'")
		h.Set("Strict-Transport-Security", "max-age=1")
		h.Add("Set-Cookie", "vicent_ui=stolen; Path=/")
		h.Add("Set-Cookie", "site=1; Path=/")
		io.WriteString(w, "<html><head></head><body>hi</body></html>")
	})
	frame := map[string]string{"Sec-Fetch-Dest": "iframe", "Cookie": "vicent_ui=secret; site=1", "Accept-Encoding": "gzip"}
	resp := do("GET", "/frames/home", frame)
	body, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(body), pickTag) {
		t.Errorf("no selector in a framed page: %s", body)
	}
	if seen.Host != "localhost:"+strings.Split(seen.Host, ":")[1] {
		t.Errorf("Host not rewritten: %s", seen.Host)
	}
	if c := seen.Header.Get("Cookie"); strings.Contains(c, "vicent_ui") || !strings.Contains(c, "site=1") {
		t.Errorf("cookies reaching the site: %q", c)
	}
	if seen.Header.Get("Accept-Encoding") != "" {
		t.Error("a framed page must come uncompressed")
	}
	h := resp.Header
	if h.Get("X-Frame-Options") != "" || h.Get("Strict-Transport-Security") != "" {
		t.Error("framing or HSTS headers passed")
	}
	csp := strings.Join(h.Values("Content-Security-Policy"), " | ")
	if strings.Contains(csp, "'none'") || !strings.Contains(csp, "frame-ancestors http://127.0.0.1:7633") || !strings.Contains(csp, "default-src 'self'") {
		t.Errorf("CSP: %s", csp)
	}
	for _, c := range h.Values("Set-Cookie") {
		if strings.HasPrefix(c, "vicent_ui=") {
			t.Error("the site set the UI's cookie")
		}
	}
	// Not in a frame: no selector.
	resp = do("GET", "/frames/home", nil)
	if b, _ := io.ReadAll(resp.Body); strings.Contains(string(b), pickTag) {
		t.Error("selector in a page outside a frame")
	}
	// Not HTML: untouched.
	resp = do("GET", "/data.json", frame)
	if b, _ := io.ReadAll(resp.Body); string(b) != `{"html":"<head>"}` {
		t.Errorf("JSON changed: %s", b)
	}
	resp = do("GET", "/redirect", nil)
	if loc := resp.Header.Get("Location"); loc != "/frames/home?a=1" {
		t.Errorf("redirect: %s", loc)
	}
}

func TestRefusals(t *testing.T) {
	p, do := setup(t, func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ok") })
	if r := do("GET", "/", map[string]string{"Host": "evil.example:" + strconv.Itoa(p.Port)}); r.StatusCode != 403 {
		t.Errorf("foreign host: %d", r.StatusCode)
	}
	if r := do("GET", "/sw.js", map[string]string{"Service-Worker": "script"}); r.StatusCode != 403 {
		t.Errorf("service worker: %d", r.StatusCode)
	}
	r := do("GET", PickPath, nil)
	if b, _ := io.ReadAll(r.Body); r.StatusCode != 200 || !strings.Contains(string(b), "vicentPick") {
		t.Errorf("pick.js: %d", r.StatusCode)
	}
	p.SetUpstream(0)
	if r := do("GET", "/", nil); r.StatusCode != 503 {
		t.Errorf("no dev server: %d", r.StatusCode)
	}
}

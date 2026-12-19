package shot

import (
	"bytes"
	"context"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestAllowedAndPageURL(t *testing.T) {
	o := "http://127.0.0.1:41000"
	for u, want := range map[string]bool{
		o:                                  true,
		o + "/frames/home":                 true,
		o + "/@vite/client":                true,
		"data:image/png;base64,AAAA":       true,
		"http://127.0.0.1:41000.evil.com/": false,
		"http://127.0.0.1:7633/api/me":     false,
		"http://localhost:41000/":          false,
		"https://example.com/":             false,
		"file:///etc/passwd":               false,
	} {
		if Allowed(o, u) != want {
			t.Errorf("Allowed(%q) = %v", u, !want)
		}
	}
	if u, err := pageURL(o, "/frames/home?x=1"); err != nil || u != o+"/frames/home?x=1" {
		t.Errorf("page: %q %v", u, err)
	}
	for _, p := range []string{"//evil.com/", "frames", `/\evil.com`, "/a\nb"} {
		if _, err := pageURL(o, p); err == nil {
			t.Errorf("path %q accepted", p)
		}
	}
	for _, origin := range []string{"http://example.com", "file:///", "http://127.0.0.1:1/x"} {
		if _, err := pageURL(origin, "/"); err == nil {
			t.Errorf("origin %q accepted", origin)
		}
	}
}

func TestShoot(t *testing.T) {
	bin := Find()
	if bin == "" {
		t.Skip("no browser")
	}
	// Another server on this computer, which the page must not reach.
	var reached atomic.Bool
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { reached.Store(true) }))
	defer other.Close()
	var asked atomic.Int32
	preview := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		switch r.URL.Path {
		case "/frames/home":
			w.Header().Set("Content-Type", "text/html")
			w.Write([]byte(`<!doctype html><html><body style="margin:0;background:#fff">
<div id="box"></div>
<img src="` + other.URL + `/pixel.png">
<script>fetch("` + other.URL + `/steal").catch(() => {}); fetch("https://example.com/").catch(() => {});</script>
<script src="/app.js"></script></body></html>`))
		case "/app.js":
			w.Header().Set("Content-Type", "text/javascript")
			// Renders late, like a module app.
			w.Write([]byte(`setTimeout(() => { const b = document.getElementById("box"); b.style.cssText = "width:100%;height:100vh;background:rgb(255,0,0)"; }, 150);`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer preview.Close()

	s := &Shooter{Browser: bin, TempDir: t.TempDir(), NoSandbox: os.Getenv("VICENT_BROWSER_NO_SANDBOX") == "1"}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	shots, err := s.Shoot(ctx, preview.URL, []Frame{{ID: "home", Path: "/frames/home", Width: 390, Height: 844}, {ID: "wide", Path: "/frames/home", Width: 1440, Height: 900}})
	if err != nil {
		t.Fatal(err)
	}
	if len(shots) != 2 {
		t.Fatalf("%d shots", len(shots))
	}
	for i, size := range [][2]int{{390, 844}, {1440, 900}} {
		img, err := png.Decode(bytes.NewReader(shots[i].PNG))
		if err != nil {
			t.Fatal(err)
		}
		b := img.Bounds()
		if b.Dx() != size[0] || b.Dy() != size[1] {
			t.Errorf("%s: %v, want %v", shots[i].ID, b.Size(), size)
		}
		// The page's own script ran before the picture.
		r, g, _, _ := img.At(b.Dx()/2, b.Dy()/2).RGBA()
		if r>>8 < 240 || g>>8 > 20 {
			t.Errorf("%s: the page had not rendered", shots[i].ID)
		}
	}
	if reached.Load() {
		t.Error("the page reached another server")
	}
	if asked.Load() < 4 {
		t.Errorf("preview asked %d times", asked.Load())
	}
	// Nothing outside the preview: a frame path cannot leave it.
	if _, err := s.Shoot(ctx, preview.URL, []Frame{{ID: "x", Path: "//" + strings.TrimPrefix(other.URL, "http://") + "/", Width: 100, Height: 100}}); err == nil {
		t.Error("a path that leaves the preview")
	}
}

package shot

import (
	"bytes"
	"context"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strconv"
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

func TestPDFAndSlide(t *testing.T) {
	bin := Find()
	if bin == "" {
		t.Skip("no browser")
	}
	preview := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<!doctype html><html><head><style>@media print { body { background: red } }</style></head>
<body style="margin:0;background:rgb(0,0,255);font-family:Inter,sans-serif">
<h1 style="margin:40px;font-size:48px;color:oklch(1 0 0);font-weight:700">Hello <em>deck</em></h1>
<p style="margin:40px;color:rgb(255 255 0 / 0.5);text-align:center;font-size:20px">Second line</p>
<div style="transform:rotate(10deg)"><p>Tilted</p></div>
<button style="margin:40px">Go</button>
</body></html>`))
	}))
	defer preview.Close()
	s := &Shooter{Browser: bin, TempDir: t.TempDir(), NoSandbox: os.Getenv("VICENT_BROWSER_NO_SANDBOX") == "1"}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	se, err := s.Open(ctx, preview.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer se.Close()
	f := Frame{ID: "s", Path: "/", Width: 960, Height: 540}

	pdf, err := se.PDF(f)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(pdf, []byte("%PDF-")) || bytes.Count(pdf, []byte("/Type /Page\n")) > 1 {
		t.Errorf("pdf: %.40q", pdf)
	}
	if m := regexp.MustCompile(`/MediaBox \[0 0 ([0-9.]+) ([0-9.]+)\]`).FindSubmatch(pdf); m == nil || !near(m[1], 720) || !near(m[2], 405) {
		t.Errorf("the page is not the frame's size (960×540 px = 720×405 pt): %q", m)
	}

	png2, err := se.PNG(f, 2)
	if err != nil {
		t.Fatal(err)
	}
	if img, _ := png.Decode(bytes.NewReader(png2)); img == nil || img.Bounds().Dx() != 1920 {
		t.Errorf("2x: %v", img.Bounds())
	}

	pic, texts, err := se.Slide(f, 1)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]TextLine{}
	for _, tb := range texts {
		got[tb.Text] = tb
	}
	h := got["Hello deck"]
	if len(h.Runs) != 2 || h.Runs[0].Text != "Hello " || h.Runs[1].Text != "deck" || !h.Runs[1].Italic || h.Runs[0].Italic {
		t.Fatalf("heading runs: %+v", h)
	}
	if r := h.Runs[0]; r.Size != 48 || !r.Bold || r.Color != "ffffff" || h.X < 39 || h.X > 41 || h.Baseline <= h.Y || h.Baseline >= h.Y+h.H {
		t.Errorf("heading: %+v", h)
	}
	if p := got["Second line"]; len(p.Runs) != 1 || p.Runs[0].Color != "ffff00" || p.Runs[0].Alpha < 0.49 || p.Runs[0].Alpha > 0.51 || p.Align != "center" {
		t.Errorf("paragraph: %+v", p)
	}
	if _, ok := got["Tilted"]; ok {
		t.Error("a rotated text was mapped")
	}
	if _, ok := got["Go"]; !ok {
		t.Errorf("button text: %v", texts)
	}
	// The picture has no heading text left: the heading's box is all blue.
	img, _ := png.Decode(bytes.NewReader(pic))
	for x := int(h.X); x < int(h.X+h.W); x += 3 {
		for y := int(h.Y); y < int(h.Y+h.H); y += 3 {
			if r, g, b, _ := img.At(x, y).RGBA(); r>>8 > 10 || g>>8 > 10 || b>>8 < 245 {
				t.Fatalf("text left in the picture at %d,%d", x, y)
			}
		}
	}
}

func near(b []byte, want float64) bool {
	f, err := strconv.ParseFloat(string(b), 64)
	return err == nil && f > want-1 && f < want+1
}

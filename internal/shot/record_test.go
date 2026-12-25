package shot

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A recording holds the page's time: a CSS animation, a
// requestAnimationFrame loop and a timer are each where they should be in
// every picture, however long a picture takes to take.
func TestRecord(t *testing.T) {
	bin := Find()
	if bin == "" {
		t.Skip("no browser")
	}
	preview := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/frames/move" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<!doctype html><html><head><style>
body { margin: 0; background: #fff; }
div { position: absolute; width: 10px; height: 10px; }
#css { top: 0; background: rgb(255,0,0); animation: go 1000ms linear infinite; }
@keyframes go { from { left: 0 } to { left: 100px } }
#js { top: 20px; background: rgb(0,0,255); }
</style></head><body><div id="css"></div><div id="js"></div>
<script>
const start = performance.now();
const js = document.getElementById("js");
const tick = () => { js.style.left = Math.round((performance.now() - start) / 10) + "px"; requestAnimationFrame(tick); };
requestAnimationFrame(tick);
</script></body></html>`))
	}))
	defer preview.Close()

	s := &Shooter{Browser: bin, TempDir: t.TempDir(), NoSandbox: os.Getenv("VICENT_BROWSER_NO_SANDBOX") == "1"}
	se, err := s.Open(context.Background(), preview.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer se.Close()
	dir := t.TempDir()
	n, err := se.Record(Frame{ID: "move", Path: "/frames/move", Width: 200, Height: 60}, 1, 1, 10, dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if n != 10 {
		t.Fatalf("%d pictures, want 10", n)
	}
	var firstCSS, firstJS int
	for i := 1; i <= n; i++ {
		b, err := os.ReadFile(filepath.Join(dir, fmt.Sprintf("f%05d.png", i)))
		if err != nil {
			t.Fatal(err)
		}
		img, err := png.Decode(bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		css, js := leftOf(img, 5, 255, 0, 0), leftOf(img, 25, 0, 0, 255)
		if i == 1 {
			firstCSS, firstJS = css, js
		}
		// Picture i is 100 ms after picture i-1: 10 px further for both
		// (the CSS one starts again at 100).
		if want := (firstCSS + 10*(i-1)) % 100; abs(css-want) > 1 && abs(css-want) != 100 {
			t.Errorf("picture %d: the CSS box is at %d px, want %d", i, css, want)
		}
		if got, want := js-firstJS, 10*(i-1); abs(got-want) > 1 {
			t.Errorf("picture %d: the rAF box moved %d px, want %d", i, got, want)
		}
	}
}

// leftOf is the leftmost x on row y with the color r, g, b (-1: none).
func leftOf(img image.Image, y int, r, g, b uint8) int {
	for x := img.Bounds().Min.X; x < img.Bounds().Max.X; x++ {
		cr, cg, cb, _ := img.At(x, y).RGBA()
		if close8(cr, r) && close8(cg, g) && close8(cb, b) {
			return x
		}
	}
	return -1
}

func close8(c uint32, v uint8) bool { return abs(int(c>>8)-int(v)) < 40 }

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// A recording gets time for its pictures on top of the frame's timeout: a
// few seconds of video at a frame's size used to stop at "the page took too
// long to render" on a small server, where a still frame was fine.
func TestRecordOutlastsTheFrameTimeout(t *testing.T) {
	bin := Find()
	if bin == "" {
		t.Skip("no browser")
	}
	preview := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<!doctype html><html><body style="margin:0;background:linear-gradient(90deg,#123,#4af)">
<div style="width:200px;height:200px;background:#f80;animation:s 1s linear infinite"></div>
<style>@keyframes s{to{transform:rotate(360deg)}}</style></body></html>`))
	}))
	defer preview.Close()
	// A timeout far shorter than the pictures take, as on a slow computer.
	s := &Shooter{Browser: bin, TempDir: t.TempDir(), Timeout: 1500 * time.Millisecond,
		NoSandbox: os.Getenv("VICENT_BROWSER_NO_SANDBOX") == "1"}
	se, err := s.Open(context.Background(), preview.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer se.Close()
	start := time.Now()
	n, err := se.Record(Frame{ID: "big", Path: "/frames/big", Width: 1280, Height: 720}, 1, 2, 30, t.TempDir(), nil)
	if err != nil {
		t.Fatalf("after %s: %v", time.Since(start).Round(time.Millisecond), err)
	}
	if n != 60 {
		t.Fatalf("%d pictures, want 60", n)
	}
	if time.Since(start) < 1500*time.Millisecond {
		t.Logf("the pictures took %s, under the timeout: this computer is too fast to show the old bug", time.Since(start).Round(time.Millisecond))
	}
}

package pptx_test

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"context"
	"hash/crc32"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/saltbe-dev/vicent/internal/pptx"
	"github.com/saltbe-dev/vicent/internal/shot"
)

// TestRendered draws a deck made from a real page with LibreOffice and
// compares it with the page's own picture. It needs a browser and
// VICENT_SOFFICE (LibreOffice's soffice); VICENT_RENDER_OUT keeps the
// pictures for a look.
func TestRendered(t *testing.T) {
	soffice := os.Getenv("VICENT_SOFFICE")
	bin := shot.Find()
	if soffice == "" || bin == "" {
		t.Skip("needs a browser and VICENT_SOFFICE")
	}
	page, err := os.ReadFile("../shot/testdata/cafe.html")
	if err != nil {
		t.Fatal(err)
	}
	preview := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write(page)
	}))
	defer preview.Close()
	s := &shot.Shooter{Browser: bin, TempDir: t.TempDir(), NoSandbox: os.Getenv("VICENT_BROWSER_NO_SANDBOX") == "1"}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	se, err := s.Open(ctx, preview.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer se.Close()
	f := shot.Frame{ID: "cafe", Path: "/", Width: 390, Height: 844}
	want, err := se.PNG(f, 2)
	if err != nil {
		t.Fatal(err)
	}
	pic, lines, err := se.Slide(f, 2)
	if err != nil {
		t.Fatal(err)
	}
	sl := pptx.Slide{PNG: pic, Width: f.Width, Height: f.Height}
	for _, l := range lines {
		tx := pptx.Text{X: l.X, Y: l.Y, W: l.W, H: l.H, Baseline: l.Baseline, Align: l.Align}
		for _, r := range l.Runs {
			tx.Runs = append(tx.Runs, pptx.Run{Text: r.Text, Size: r.Size, Color: r.Color, Alpha: r.Alpha, Bold: r.Bold, Italic: r.Italic,
				Underline: r.Underline, Strike: r.Strike, Font: r.Font, Width: r.Width, Safe: r.Safe})
		}
		sl.Texts = append(sl.Texts, tx)
	}
	dir := os.Getenv("VICENT_RENDER_OUT")
	if dir == "" {
		dir = t.TempDir()
	}
	var buf bytes.Buffer
	if err := pptx.Write(&buf, "Cafe", []pptx.Slide{sl}, time.Now()); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "cafe-frame.png"), want, 0o644)
	frame, _ := png.Decode(bytes.NewReader(want))
	bare, _ := png.Decode(bytes.NewReader(pic))
	// As written, and as Quick Look and Keynote read it: they wrap every
	// box (wrap="none" is ignored) and do not stretch letters (spc).
	for _, v := range []struct {
		name string
		deck []byte
	}{{"cafe", buf.Bytes()}, {"cafe-quicklook", quickLook(t, buf.Bytes())}} {
		got := render(t, ctx, soffice, dir, v.name, v.deck)
		share, stray := differ(frame, got), strayInk(bare, frame, got)
		t.Logf("%s: %.2f%% of the pixels differ; %d pixels of text where the page has none", v.name, share*100, stray)
		if share > 0.03 {
			t.Errorf("%s does not look like the page: %.2f%% of the pixels differ", v.name, share*100)
		}
		// A line that wrapped, or moved, puts text where the page has none.
		if stray > 400 {
			t.Errorf("%s has text where the page has none (%d pixels): a line wrapped or moved", v.name, stray)
		}
	}
	// Exact slides: the frame's picture alone.
	var exact bytes.Buffer
	if err := pptx.Write(&exact, "Cafe", []pptx.Slide{{PNG: want, Width: f.Width, Height: f.Height}}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if share := differ(frame, render(t, ctx, soffice, dir, "cafe-exact", exact.Bytes())); share > 0.002 {
		t.Errorf("exact slide: %.2f%% of the pixels differ", share*100)
	}
}

// quickLook rewrites a deck the way a viewer that ignores no-wrap and
// letter spacing reads it.
func quickLook(t *testing.T, deck []byte) []byte {
	z, err := zip.NewReader(bytes.NewReader(deck), int64(len(deck)))
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	w := zip.NewWriter(&out)
	spc := regexp.MustCompile(` spc="-?\d+"`)
	for _, f := range z.File {
		r, _ := f.Open()
		b, _ := io.ReadAll(r)
		if strings.HasPrefix(f.Name, "ppt/slides/slide") {
			s := strings.ReplaceAll(string(b), `wrap="none"`, `wrap="square"`)
			b = []byte(spc.ReplaceAllString(s, ""))
		}
		fw, _ := w.CreateHeader(&zip.FileHeader{Name: f.Name, Method: zip.Deflate})
		fw.Write(b)
	}
	w.Close()
	// Rezip with sizes in the headers, as LibreOffice needs.
	return rezip(t, out.Bytes())
}

func rezip(t *testing.T, b []byte) []byte {
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	w := zip.NewWriter(&out)
	for _, f := range z.File {
		r, _ := f.Open()
		data, _ := io.ReadAll(r)
		var c bytes.Buffer
		fl, _ := flate.NewWriter(&c, flate.DefaultCompression)
		fl.Write(data)
		fl.Close()
		h := &zip.FileHeader{Name: f.Name, Method: zip.Deflate, CRC32: crc32.ChecksumIEEE(data), UncompressedSize64: uint64(len(data)), CompressedSize64: uint64(c.Len())}
		fw, _ := w.CreateRaw(h)
		fw.Write(c.Bytes())
	}
	w.Close()
	return out.Bytes()
}

func render(t *testing.T, ctx context.Context, soffice, dir, name string, deck []byte) image.Image {
	t.Helper()
	file := filepath.Join(dir, name+".pptx")
	os.WriteFile(file, deck, 0o644)
	cmd := exec.CommandContext(ctx, soffice, "--headless", "--convert-to",
		`png:impress_png_Export:{"PixelWidth":{"type":"long","value":"780"},"PixelHeight":{"type":"long","value":"1688"}}`, "--outdir", filepath.Join(dir, "out"), file)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("soffice: %v %s", err, out)
	}
	b, err := os.ReadFile(filepath.Join(dir, "out", name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	return img
}

// strayInk counts the deck's text pixels (where it differs from the
// picture without text) that are not near the page's own text.
func strayInk(bare, page, deck image.Image) int {
	ink := func(a, b image.Image, x, y int) bool {
		r1, g1, b1, _ := a.At(x, y).RGBA()
		r2, g2, b2, _ := b.At(x, y).RGBA()
		return diff(r1, r2)+diff(g1, g2)+diff(b1, b2) > 3*64
	}
	r := bare.Bounds()
	w, h := r.Dx(), r.Dy()
	near := make([]bool, w*h)
	const pad = 8 // pixels (the picture is at 2×)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if !ink(bare, page, x, y) {
				continue
			}
			for yy := max(0, y-pad); yy < min(h, y+pad+1); yy++ {
				for xx := max(0, x-pad); xx < min(w, x+pad+1); xx++ {
					near[yy*w+xx] = true
				}
			}
		}
	}
	n := 0
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if !near[y*w+x] && ink(bare, deck, x, y) {
				n++
			}
		}
	}
	return n
}

// differ is the share of pixels that differ a lot: text that moved,
// wrapped or changed color (a slightly different font changes few).
func differ(a, b image.Image) float64 {
	if a.Bounds() != b.Bounds() {
		return 1
	}
	off, total := 0, 0
	for y := a.Bounds().Min.Y; y < a.Bounds().Max.Y; y++ {
		for x := a.Bounds().Min.X; x < a.Bounds().Max.X; x++ {
			r1, g1, b1, _ := a.At(x, y).RGBA()
			r2, g2, b2, _ := b.At(x, y).RGBA()
			if diff(r1, r2)+diff(g1, g2)+diff(b1, b2) > 3*96 {
				off++
			}
			total++
		}
	}
	return float64(off) / float64(total)
}

func bounds(i image.Image) any {
	if i == nil {
		return nil
	}
	return i.Bounds()
}

func diff(a, b uint32) uint32 {
	a, b = a>>8, b>>8
	if a > b {
		return a - b
	}
	return b - a
}

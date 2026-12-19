package pptx_test

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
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
	deck := filepath.Join(dir, "cafe.pptx")
	var buf bytes.Buffer
	if err := pptx.Write(&buf, "Cafe", []pptx.Slide{sl}, time.Now()); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(deck, buf.Bytes(), 0o644)
	os.WriteFile(filepath.Join(dir, "cafe-frame.png"), want, 0o644)
	cmd := exec.CommandContext(ctx, soffice, "--headless", "--convert-to",
		`png:impress_png_Export:{"PixelWidth":{"type":"long","value":"780"},"PixelHeight":{"type":"long","value":"1688"}}`, "--outdir", filepath.Join(dir, "out"), deck)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("soffice: %v %s", err, out)
	}
	got, err := os.ReadFile(filepath.Join(dir, "out", "cafe.png"))
	if err != nil {
		t.Fatal(err)
	}
	a, _ := png.Decode(bytes.NewReader(want))
	b, _ := png.Decode(bytes.NewReader(got))
	if a == nil || b == nil || a.Bounds() != b.Bounds() {
		t.Fatalf("sizes: %v %v", bounds(a), bounds(b))
	}
	// Text that moved, wrapped or changed color shows as pixels that differ
	// a lot; a font that is a little different, as a few.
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
	share := float64(off) / float64(total)
	t.Logf("%.2f%% of the pixels differ", share*100)
	if share > 0.018 {
		t.Errorf("the deck does not look like the page: %.2f%% of the pixels differ", share*100)
	}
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

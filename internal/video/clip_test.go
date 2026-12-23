package video

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

// Pictures of an odd size become an MP4 that plays everywhere (even
// size, yuv420p) and a looping GIF.
func TestClip(t *testing.T) {
	f, err := Find()
	if err != nil {
		t.Skip("no ffmpeg: set VICENT_FFMPEG")
	}
	dir := t.TempDir()
	for i := 1; i <= 6; i++ {
		img := image.NewRGBA(image.Rect(0, 0, 101, 51))
		for x := 0; x < 101; x++ {
			for y := 0; y < 51; y++ {
				img.Set(x, y, color.RGBA{uint8(i * 40), 80, 200, 255})
			}
		}
		w, err := os.Create(filepath.Join(dir, fmt.Sprintf("f%05d.png", i)))
		if err != nil {
			t.Fatal(err)
		}
		png.Encode(w, img)
		w.Close()
	}
	ctx := context.Background()
	mp4 := filepath.Join(dir, "clip.mp4")
	if err := f.Clip(ctx, dir, 30, 101, 51, false, mp4); err != nil {
		t.Fatal(err)
	}
	in, err := f.Probe(ctx, mp4)
	if err != nil {
		t.Fatal(err)
	}
	if in.Width != 102 || in.Height != 52 || in.Codec != "h264" || in.Duration < 0.15 || in.Duration > 0.25 {
		t.Fatalf("mp4: %+v", in)
	}
	gif := filepath.Join(dir, "clip.gif")
	if err := f.Clip(ctx, dir, 15, 101, 51, true, gif); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(gif)
	if err != nil || len(b) < 6 || string(b[:6]) != "GIF89a" {
		t.Fatalf("gif: %v %q", err, b[:min(6, len(b))])
	}
	if in, err := f.Probe(ctx, gif); err != nil || in.Width != 101 || in.Codec != "gif" {
		t.Fatalf("gif: %+v %v", in, err)
	}
}

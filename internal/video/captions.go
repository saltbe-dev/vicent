package video

import (
	"bufio"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

// The captions' look, the same in the export (here) and in the preview
// (the editor's HTML layer, ui/src/lib/video.ts): Go Bold, white, on a dark
// rounded box, centered near the bottom (or near the top, or in the
// middle). A title is the same in larger letters. Sizes are parts of the
// picture's short side and height.
const (
	CaptionSize   = 0.052 // the font size, of the short side
	TitleSize     = 0.095 // a title's font size, of the short side
	CaptionBottom = 0.08  // the box's distance from the bottom (or the top), of the height
	CaptionWidth  = 0.86  // the widest a line goes, of the width
	CaptionLine   = 1.25  // line height, of the font size
	CaptionPadX   = 0.45  // the box's padding, of the font size
	CaptionPadY   = 0.22
	CaptionRadius = 0.28
	CaptionAlpha  = 0.62 // the box's opacity
	CaptionLines  = 3    // more is cut, with an ellipsis
)

// Font is the captions' font file (Go Bold, BSD license), for the editor
// to show them in the same letters.
func Font() []byte { return gobold.TTF }

var (
	fontOnce sync.Once
	fontData *opentype.Font
	fontErr  error
)

func face(px float64) (font.Face, error) {
	fontOnce.Do(func() { fontData, fontErr = opentype.Parse(gobold.TTF) })
	if fontErr != nil {
		return nil, fontErr
	}
	return opentype.NewFace(fontData, &opentype.FaceOptions{Size: px, DPI: 72, Hinting: font.HintingNone})
}

// wrap breaks text into lines no wider than width.
func wrap(f font.Face, text string, width fixed.Int26_6) []string {
	var lines []string
	line := ""
	for _, w := range strings.Fields(text) {
		try := w
		if line != "" {
			try = line + " " + w
		}
		if line != "" && font.MeasureString(f, try) > width {
			lines = append(lines, line)
			line = w
			continue
		}
		line = try
	}
	if line != "" {
		lines = append(lines, line)
	}
	if len(lines) > CaptionLines {
		lines = lines[:CaptionLines]
		lines[CaptionLines-1] += "…"
	}
	return lines
}

// RenderCaption draws a caption at the bottom of a transparent w×h picture.
func RenderCaption(text string, w, h int) (*image.RGBA, error) {
	return RenderCaptionAt(text, "", "", w, h)
}

// RenderCaptionAt draws a caption or a title (style) at the top, the
// middle or the bottom (position) of a transparent w×h picture.
func RenderCaptionAt(text, position, style string, w, h int) (*image.RGBA, error) {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	size := float64(min(w, h)) * CaptionSize
	if style == StyleTitle {
		size = float64(min(w, h)) * TitleSize
	}
	f, err := face(size)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	lines := wrap(f, text, fixed.I(int(float64(w)*CaptionWidth)))
	if len(lines) == 0 {
		return img, nil
	}
	lineH := size * CaptionLine
	widest := 0.0
	for _, l := range lines {
		widest = math.Max(widest, float64(font.MeasureString(f, l))/64)
	}
	padX, padY := size*CaptionPadX, size*CaptionPadY
	bw, bh := widest+2*padX, lineH*float64(len(lines))+2*padY
	bx := (float64(w) - bw) / 2
	by := float64(h)*(1-CaptionBottom) - bh
	switch position {
	case PosTop:
		by = float64(h) * CaptionBottom
	case PosMiddle:
		by = (float64(h) - bh) / 2
	}
	roundBox(img, bx, by, bw, bh, size*CaptionRadius, CaptionAlpha)
	m := f.Metrics()
	ascent, descent := float64(m.Ascent)/64, float64(m.Descent)/64
	d := &font.Drawer{Dst: img, Src: image.NewUniform(color.White), Face: f}
	for i, l := range lines {
		lw := float64(font.MeasureString(f, l)) / 64
		top := by + padY + lineH*float64(i)
		base := top + (lineH-(ascent+descent))/2 + ascent
		d.Dot = fixed.Point26_6{X: fixed.Int26_6((float64(w)-lw)/2*64 + 0.5), Y: fixed.Int26_6(base*64 + 0.5)}
		d.DrawString(l)
	}
	return img, nil
}

// roundBox fills a rounded rectangle in black at alpha, its edges smooth.
func roundBox(img *image.RGBA, x, y, w, h, r, alpha float64) {
	r = math.Min(r, math.Min(w, h)/2)
	b := img.Bounds()
	x0, y0 := max(b.Min.X, int(math.Floor(x))), max(b.Min.Y, int(math.Floor(y)))
	x1, y1 := min(b.Max.X, int(math.Ceil(x+w))), min(b.Max.Y, int(math.Ceil(y+h)))
	for py := y0; py < y1; py++ {
		for px := x0; px < x1; px++ {
			cx, cy := float64(px)+0.5, float64(py)+0.5
			// Distance outside the rounded rectangle (negative inside).
			qx := math.Abs(cx-(x+w/2)) - (w/2 - r)
			qy := math.Abs(cy-(y+h/2)) - (h/2 - r)
			dist := math.Hypot(math.Max(qx, 0), math.Max(qy, 0)) + math.Min(math.Max(qx, qy), 0) - r
			cover := math.Max(0, math.Min(1, 0.5-dist))
			if cover > 0 {
				a := uint8(math.Round(alpha * cover * 255))
				img.SetRGBA(px, py, color.RGBA{0, 0, 0, a})
			}
		}
	}
}

// writeCaptions writes each caption as a picture in dir, and a list for
// ffmpeg's concat reader that shows each for its time and nothing between:
// one picture stream, whatever the number of captions.
func writeCaptions(dir string, shown []Shown, w, h int) error {
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	save := func(name string, img image.Image) error {
		f, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			return err
		}
		bw := bufio.NewWriter(f)
		if err := enc.Encode(bw, img); err != nil {
			f.Close()
			return err
		}
		if err := bw.Flush(); err != nil {
			f.Close()
			return err
		}
		return f.Close()
	}
	blank := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(blank, blank.Bounds(), image.Transparent, image.Point{}, draw.Src)
	if err := save("blank.png", blank); err != nil {
		return err
	}
	var list strings.Builder
	list.WriteString("ffconcat version 1.0\n")
	at := 0.0
	for i, s := range shown {
		if s.Start > at+0.0005 {
			fmt.Fprintf(&list, "file blank.png\nduration %.3f\n", s.Start-at)
		}
		img, err := RenderCaptionAt(s.Text, s.Position, s.Style, w, h)
		if err != nil {
			return err
		}
		name := fmt.Sprintf("c%05d.png", i)
		if err := save(name, img); err != nil {
			return err
		}
		fmt.Fprintf(&list, "file %s\nduration %.3f\n", name, s.End-s.Start)
		at = s.End
	}
	// The last entry's duration is not kept by the reader: a blank ends it.
	list.WriteString("file blank.png\nduration 1\nfile blank.png\n")
	return os.WriteFile(filepath.Join(dir, "captions.ffconcat"), []byte(list.String()), 0o600)
}

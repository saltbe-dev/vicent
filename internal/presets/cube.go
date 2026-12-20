package presets

import (
	"errors"
	"image"

	"github.com/saltbe-dev/vicent/internal/photo"
)

// CubeSize is the side of a look baked into a 3D LUT: 33 points, as
// grading tools use.
const CubeSize = 33

// Spatial adjustments work on a pixel's neighbors, not on its color alone:
// a LUT cannot hold them, so a look baked into one leaves them out.
func colorParams(p photo.Params) photo.Params {
	p.Clarity, p.Texture, p.Dehaze = 0, 0, 0
	p.Vignette, p.VignetteMidpoint, p.VignetteFeather, p.VignetteRoundness = 0, 0, 0, 0
	p.Grain, p.GrainSize, p.GrainRoughness = 0, 0, 0
	return p
}

// Cube bakes a recipe's color (the preset at its strength, then the
// adjustments, without the spatial ones) into a 3D LUT of n points a side:
// what a video's look is, in the preview (WebGL) and in the export
// (ffmpeg's lut3d) alike.
func (l *Library) Cube(r Recipe, n int) (*photo.LUT, error) {
	if n < 2 || n > 65 {
		return nil, errors.New("bad LUT size")
	}
	// The lattice as a picture: x is red + blue×n, y is green.
	img := image.NewNRGBA(image.Rect(0, 0, n*n, n))
	v := func(i int) uint8 { return uint8((i*255 + (n-1)/2) / (n - 1)) }
	for g := range n {
		for b := range n {
			for rr := range n {
				o := g*img.Stride + (b*n+rr)*4
				img.Pix[o], img.Pix[o+1], img.Pix[o+2], img.Pix[o+3] = v(rr), v(g), v(b), 255
			}
		}
	}
	out := img
	if r.Preset != "" && r.Amount > 0 {
		lk, err := l.look(r.Preset)
		switch {
		case err == nil:
			if p, ok := lk.(photo.Params); ok {
				lk = colorParams(p)
			}
			out = blend(img, render(lk, img), r.Amount/100)
		case !errors.Is(err, ErrNotFound):
			return nil, err
		}
	}
	adj := r.Adjust
	adj.Clarity, adj.Texture, adj.Dehaze, adj.Vignette, adj.Grain = 0, 0, 0, 0, 0
	if adj != (Adjust{}) {
		out = photo.Develop(out, adj.Params())
	}
	lut := &photo.LUT{Title: "Vicent look", Size: n, Is3D: true, Max: [3]float32{1, 1, 1}, Data: make([]float32, n*n*n*3)}
	for b := range n {
		for g := range n {
			for rr := range n {
				o := g*out.Stride + (b*n+rr)*4
				d := ((b*n+g)*n + rr) * 3
				lut.Data[d] = float32(out.Pix[o]) / 255
				lut.Data[d+1] = float32(out.Pix[o+1]) / 255
				lut.Data[d+2] = float32(out.Pix[o+2]) / 255
			}
		}
	}
	return lut, nil
}

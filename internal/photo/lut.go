package photo

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"image"
	"strconv"
	"strings"
)

// LUT is a color lookup table from a .cube file: 3D (most looks) or 1D
// (a curve per channel). It works on sRGB-encoded values, as looks for
// photos and Rec. 709 video expect.
type LUT struct {
	Title string
	Size  int  // points per side
	Is3D  bool // else 1D
	Min   [3]float32
	Max   [3]float32
	// Data is red fastest, then green, then blue: Size³ (or Size) RGB
	// triplets.
	Data []float32
}

// MaxLUTSize bounds a 3D LUT's side (256³ is already 50 million values).
const MaxLUTSize = 256

// ParseCube reads an Adobe/Resolve .cube file.
func ParseCube(data []byte) (*LUT, error) {
	l := &LUT{Max: [3]float32{1, 1, 1}}
	want := 0
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" || line[0] == '#' {
			continue
		}
		f := strings.Fields(line)
		switch strings.ToUpper(f[0]) {
		case "TITLE":
			l.Title = strings.Trim(strings.TrimSpace(line[5:]), `"`)
			continue
		case "LUT_3D_SIZE", "LUT_1D_SIZE":
			if len(f) != 2 || want != 0 {
				return nil, fmt.Errorf("line %d: bad size", n)
			}
			size, err := strconv.Atoi(f[1])
			if err != nil || size < 2 || size > MaxLUTSize || (!strings.EqualFold(f[0], "LUT_3D_SIZE") && size > 65536) {
				return nil, fmt.Errorf("line %d: bad size %q", n, f[1])
			}
			l.Size, l.Is3D = size, strings.EqualFold(f[0], "LUT_3D_SIZE")
			want = size
			if l.Is3D {
				want = size * size * size
			}
			l.Data = make([]float32, 0, want*3)
			continue
		case "DOMAIN_MIN", "DOMAIN_MAX", "LUT_3D_INPUT_RANGE", "LUT_1D_INPUT_RANGE":
			vals := f[1:]
			if len(vals) == 2 { // INPUT_RANGE min max
				vals = []string{vals[0], vals[0], vals[0], vals[1], vals[1], vals[1]}
			}
			if len(vals) != 3 && len(vals) != 6 {
				return nil, fmt.Errorf("line %d: bad domain", n)
			}
			for i, s := range vals {
				v, err := strconv.ParseFloat(s, 32)
				if err != nil {
					return nil, fmt.Errorf("line %d: %w", n, err)
				}
				switch {
				case len(vals) == 6 && i < 3:
					l.Min[i] = float32(v)
				case len(vals) == 6:
					l.Max[i-3] = float32(v)
				case strings.HasPrefix(strings.ToUpper(f[0]), "DOMAIN_MIN"):
					l.Min[i] = float32(v)
				default:
					l.Max[i] = float32(v)
				}
			}
			continue
		}
		if want == 0 {
			// Other keywords before the data (LUT_IN_VIDEO_RANGE...).
			if _, err := strconv.ParseFloat(f[0], 32); err != nil {
				continue
			}
			return nil, fmt.Errorf("line %d: data before LUT_3D_SIZE or LUT_1D_SIZE", n)
		}
		if len(f) != 3 {
			return nil, fmt.Errorf("line %d: expected three numbers", n)
		}
		if len(l.Data) >= want*3 {
			return nil, fmt.Errorf("line %d: more entries than the size says", n)
		}
		for _, s := range f {
			v, err := strconv.ParseFloat(s, 32)
			if err != nil {
				return nil, fmt.Errorf("line %d: %w", n, err)
			}
			l.Data = append(l.Data, float32(v))
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if want == 0 {
		return nil, errors.New("not a .cube LUT: no LUT_3D_SIZE or LUT_1D_SIZE")
	}
	if len(l.Data) != want*3 {
		return nil, fmt.Errorf("the LUT has %d entries; its size says %d", len(l.Data)/3, want)
	}
	for i := range 3 {
		if l.Max[i] <= l.Min[i] {
			return nil, errors.New("bad domain")
		}
	}
	return l, nil
}

// Apply renders the LUT on img, as a new image.
func (l *LUT) Apply(img *image.NRGBA) *image.NRGBA {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	// Every 8-bit input maps to a place in the table, once.
	var pos [3][256]float32
	for c := range 3 {
		for v := range 256 {
			x := (float32(v)/255 - l.Min[c]) / (l.Max[c] - l.Min[c])
			pos[c][v] = clamp01(x) * float32(l.Size-1)
		}
	}
	parallel(h, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			for x := range w {
				o := y*img.Stride + x*4
				p := y*out.Stride + x*4
				var r, g, b float32
				if l.Is3D {
					r, g, b = l.at3(pos[0][img.Pix[o]], pos[1][img.Pix[o+1]], pos[2][img.Pix[o+2]])
				} else {
					r, g, b = l.at1(pos[0][img.Pix[o]], 0), l.at1(pos[1][img.Pix[o+1]], 1), l.at1(pos[2][img.Pix[o+2]], 2)
				}
				out.Pix[p] = uint8(clamp01(r)*255 + 0.5)
				out.Pix[p+1] = uint8(clamp01(g)*255 + 0.5)
				out.Pix[p+2] = uint8(clamp01(b)*255 + 0.5)
				out.Pix[p+3] = img.Pix[o+3]
			}
		}
	})
	return out
}

func (l *LUT) at1(x float32, c int) float32 {
	i := min(int(x), l.Size-2)
	f := x - float32(i)
	return l.Data[i*3+c]*(1-f) + l.Data[(i+1)*3+c]*f
}

// at3 interpolates the 3D table at (r, g, b), in table coordinates,
// tetrahedrally (as Resolve does).
func (l *LUT) at3(r, g, b float32) (float32, float32, float32) {
	n := l.Size
	r0, g0, b0 := min(int(r), n-2), min(int(g), n-2), min(int(b), n-2)
	fr, fg, fb := r-float32(r0), g-float32(g0), b-float32(b0)
	idx := func(i, j, k int) int { return ((b0+k)*n*n + (g0+j)*n + (r0 + i)) * 3 }
	c000, c111 := idx(0, 0, 0), idx(1, 1, 1)
	var ca, cb int
	var wa, wb, wc float32 // weights of c000→ca, ca→cb, cb→c111
	switch {
	case fr >= fg && fg >= fb:
		ca, cb, wa, wb, wc = idx(1, 0, 0), idx(1, 1, 0), fr, fg, fb
	case fr >= fb && fb >= fg:
		ca, cb, wa, wb, wc = idx(1, 0, 0), idx(1, 0, 1), fr, fb, fg
	case fb >= fr && fr >= fg:
		ca, cb, wa, wb, wc = idx(0, 0, 1), idx(1, 0, 1), fb, fr, fg
	case fg >= fr && fr >= fb:
		ca, cb, wa, wb, wc = idx(0, 1, 0), idx(1, 1, 0), fg, fr, fb
	case fg >= fb && fb >= fr:
		ca, cb, wa, wb, wc = idx(0, 1, 0), idx(0, 1, 1), fg, fb, fr
	default:
		ca, cb, wa, wb, wc = idx(0, 0, 1), idx(0, 1, 1), fb, fg, fr
	}
	d := l.Data
	out := [3]float32{}
	for c := range 3 {
		out[c] = d[c000+c]*(1-wa) + d[ca+c]*(wa-wb) + d[cb+c]*(wb-wc) + d[c111+c]*wc
	}
	return out[0], out[1], out[2]
}

// Cube writes the LUT as a .cube file.
func (l *LUT) Cube() []byte {
	var b strings.Builder
	if l.Title != "" {
		fmt.Fprintf(&b, "TITLE %q\n", strings.ReplaceAll(l.Title, `"`, ""))
	}
	if l.Is3D {
		fmt.Fprintf(&b, "LUT_3D_SIZE %d\n", l.Size)
	} else {
		fmt.Fprintf(&b, "LUT_1D_SIZE %d\n", l.Size)
	}
	if l.Min != [3]float32{} || l.Max != [3]float32{1, 1, 1} {
		fmt.Fprintf(&b, "DOMAIN_MIN %g %g %g\nDOMAIN_MAX %g %g %g\n", l.Min[0], l.Min[1], l.Min[2], l.Max[0], l.Max[1], l.Max[2])
	}
	for i := 0; i+2 < len(l.Data); i += 3 {
		fmt.Fprintf(&b, "%.6f %.6f %.6f\n", l.Data[i], l.Data[i+1], l.Data[i+2])
	}
	return []byte(b.String())
}

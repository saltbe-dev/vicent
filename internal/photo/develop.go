package photo

import (
	"image"
	"math"
	"runtime"
	"sort"
	"sync"
)

// Bands are the eight color bands of Lightroom's HSL and B&W mixers.
var Bands = [8]string{"Red", "Orange", "Yellow", "Green", "Aqua", "Blue", "Purple", "Magenta"}

// bandHue is each band's center hue, in degrees.
var bandHue = [8]float64{0, 30, 60, 120, 180, 240, 270, 300}

// Point is a point of a tone curve, 0 to 255 on both axes.
type Point struct{ X, Y float64 }

// Params are Lightroom's develop settings that a preset can hold, on
// Lightroom's own scales (most from -100 to 100). Zero is "no change".
type Params struct {
	Exposure   float64 // stops, -5 to 5
	Contrast   float64
	Highlights float64
	Shadows    float64
	Whites     float64
	Blacks     float64
	Clarity    float64
	Texture    float64
	Dehaze     float64
	Vibrance   float64
	Saturation float64

	// Temperature and Tint are absolute (a raw photo's white balance, in
	// kelvin); IncTemperature and IncTint are the relative ones Lightroom
	// uses for JPEGs (-100 to 100).
	Temperature, Tint       float64
	IncTemperature, IncTint float64

	Hue, Sat, Lum [8]float64 // HSL, per band

	Gray    bool       // black and white
	GrayMix [8]float64 // the B&W mixer, per band

	Curve, CurveR, CurveG, CurveB []Point

	// The parametric tone curve: four regions and where they split (0-100).
	ParamShadows, ParamDarks, ParamLights, ParamHighlights float64
	SplitShadows, SplitMidtones, SplitHighlights           float64

	// Split toning, and the color grading that replaced it.
	ShadowHue, ShadowSat, HighlightHue, HighlightSat, Balance float64
	MidHue, MidSat, MidLum, ShadowLum, HighlightLum           float64
	GlobalHue, GlobalSat, GlobalLum                           float64

	Vignette, VignetteMidpoint, VignetteFeather, VignetteRoundness float64
	Grain, GrainSize, GrainRoughness                               float64
}

func curveChanges(c []Point) bool {
	for _, pt := range c {
		if math.Abs(pt.X-pt.Y) > 0.5 {
			return true
		}
	}
	return false
}

var (
	toLinear [256]float32
	toSRGB   [4097]float32
)

func init() {
	for i := range toLinear {
		c := float64(i) / 255
		if c <= 0.04045 {
			toLinear[i] = float32(c / 12.92)
		} else {
			toLinear[i] = float32(math.Pow((c+0.055)/1.055, 2.4))
		}
	}
	for i := range toSRGB {
		l := float64(i) / 4096
		if l <= 0.0031308 {
			toSRGB[i] = float32(l * 12.92)
		} else {
			toSRGB[i] = float32(1.055*math.Pow(l, 1/2.4) - 0.055)
		}
	}
}

func encode(l float32) float32 {
	if l <= 0 {
		return 0
	}
	if l >= 1 {
		return 1
	}
	return toSRGB[int(l*4096+0.5)]
}

func clamp01(v float32) float32 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

// lut1 is a 1D table over 0..1.
type lut1 [1025]float32

func (t *lut1) at(v float32) float32 {
	v = clamp01(v) * 1024
	i := int(v)
	if i >= 1024 {
		return t[1024]
	}
	f := v - float32(i)
	return t[i] + (t[i+1]-t[i])*f
}

func newLut(f func(x float64) float64) *lut1 {
	var t lut1
	for i := range t {
		t[i] = float32(f(float64(i) / 1024))
	}
	return &t
}

// toneCurve is the monotone cubic through a curve's points (0-255), as a
// function on 0..1.
func toneCurve(pts []Point) func(float64) float64 {
	if !curveChanges(pts) {
		return nil
	}
	p := append([]Point(nil), pts...)
	sort.Slice(p, func(i, j int) bool { return p[i].X < p[j].X })
	n := len(p)
	xs, ys := make([]float64, n), make([]float64, n)
	for i, q := range p {
		xs[i], ys[i] = q.X/255, q.Y/255
	}
	// Fritsch–Carlson slopes.
	d := make([]float64, n-1)
	for i := range n - 1 {
		dx := xs[i+1] - xs[i]
		if dx <= 0 {
			d[i] = 0
			continue
		}
		d[i] = (ys[i+1] - ys[i]) / dx
	}
	m := make([]float64, n)
	m[0], m[n-1] = d[0], d[n-2]
	for i := 1; i < n-1; i++ {
		if d[i-1]*d[i] <= 0 {
			m[i] = 0
		} else {
			m[i] = (d[i-1] + d[i]) / 2
		}
	}
	for i := range n - 1 {
		if d[i] == 0 {
			m[i], m[i+1] = 0, 0
			continue
		}
		a, b := m[i]/d[i], m[i+1]/d[i]
		if s := a*a + b*b; s > 9 {
			t := 3 / math.Sqrt(s)
			m[i], m[i+1] = t*a*d[i], t*b*d[i]
		}
	}
	return func(x float64) float64 {
		if x <= xs[0] {
			return ys[0]
		}
		if x >= xs[n-1] {
			return ys[n-1]
		}
		i := sort.SearchFloat64s(xs, x) - 1
		i = max(0, min(n-2, i))
		h := xs[i+1] - xs[i]
		if h <= 0 {
			return ys[i]
		}
		t := (x - xs[i]) / h
		t2, t3 := t*t, t*t*t
		return (2*t3-3*t2+1)*ys[i] + (t3-2*t2+t)*h*m[i] + (-2*t3+3*t2)*ys[i+1] + (t3-t2)*h*m[i+1]
	}
}

// bump is a smooth hill on 0..1, 1 at c and 0 beyond c±w.
func bump(x, c, w float64) float64 {
	d := math.Abs(x-c) / w
	if d >= 1 {
		return 0
	}
	return 0.5 + 0.5*math.Cos(math.Pi*d)
}

// tone is the global tone curve for every channel, on sRGB-encoded values:
// blacks, shadows, highlights, whites, contrast, then the parametric curve.
func (p Params) tone() func(float64) float64 {
	bl, wh := p.Blacks/100, p.Whites/100
	sh, hi := p.Shadows/100, p.Highlights/100
	c := p.Contrast/100 + p.Dehaze/100*0.35
	s1, s2, s3 := p.SplitShadows, p.SplitMidtones, p.SplitHighlights
	if s1 == 0 && s2 == 0 && s3 == 0 {
		s1, s2, s3 = 25, 50, 75
	}
	s1, s2, s3 = s1/100, s2/100, s3/100
	return func(x float64) float64 {
		x += bl * 0.12 * math.Pow(1-x, 3)
		x += wh * 0.12 * math.Pow(x, 3)
		x += sh * 0.6 * x * (1 - x) * (1 - x)
		x += hi * 0.6 * x * x * (1 - x)
		x -= c * 0.25 * math.Sin(2*math.Pi*x) / math.Pi
		x += p.ParamShadows / 100 * 0.12 * bump(x, s1/2, s1/2+0.12)
		x += p.ParamDarks / 100 * 0.12 * bump(x, (s1+s2)/2, (s2-s1)/2+0.12)
		x += p.ParamLights / 100 * 0.12 * bump(x, (s2+s3)/2, (s3-s2)/2+0.12)
		x += p.ParamHighlights / 100 * 0.12 * bump(x, (s3+1)/2, (1-s3)/2+0.12)
		return math.Max(0, math.Min(1, x))
	}
}

// whiteBalance is the gains on linear red, green and blue.
func (p Params) whiteBalance() (r, g, b float32) {
	warm := p.IncTemperature / 100 * 0.35
	tint := p.IncTint / 100 * 0.15
	if p.Temperature > 0 {
		// Against daylight: a higher setting makes the photo warmer.
		warm += (1e6/5500 - 1e6/p.Temperature) * 0.004
	}
	tint += p.Tint / 150 * 0.15
	warm = math.Max(-0.6, math.Min(0.6, warm))
	return float32(1 + warm), float32(1 - tint), float32(1 - warm)
}

func hueColor(h float64) (r, g, b float64) {
	h = math.Mod(h, 360)
	if h < 0 {
		h += 360
	}
	k := func(n float64) float64 {
		kk := math.Mod(n+h/60, 6)
		return 1 - math.Max(0, math.Min(1, math.Min(kk, 4-kk)))
	}
	return k(5), k(3), k(1)
}

// bandWeights are how much a hue belongs to each band.
func bandWeights(h float64) (i, j int, wj float64) {
	for k := range 8 {
		a := bandHue[k]
		b := 360.0
		if k < 7 {
			b = bandHue[k+1]
		}
		if h >= a && h < b {
			return k, (k + 1) % 8, (h - a) / (b - a)
		}
	}
	return 7, 0, 0
}

// rgbToHSV and hsvToRGB work on 0..1, hue in degrees.
func rgbToHSV(r, g, b float32) (h, s, v float32) {
	mx := max(r, g, b)
	mn := min(r, g, b)
	v = mx
	d := mx - mn
	if mx <= 0 || d <= 0 {
		return 0, 0, v
	}
	s = d / mx
	switch mx {
	case r:
		h = (g - b) / d
		if h < 0 {
			h += 6
		}
	case g:
		h = (b-r)/d + 2
	default:
		h = (r-g)/d + 4
	}
	return h * 60, s, v
}

func hsvToRGB(h, s, v float32) (r, g, b float32) {
	if s <= 0 {
		return v, v, v
	}
	for h < 0 {
		h += 360
	}
	for h >= 360 {
		h -= 360
	}
	h /= 60
	i := int(h)
	f := h - float32(i)
	p, q, t := v*(1-s), v*(1-s*f), v*(1-s*(1-f))
	switch i {
	case 0:
		return v, t, p
	case 1:
		return q, v, p
	case 2:
		return p, v, t
	case 3:
		return p, q, v
	case 4:
		return t, p, v
	}
	return v, p, q
}

func luma(r, g, b float32) float32 { return 0.2126*r + 0.7152*g + 0.0722*b }

// boxBlur blurs a single-channel image with three box passes (about a
// Gaussian of the radius).
func boxBlur(src []float32, w, h, radius int) []float32 {
	if radius < 1 {
		return append([]float32(nil), src...)
	}
	a := append([]float32(nil), src...)
	tmp := make([]float32, len(src))
	for range 3 {
		blurLine(a, tmp, w, h, radius, true)
		blurLine(tmp, a, w, h, radius, false)
	}
	return a
}

func blurLine(src, dst []float32, w, h, r int, horizontal bool) {
	n, lines, step, stride := w, h, 1, w
	if !horizontal {
		n, lines, step, stride = h, w, w, 1
	}
	parallel(lines, func(l0, l1 int) {
		for l := l0; l < l1; l++ {
			base := l * stride
			var sum float32
			for i := -r; i <= r; i++ {
				sum += src[base+max(0, min(n-1, i))*step]
			}
			inv := 1 / float32(2*r+1)
			for i := range n {
				dst[base+i*step] = sum * inv
				sum += src[base+min(n-1, i+r+1)*step] - src[base+max(0, i-r)*step]
			}
		}
	})
}

// parallel runs f over [0, n) in chunks, one per CPU.
func parallel(n int, f func(a, b int)) {
	k := min(runtime.GOMAXPROCS(0), max(1, n/16))
	var wg sync.WaitGroup
	for i := range k {
		a, b := n*i/k, n*(i+1)/k
		wg.Add(1)
		go func() {
			defer wg.Done()
			f(a, b)
		}()
	}
	wg.Wait()
}

// Develop renders p on img, as a new image.
func Develop(img *image.NRGBA, p Params) *image.NRGBA {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	rf := make([]float32, w*h)
	gf := make([]float32, w*h)
	bf := make([]float32, w*h)

	// 1. Linear light: white balance and exposure; then back to sRGB values
	// for the tone curve.
	wr, wg, wb := p.whiteBalance()
	ev := float32(math.Pow(2, p.Exposure))
	tone := newLut(p.tone())
	var master, cr, cg, cb *lut1
	if f := toneCurve(p.Curve); f != nil {
		master = newLut(f)
	}
	if f := toneCurve(p.CurveR); f != nil {
		cr = newLut(f)
	}
	if f := toneCurve(p.CurveG); f != nil {
		cg = newLut(f)
	}
	if f := toneCurve(p.CurveB); f != nil {
		cb = newLut(f)
	}
	parallel(h, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			row := img.Pix[y*img.Stride:]
			for x := range w {
				i := y*w + x
				r := encode(toLinear[row[x*4]] * wr * ev)
				g := encode(toLinear[row[x*4+1]] * wg * ev)
				b := encode(toLinear[row[x*4+2]] * wb * ev)
				r, g, b = tone.at(r), tone.at(g), tone.at(b)
				if master != nil {
					r, g, b = master.at(r), master.at(g), master.at(b)
				}
				if cr != nil {
					r = cr.at(r)
				}
				if cg != nil {
					g = cg.at(g)
				}
				if cb != nil {
					b = cb.at(b)
				}
				rf[i], gf[i], bf[i] = r, g, b
			}
		}
	})

	// 2. Local contrast: clarity (wide), texture (fine), part of dehaze.
	long := max(w, h)
	local := func(amount float64, radius int) {
		if amount == 0 {
			return
		}
		lum := make([]float32, w*h)
		for i := range lum {
			lum[i] = luma(rf[i], gf[i], bf[i])
		}
		bl := boxBlur(lum, w, h, max(1, radius))
		k := float32(amount)
		parallel(h, func(y0, y1 int) {
			for i := y0 * w; i < y1*w; i++ {
				l := lum[i]
				d := (l - bl[i]) * k * 4 * l * (1 - l) * 2
				rf[i], gf[i], bf[i] = clamp01(rf[i]+d), clamp01(gf[i]+d), clamp01(bf[i]+d)
			}
		})
	}
	local(p.Clarity/100*0.5+p.Dehaze/100*0.25, long/60)
	local(p.Texture/100*0.5, long/300)

	// 3. Color, per pixel.
	sat := float32(1 + p.Saturation/100 + p.Dehaze/100*0.2)
	vib := float32(p.Vibrance / 100)
	hsl := p.Hue != [8]float64{} || p.Sat != [8]float64{} || p.Lum != [8]float64{}
	type tint struct{ r, g, b, amt float32 }
	mk := func(hue, s float64) tint {
		r, g, b := hueColor(hue)
		l := 0.2126*r + 0.7152*g + 0.0722*b
		return tint{float32(r - l), float32(g - l), float32(b - l), float32(s / 100 * 0.3)}
	}
	shT, hiT, midT, gloT := mk(p.ShadowHue, p.ShadowSat), mk(p.HighlightHue, p.HighlightSat), mk(p.MidHue, p.MidSat), mk(p.GlobalHue, p.GlobalSat)
	balance := float32(p.Balance / 100)
	shLum, hiLum, midLum, gloLum := float32(p.ShadowLum/100*0.15), float32(p.HighlightLum/100*0.15), float32(p.MidLum/100*0.15), float32(p.GlobalLum/100*0.15)
	grading := shT.amt != 0 || hiT.amt != 0 || midT.amt != 0 || gloT.amt != 0 || shLum != 0 || hiLum != 0 || midLum != 0 || gloLum != 0

	vig := float32(p.Vignette / 100)
	mid := p.VignetteMidpoint
	if mid == 0 {
		mid = 50
	}
	feather := p.VignetteFeather
	if feather == 0 {
		feather = 50
	}
	vStart := float32(0.25 + mid/100*0.6)
	vWidth := float32(0.15 + feather/100*0.7)
	round := float32(p.VignetteRoundness / 100)
	grain := float32(p.Grain / 100 * 0.14)
	gsize := float32(1 + p.GrainSize/25)
	gscale := float32(long) / 1500 // grain keeps its look at any size
	if gscale < 0.3 {
		gscale = 0.3
	}

	parallel(h, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			for x := range w {
				i := y*w + x
				r, g, b := rf[i], gf[i], bf[i]
				l := luma(r, g, b)

				if sat != 1 || vib != 0 {
					s := max(r, g, b) - min(r, g, b)
					k := sat
					if vib != 0 {
						v := vib * (1 - s)
						if hh, _, _ := rgbToHSV(r, g, b); hh > 10 && hh < 50 {
							v *= 0.5 // skin
						}
						k *= 1 + v
					}
					r, g, b = l+(r-l)*k, l+(g-l)*k, l+(b-l)*k
				}

				if hsl || p.Gray {
					hh, s, v := rgbToHSV(clamp01(r), clamp01(g), clamp01(b))
					bi, bj, wj := bandWeights(float64(hh))
					wi := 1 - wj
					at := func(a [8]float64) float32 { return float32(a[bi]*wi + a[bj]*wj) }
					if p.Gray {
						mix := at(p.GrayMix) / 100
						l = clamp01(l * (1 + mix*s*0.8))
						r, g, b = l, l, l
					} else {
						hh += at(p.Hue) * 0.3
						s = clamp01(s * (1 + at(p.Sat)/100))
						v = clamp01(v * (1 + at(p.Lum)/100*0.5*s))
						r, g, b = hsvToRGB(hh, s, v)
					}
					l = luma(r, g, b)
				}

				if grading {
					ws := (1 - l) * (1 - l) * (1 + balance)
					wh := l * l * (1 - balance)
					wm := 4 * l * (1 - l)
					add := func(t tint, wt float32) {
						r += t.r * t.amt * wt
						g += t.g * t.amt * wt
						b += t.b * t.amt * wt
					}
					add(shT, ws)
					add(hiT, wh)
					add(midT, wm)
					add(gloT, 1)
					d := shLum*ws + hiLum*wh + midLum*wm + gloLum
					r, g, b = r+d, g+d, b+d
				}

				if vig != 0 {
					dx := (float32(x)/float32(w) - 0.5) * 2
					dy := (float32(y)/float32(h) - 0.5) * 2
					// Roundness: -1 follows the frame's shape, 1 is a circle.
					ax, ay := float32(1), float32(1)
					if w > h {
						ax = 1 + (float32(w)/float32(h)-1)*(round+1)/2
					} else {
						ay = 1 + (float32(h)/float32(w)-1)*(round+1)/2
					}
					d := float32(math.Sqrt(float64(dx*dx*ax*ax+dy*dy*ay*ay))) / float32(math.Sqrt(float64(ax*ax+ay*ay))) * 1.414
					m := clamp01((d - vStart) / vWidth)
					m = m * m * (3 - 2*m)
					if vig < 0 {
						k := 1 + vig*m*0.85
						r, g, b = r*k, g*k, b*k
					} else {
						k := vig * m * 0.85
						r, g, b = r+(1-r)*k, g+(1-g)*k, b+(1-b)*k
					}
				}

				if grain != 0 {
					n := noise(float32(x)/(gsize*gscale), float32(y)/(gsize*gscale))
					d := n * grain * (0.35 + 2.6*l*(1-l))
					r, g, b = r+d, g+d, b+d
				}

				o := y*out.Stride + x*4
				out.Pix[o] = uint8(clamp01(r)*255 + 0.5)
				out.Pix[o+1] = uint8(clamp01(g)*255 + 0.5)
				out.Pix[o+2] = uint8(clamp01(b)*255 + 0.5)
				out.Pix[o+3] = img.Pix[y*img.Stride+x*4+3]
			}
		}
	})
	return out
}

// noise is smooth value noise in -0.5..0.5, the same for the same place.
func noise(x, y float32) float32 {
	xi, yi := int32(math.Floor(float64(x))), int32(math.Floor(float64(y)))
	fx, fy := x-float32(xi), y-float32(yi)
	fx, fy = fx*fx*(3-2*fx), fy*fy*(3-2*fy)
	a, b := hash(xi, yi), hash(xi+1, yi)
	c, d := hash(xi, yi+1), hash(xi+1, yi+1)
	return a + (b-a)*fx + (c-a)*fy + (a-b-c+d)*fx*fy - 0.5
}

func hash(x, y int32) float32 {
	h := uint32(x)*374761393 + uint32(y)*668265263
	h = (h ^ (h >> 13)) * 1274126177
	h ^= h >> 16
	return float32(h&0xffff) / 65535
}

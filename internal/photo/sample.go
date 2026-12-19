package photo

import (
	"image"
	"math"
	"sync"
)

var (
	sampleOnce sync.Once
	sampleImg  *image.NRGBA
)

// Sample is Vicent's own sample photo for preset previews, drawn here (so
// it has no license of its own): a landscape at sunset with sky, sun, hills
// and grass, over a strip with a swatch of each HSL band, three skin tones
// and a gray ramp, so a preset's tone, color and white balance all show.
func Sample() *image.NRGBA {
	sampleOnce.Do(func() { sampleImg = drawSample(1500, 1000) })
	return sampleImg
}

func drawSample(w, h int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	scene := h * 82 / 100
	mix := func(a, b [3]float64, t float64) [3]float64 {
		t = math.Max(0, math.Min(1, t))
		return [3]float64{a[0] + (b[0]-a[0])*t, a[1] + (b[1]-a[1])*t, a[2] + (b[2]-a[2])*t}
	}
	set := func(x, y int, c [3]float64) {
		o := y*img.Stride + x*4
		for i := range 3 {
			img.Pix[o+i] = uint8(math.Max(0, math.Min(255, c[i]*255+0.5)))
		}
		img.Pix[o+3] = 255
	}
	skyTop, skyMid, horizon := [3]float64{0.13, 0.27, 0.55}, [3]float64{0.45, 0.62, 0.85}, [3]float64{0.98, 0.72, 0.50}
	sunX, sunY, sunR := 0.68*float64(w), 0.44*float64(scene), 0.045*float64(w)
	ridge := func(x float64, base, amp float64, seed float64) float64 {
		return base + amp*(0.55*math.Sin(x*0.004+seed)+0.3*math.Sin(x*0.011+seed*2.1)+0.15*math.Sin(x*0.031+seed*3.7))
	}
	for y := range scene {
		fy := float64(y) / float64(scene)
		for x := range w {
			fx := float64(x)
			var c [3]float64
			if fy < 0.5 {
				c = mix(skyTop, skyMid, fy/0.5)
			} else {
				c = mix(skyMid, horizon, (fy-0.5)/0.2)
			}
			// The sun and its glow.
			d := math.Hypot(fx-sunX, float64(y)-sunY)
			glow := math.Exp(-d / (sunR * 3))
			c = mix(c, [3]float64{1, 0.85, 0.6}, glow*0.7)
			if d < sunR {
				c = mix(c, [3]float64{1, 0.97, 0.88}, math.Min(1, (sunR-d)/2))
			}
			// Far hills in haze, nearer green hills, then the grass.
			far := ridge(fx, 0.62, 0.05, 1.3) * float64(scene)
			near := ridge(fx, 0.74, 0.06, 4.2) * float64(scene)
			grass := ridge(fx, 0.88, 0.025, 7.7) * float64(scene)
			yy := float64(y)
			switch {
			case yy > grass:
				t := (yy - grass) / (float64(scene) - grass + 1)
				n := float64(hash(int32(x/2), int32(y/2)))*0.08 - 0.04
				c = mix([3]float64{0.36 + n, 0.52 + n, 0.16 + n}, [3]float64{0.16 + n, 0.30 + n, 0.08 + n}, t)
			case yy > near:
				t := (yy - near) / (grass - near + 1)
				c = mix([3]float64{0.30, 0.47, 0.30}, [3]float64{0.18, 0.36, 0.22}, t)
			case yy > far:
				t := (yy - far) / (near - far + 1)
				c = mix([3]float64{0.55, 0.58, 0.72}, [3]float64{0.42, 0.48, 0.62}, t)
			}
			set(x, y, c)
		}
	}
	// The strip: eight bands, three skin tones, then a gray ramp.
	sw := [][3]float64{
		{0.85, 0.15, 0.15}, {0.95, 0.50, 0.10}, {0.95, 0.85, 0.15}, {0.20, 0.65, 0.25},
		{0.15, 0.70, 0.75}, {0.15, 0.30, 0.85}, {0.50, 0.25, 0.75}, {0.85, 0.20, 0.60},
		{0.96, 0.80, 0.69}, {0.82, 0.60, 0.45}, {0.45, 0.30, 0.20},
	}
	rows := h - scene
	top := rows * 62 / 100
	for y := scene; y < h; y++ {
		for x := range w {
			if y-scene < top {
				i := x * len(sw) / w
				set(x, y, sw[i])
			} else {
				v := float64(x) / float64(w-1)
				set(x, y, [3]float64{v, v, v})
			}
		}
	}
	return img
}

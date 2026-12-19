package presets

import (
	"fmt"
	"image"
	"math"
	"sort"
	"strings"
	"sync"

	"github.com/saltbe-dev/vicent/internal/photo"
)

var (
	chartOnce sync.Once
	chart     *image.NRGBA
)

// AutoTags are words for what a preset does, measured on the sample photo
// (so a LUT gets them too), plus what only its settings say (grain,
// vignette, split toning).
func AutoTags(look any) []string {
	chartOnce.Do(func() { chart = photo.Fit(photo.Sample(), 300) })
	before := measure(chart)
	after := measure(render(look, chart))
	var tags []string
	add := func(ok bool, t string) {
		if ok {
			tags = append(tags, t)
		}
	}
	add(after.sat < 0.03, "black and white")
	if after.sat >= 0.03 {
		add(after.warm-before.warm > 0.035, "warm")
		add(after.warm-before.warm < -0.035, "cool")
		add(after.green-before.green > 0.03, "green tint")
		add(after.green-before.green < -0.03, "magenta tint")
		add(after.sat/before.sat > 1.15, "vibrant")
		add(after.sat/before.sat < 0.8, "muted")
	}
	add(after.luma-before.luma > 0.05, "bright")
	add(after.luma-before.luma < -0.05, "dark")
	hc := after.spread/before.spread > 1.15
	if p, ok := look.(photo.Params); ok && p.Contrast >= 25 {
		hc = true
	}
	add(hc, "high contrast")
	add(after.spread/before.spread < 0.87, "low contrast")
	add(after.low-before.low > 0.06, "faded")
	if p, ok := look.(photo.Params); ok {
		add(p.Grain >= 15, "grain")
		add(p.Vignette <= -15, "vignette")
		add(p.Clarity <= -15 || p.Texture <= -20, "soft")
		add(p.Clarity >= 20 || p.Texture >= 20 || p.Dehaze >= 20, "crisp")
		split := p.ShadowSat >= 10 && p.HighlightSat >= 10
		add(split, "split toning")
		add(split && near(p.ShadowHue, 190, 35) && near(p.HighlightHue, 40, 30), "teal and orange")
		add(after.low-before.low > 0.06 && p.Curve != nil, "matte")
	}
	if _, ok := look.(*photo.LUT); ok {
		tags = append(tags, "lut")
	}
	if len(tags) == 0 {
		tags = append(tags, "subtle")
	}
	return tags
}

func near(h, c, w float64) bool {
	d := math.Abs(math.Mod(h-c+540, 360) - 180)
	return d <= w
}

type stats struct{ luma, spread, sat, warm, green, low float64 }

func measure(img *image.NRGBA) stats {
	var s stats
	n := 0
	var lumas []float64
	for y := 0; y < img.Rect.Dy(); y += 2 {
		for x := 0; x < img.Rect.Dx(); x += 2 {
			o := y*img.Stride + x*4
			r, g, b := float64(img.Pix[o])/255, float64(img.Pix[o+1])/255, float64(img.Pix[o+2])/255
			l := 0.2126*r + 0.7152*g + 0.0722*b
			lumas = append(lumas, l)
			s.luma += l
			s.sat += math.Max(r, math.Max(g, b)) - math.Min(r, math.Min(g, b))
			s.warm += r - b
			s.green += g - (r+b)/2
			n++
		}
	}
	f := float64(n)
	s.luma, s.sat, s.warm, s.green = s.luma/f, s.sat/f, s.warm/f, s.green/f
	for _, l := range lumas {
		s.spread += (l - s.luma) * (l - s.luma)
	}
	s.spread = math.Sqrt(s.spread / f)
	sort.Float64s(lumas)
	s.low = lumas[len(lumas)/100]
	return s
}

// Summary is what a Lightroom preset does, one setting a line, for people
// and for the AI.
func Summary(p photo.Params) []string {
	var out []string
	num := func(name string, v float64, unit string) {
		if math.Abs(v) >= 0.005 {
			out = append(out, fmt.Sprintf("%s %s%s", name, signed(v), unit))
		}
	}
	num("Exposure", p.Exposure, " EV")
	num("Contrast", p.Contrast, "")
	num("Highlights", p.Highlights, "")
	num("Shadows", p.Shadows, "")
	num("Whites", p.Whites, "")
	num("Blacks", p.Blacks, "")
	if p.Temperature > 0 {
		out = append(out, fmt.Sprintf("White balance %.0f K", p.Temperature))
	}
	if p.Tint != 0 && p.Temperature > 0 {
		num("Tint", p.Tint, "")
	}
	num("Temperature", p.IncTemperature, "")
	num("Tint", p.IncTint, "")
	num("Texture", p.Texture, "")
	num("Clarity", p.Clarity, "")
	num("Dehaze", p.Dehaze, "")
	num("Vibrance", p.Vibrance, "")
	num("Saturation", p.Saturation, "")
	for i, b := range photo.Bands {
		var parts []string
		for _, x := range []struct {
			n string
			v float64
		}{{"hue", p.Hue[i]}, {"saturation", p.Sat[i]}, {"luminance", p.Lum[i]}} {
			if x.v != 0 && !p.Gray {
				parts = append(parts, x.n+" "+signed(x.v))
			}
		}
		if p.Gray && p.GrayMix[i] != 0 {
			parts = append(parts, "B&W mix "+signed(p.GrayMix[i]))
		}
		if len(parts) > 0 {
			out = append(out, b+": "+strings.Join(parts, ", "))
		}
	}
	if p.Gray {
		out = append(out, "Black and white")
	}
	curve := func(name string, c []photo.Point) {
		if len(c) < 2 {
			return
		}
		changed := false
		for _, pt := range c {
			if math.Abs(pt.X-pt.Y) > 0.5 {
				changed = true
			}
		}
		if !changed {
			return
		}
		var pts []string
		for _, pt := range c {
			pts = append(pts, fmt.Sprintf("%.0f→%.0f", pt.X, pt.Y))
		}
		out = append(out, name+": "+strings.Join(pts, " "))
	}
	curve("Tone curve", p.Curve)
	curve("Red curve", p.CurveR)
	curve("Green curve", p.CurveG)
	curve("Blue curve", p.CurveB)
	num("Curve shadows", p.ParamShadows, "")
	num("Curve darks", p.ParamDarks, "")
	num("Curve lights", p.ParamLights, "")
	num("Curve highlights", p.ParamHighlights, "")
	if p.ShadowSat != 0 {
		out = append(out, fmt.Sprintf("Shadows tinted hue %.0f, saturation %.0f", p.ShadowHue, p.ShadowSat))
	}
	if p.MidSat != 0 {
		out = append(out, fmt.Sprintf("Midtones tinted hue %.0f, saturation %.0f", p.MidHue, p.MidSat))
	}
	if p.HighlightSat != 0 {
		out = append(out, fmt.Sprintf("Highlights tinted hue %.0f, saturation %.0f", p.HighlightHue, p.HighlightSat))
	}
	if p.GlobalSat != 0 {
		out = append(out, fmt.Sprintf("Overall tint hue %.0f, saturation %.0f", p.GlobalHue, p.GlobalSat))
	}
	num("Vignette", p.Vignette, "")
	num("Grain", p.Grain, "")
	if len(out) == 0 {
		out = append(out, "No visible changes")
	}
	return out
}

func signed(v float64) string {
	s := fmt.Sprintf("%+.2f", v)
	s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	return s
}

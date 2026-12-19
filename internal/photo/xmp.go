package photo

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"regexp"
	"strconv"
	"strings"
)

// crsNS is Camera Raw's settings namespace, which Lightroom presets use.
const crsNS = "http://ns.adobe.com/camera-raw-settings/1.0/"

// XMP is a Lightroom or Camera Raw preset (.xmp).
type XMP struct {
	Name   string
	Group  string
	Params Params
	// Unsupported lists what the preset has that the preview does not show
	// (a profile, masks, lens corrections...).
	Unsupported []string
	// Settings is every setting the preset holds, by name, as written.
	Settings map[string]string
}

// ParseXMP reads a preset. A file with no Camera Raw settings is refused.
func ParseXMP(data []byte) (*XMP, error) {
	d := xml.NewDecoder(bytes.NewReader(data))
	d.Strict = false
	x := &XMP{Settings: map[string]string{}}
	curves := map[string][]Point{}
	var stack []string // crs elements open
	var text strings.Builder
	var items []string
	inLi := false
	for {
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, errors.New("not a preset: the file is not valid XMP")
		}
		switch t := tok.(type) {
		case xml.StartElement:
			// Settings inside another (a look's own, a mask's) are kept
			// under that one's name: Look.Name is not the preset's name.
			for _, a := range t.Attr {
				if a.Name.Space == crsNS {
					x.Settings[nested(stack, a.Name.Local)] = a.Value
				}
			}
			if t.Name.Space == crsNS {
				stack = append(stack, t.Name.Local)
				items = nil
				text.Reset()
			} else if t.Name.Local == "li" && len(stack) > 0 {
				inLi = true
				text.Reset()
			}
		case xml.CharData:
			if len(stack) > 0 {
				text.Write(t)
			}
		case xml.EndElement:
			if t.Name.Local == "li" && inLi && len(stack) > 0 {
				items = append(items, strings.TrimSpace(text.String()))
				inLi = false
				text.Reset()
				continue
			}
			if t.Name.Space == crsNS && len(stack) > 0 && stack[len(stack)-1] == t.Name.Local {
				stack = stack[:len(stack)-1]
				name := nested(stack, t.Name.Local)
				switch {
				case strings.HasPrefix(name, "ToneCurve") && len(items) > 0:
					curves[name] = parseCurve(items)
				case len(items) > 0:
					x.Settings[name] = items[0] // Name, Group (rdf:Alt)
				default:
					if v := strings.TrimSpace(text.String()); v != "" {
						x.Settings[name] = v
					}
				}
				items = nil
				text.Reset()
			}
		}
	}
	if len(x.Settings) == 0 && len(curves) == 0 {
		return nil, errors.New("not a Lightroom preset: it has no Camera Raw settings")
	}
	x.Name, x.Group = x.Settings["Name"], x.Settings["Group"]
	x.read(curves)
	return x, nil
}

func nested(stack []string, name string) string {
	if len(stack) > 0 {
		return stack[0] + "." + name
	}
	return name
}

func parseCurve(items []string) []Point {
	var pts []Point
	for _, it := range items {
		a, b, ok := strings.Cut(it, ",")
		if !ok {
			continue
		}
		px, err1 := strconv.ParseFloat(strings.TrimSpace(a), 64)
		py, err2 := strconv.ParseFloat(strings.TrimSpace(b), 64)
		if err1 == nil && err2 == nil && len(pts) < 64 {
			pts = append(pts, Point{max(0, min(255, px)), max(0, min(255, py))})
		}
	}
	if len(pts) < 2 {
		return nil
	}
	return pts
}

func (x *XMP) read(curves map[string][]Point) {
	s := x.Settings
	num := func(names ...string) float64 {
		for _, n := range names {
			if v, ok := s[n]; ok {
				f, err := strconv.ParseFloat(strings.TrimPrefix(strings.TrimSpace(v), "+"), 64)
				if err == nil {
					return f
				}
			}
		}
		return 0
	}
	p := &x.Params
	p.Exposure = num("Exposure2012", "Exposure")
	p.Contrast = num("Contrast2012", "Contrast")
	p.Highlights = num("Highlights2012", "HighlightRecovery")
	p.Shadows = num("Shadows2012", "Shadows")
	p.Whites = num("Whites2012")
	p.Blacks = num("Blacks2012")
	p.Clarity = num("Clarity2012", "Clarity")
	p.Texture = num("Texture")
	p.Dehaze = num("Dehaze")
	p.Vibrance = num("Vibrance")
	p.Saturation = num("Saturation")
	p.Temperature = num("Temperature")
	p.Tint = num("Tint")
	p.IncTemperature = num("IncrementalTemperature")
	p.IncTint = num("IncrementalTint")
	for i, b := range Bands {
		p.Hue[i] = num("HueAdjustment" + b)
		p.Sat[i] = num("SaturationAdjustment" + b)
		p.Lum[i] = num("LuminanceAdjustment" + b)
		p.GrayMix[i] = num("GrayMixer" + b)
	}
	p.Gray = strings.EqualFold(s["ConvertToGrayscale"], "True")
	p.Curve = curves["ToneCurvePV2012"]
	if p.Curve == nil {
		p.Curve = curves["ToneCurve"]
	}
	p.CurveR, p.CurveG, p.CurveB = curves["ToneCurvePV2012Red"], curves["ToneCurvePV2012Green"], curves["ToneCurvePV2012Blue"]
	p.ParamShadows = num("ParametricShadows")
	p.ParamDarks = num("ParametricDarks")
	p.ParamLights = num("ParametricLights")
	p.ParamHighlights = num("ParametricHighlights")
	p.SplitShadows = num("ParametricShadowSplit")
	p.SplitMidtones = num("ParametricMidtoneSplit")
	p.SplitHighlights = num("ParametricHighlightSplit")
	p.ShadowHue = num("SplitToningShadowHue", "ColorGradeShadowHue")
	p.ShadowSat = num("SplitToningShadowSaturation", "ColorGradeShadowSat")
	p.HighlightHue = num("SplitToningHighlightHue", "ColorGradeHighlightHue")
	p.HighlightSat = num("SplitToningHighlightSaturation", "ColorGradeHighlightSat")
	p.Balance = num("SplitToningBalance")
	p.MidHue = num("ColorGradeMidtoneHue")
	p.MidSat = num("ColorGradeMidtoneSat")
	p.MidLum = num("ColorGradeMidtoneLum")
	p.ShadowLum = num("ColorGradeShadowLum")
	p.HighlightLum = num("ColorGradeHighlightLum")
	p.GlobalHue = num("ColorGradeGlobalHue")
	p.GlobalSat = num("ColorGradeGlobalSat")
	p.GlobalLum = num("ColorGradeGlobalLum")
	p.Vignette = num("PostCropVignetteAmount")
	p.VignetteMidpoint = num("PostCropVignetteMidpoint")
	p.VignetteFeather = num("PostCropVignetteFeather")
	p.VignetteRoundness = num("PostCropVignetteRoundness")
	p.Grain = num("GrainAmount")
	p.GrainSize = num("GrainSize")
	p.GrainRoughness = num("GrainFrequency")
	if p.Temperature > 0 && (p.Temperature < 1500 || p.Temperature > 50000) {
		p.Temperature = 0
	}

	add := func(ok bool, what string) {
		if ok {
			x.Unsupported = append(x.Unsupported, what)
		}
	}
	look := s["Look.Name"]
	if look == "" {
		look = s["CameraProfile"]
	}
	add(look != "" && look != "Adobe Standard" && look != "Adobe Color", "the profile "+look)
	add(hasPrefix(s, "Look.Table_") || hasPrefix(s, "Look.RGBTable") || s["RGBTable"] != "", "a color table")
	add(hasPrefix(s, "MaskGroupBased") || hasPrefix(s, "CircularGradientBasedCorrections") || hasPrefix(s, "GradientBasedCorrections") || hasPrefix(s, "PaintBasedCorrections"), "masks")
	add(num("LensProfileEnable") != 0 || num("AutoLateralCA") != 0, "lens corrections")
	add(num("Sharpness") != 0 && num("Sharpness") != 40, "sharpening")
	add(num("LuminanceSmoothing") != 0 || num("ColorNoiseReduction") > 25, "noise reduction")
}

func hasPrefix(m map[string]string, prefix string) bool {
	for k := range m {
		if strings.HasPrefix(k, prefix) {
			return true
		}
	}
	return false
}

// ParseLRTemplate reads an older Lightroom preset (.lrtemplate, a Lua
// table) into the same settings as an .xmp.
func ParseLRTemplate(data []byte) (*XMP, error) {
	src := string(data)
	if !strings.Contains(src, "settings") || !strings.Contains(src, "=") {
		return nil, errors.New("not a Lightroom preset (.lrtemplate)")
	}
	x := &XMP{Settings: map[string]string{}}
	if m := lrTitle.FindStringSubmatch(src); m != nil {
		x.Name = m[1]
	}
	body := src
	if i := strings.Index(src, "settings"); i >= 0 {
		body = src[i:]
	}
	curves := map[string][]Point{}
	for _, m := range lrCurve.FindAllStringSubmatch(body, -1) {
		var nums []string
		for _, f := range strings.Split(m[2], ",") {
			if f = strings.TrimSpace(f); f != "" {
				nums = append(nums, f)
			}
		}
		var items []string
		for i := 0; i+1 < len(nums); i += 2 {
			items = append(items, nums[i]+", "+nums[i+1])
		}
		if c := parseCurve(items); c != nil {
			curves[m[1]] = c
		}
	}
	for _, m := range lrValue.FindAllStringSubmatch(body, -1) {
		v := m[2]
		switch v {
		case "true":
			v = "True"
		case "false":
			v = "False"
		}
		x.Settings[m[1]] = strings.Trim(v, `"`)
	}
	if len(x.Settings) == 0 && len(curves) == 0 {
		return nil, errors.New("not a Lightroom preset: it has no develop settings")
	}
	x.read(curves)
	return x, nil
}

var (
	lrTitle = regexp.MustCompile(`title\s*=\s*(?:ZSTR\s*)?"((?:[^"\\]|\\.)*)"`)
	lrCurve = regexp.MustCompile(`(ToneCurve\w*)\s*=\s*\{([^{}]*)\}`)
	lrValue = regexp.MustCompile(`\b([A-Z]\w*)\s*=\s*(-?\d+(?:\.\d+)?|true|false|"[^"\n]*")`)
)

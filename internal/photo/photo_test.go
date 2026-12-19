package photo

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"os"
	"strings"
	"testing"
	"unicode/utf16"
)

func TestParseXMP(t *testing.T) {
	b, err := os.ReadFile("testdata/warm-film.xmp")
	if err != nil {
		t.Fatal(err)
	}
	x, err := ParseXMP(b)
	if err != nil {
		t.Fatal(err)
	}
	// The look's own name is not the preset's.
	if x.Name != "Warm Film 01" || x.Group != "Vicent Tests" {
		t.Errorf("name %q group %q", x.Name, x.Group)
	}
	p := x.Params
	if p.IncTemperature != 22 || p.IncTint != -4 || p.Exposure != 0.15 || p.Contrast != 28 || p.Highlights != -35 || p.Blacks != -6 {
		t.Errorf("basic: %+v", p)
	}
	if p.Hue[1] != -6 || p.Sat[5] != -25 || p.Lum[1] != 10 || p.Gray {
		t.Errorf("hsl: %v %v %v", p.Hue, p.Sat, p.Lum)
	}
	if len(p.Curve) != 4 || p.Curve[0] != (Point{0, 22}) || p.Curve[3] != (Point{255, 245}) {
		t.Errorf("curve: %v", p.Curve)
	}
	if p.ShadowHue != 200 || p.HighlightSat != 22 || p.Balance != 10 || p.Vignette != -22 || p.Grain != 25 {
		t.Errorf("effects: %+v", p)
	}
	if len(x.Unsupported) != 0 {
		t.Errorf("unsupported: %v", x.Unsupported)
	}
	if _, err := ParseXMP([]byte(`<x:xmpmeta xmlns:x="adobe:ns:meta/"><rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#"/></x:xmpmeta>`)); err == nil {
		t.Error("an XMP without settings")
	}
	if _, err := ParseXMP([]byte("not xml <<<")); err == nil {
		t.Error("not XML")
	}
	// A profile and masks are named as not in the preview.
	y, err := ParseXMP([]byte(`<x:xmpmeta xmlns:x="adobe:ns:meta/"><rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">
<rdf:Description xmlns:crs="http://ns.adobe.com/camera-raw-settings/1.0/" crs:Exposure2012="1">
<crs:Look><rdf:Description crs:Name="Film Look 3"><crs:Parameters><rdf:Description crs:RGBTable="abc"/></crs:Parameters></rdf:Description></crs:Look>
<crs:MaskGroupBasedCorrections><rdf:Seq><rdf:li><rdf:Description crs:LocalExposure2012="0.5"/></rdf:li></rdf:Seq></crs:MaskGroupBasedCorrections>
</rdf:Description></rdf:RDF></x:xmpmeta>`))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(y.Unsupported, "; "); !strings.Contains(got, "Film Look 3") || !strings.Contains(got, "color table") || !strings.Contains(got, "masks") || y.Params.Exposure != 1 {
		t.Errorf("unsupported: %s (%+v)", got, y.Params)
	}
}

func TestParseLRTemplate(t *testing.T) {
	b, err := os.ReadFile("testdata/mono.lrtemplate")
	if err != nil {
		t.Fatal(err)
	}
	x, err := ParseLRTemplate(b)
	if err != nil {
		t.Fatal(err)
	}
	if x.Name != "Mono Punch" || !x.Params.Gray || x.Params.Contrast != 35 || x.Params.GrayMix[5] != -40 || len(x.Params.Curve) != 3 || x.Params.Curve[1] != (Point{128, 120}) {
		t.Errorf("%q %+v", x.Name, x.Params)
	}
	if _, err := ParseLRTemplate([]byte("hello")); err == nil {
		t.Error("not a template")
	}
}

func cube(size int, f func(r, g, b float64) (float64, float64, float64)) string {
	var s strings.Builder
	fmt.Fprintf(&s, "# made in a test\nTITLE \"Test look\"\nLUT_3D_SIZE %d\nDOMAIN_MIN 0 0 0\nDOMAIN_MAX 1 1 1\n", size)
	n := float64(size - 1)
	for b := range size {
		for g := range size {
			for r := range size {
				x, y, z := f(float64(r)/n, float64(g)/n, float64(b)/n)
				fmt.Fprintf(&s, "%.6f %.6f %.6f\n", x, y, z)
			}
		}
	}
	return s.String()
}

func gradient(w, h int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetNRGBA(x, y, color.NRGBA{uint8(x * 255 / (w - 1)), uint8(y * 255 / (h - 1)), uint8((x + y) * 255 / (w + h - 2)), 255})
		}
	}
	return img
}

func maxDiff(a, b *image.NRGBA) int {
	d := 0
	for i := range a.Pix {
		v := int(a.Pix[i]) - int(b.Pix[i])
		d = max(d, v, -v)
	}
	return d
}

func TestCube(t *testing.T) {
	id, err := ParseCube([]byte(cube(17, func(r, g, b float64) (float64, float64, float64) { return r, g, b })))
	if err != nil {
		t.Fatal(err)
	}
	if id.Title != "Test look" || id.Size != 17 || !id.Is3D {
		t.Errorf("%+v", id)
	}
	img := gradient(64, 48)
	if d := maxDiff(id.Apply(img), img); d > 1 {
		t.Errorf("identity LUT changes the picture by %d", d)
	}
	// A linear map is exact with tetrahedral interpolation.
	lin, _ := ParseCube([]byte(cube(5, func(r, g, b float64) (float64, float64, float64) {
		return 0.1 + 0.8*r, 0.5*g + 0.3*b, 1 - b
	})))
	out := lin.Apply(img)
	for _, pt := range []image.Point{{3, 7}, {40, 20}, {63, 47}} {
		c := img.NRGBAAt(pt.X, pt.Y)
		r, g, b := float64(c.R)/255, float64(c.G)/255, float64(c.B)/255
		want := color.NRGBA{uint8(math.Round((0.1 + 0.8*r) * 255)), uint8(math.Round((0.5*g + 0.3*b) * 255)), uint8(math.Round((1 - b) * 255)), 255}
		got := out.NRGBAAt(pt.X, pt.Y)
		if absd(got.R, want.R) > 1 || absd(got.G, want.G) > 1 || absd(got.B, want.B) > 1 {
			t.Errorf("at %v: %v, want %v", pt, got, want)
		}
	}
	// 1D: an inverting curve.
	one, err := ParseCube([]byte("LUT_1D_SIZE 2\n1 1 1\n0 0 0\n"))
	if err != nil {
		t.Fatal(err)
	}
	if c := one.Apply(img).NRGBAAt(0, 0); c.R != 255 {
		t.Errorf("1D: %v", c)
	}
	for _, bad := range []string{"", "LUT_3D_SIZE 2\n0 0 0\n", "LUT_3D_SIZE 1000\n", "LUT_3D_SIZE 2\n" + strings.Repeat("0 0 0\n", 9), "LUT_3D_SIZE 2\n" + strings.Repeat("0 x 0\n", 8), "0 0 0\nLUT_3D_SIZE 2\n"} {
		if _, err := ParseCube([]byte(bad)); err == nil {
			t.Errorf("accepted %.30q", bad)
		}
	}
}

func absd(a, b uint8) int {
	if a > b {
		return int(a - b)
	}
	return int(b - a)
}

// atnWriter builds an action set the way Photoshop writes one.
type atnWriter struct{ bytes.Buffer }

func (w *atnWriter) u32(v uint32) { binary.Write(w, binary.BigEndian, v) }
func (w *atnWriter) unicode(s string) {
	u := utf16.Encode([]rune(s))
	w.u32(uint32(len(u) + 1))
	for _, c := range u {
		binary.Write(w, binary.BigEndian, c)
	}
	w.Write([]byte{0, 0})
}
func (w *atnWriter) ascii(s string) { w.u32(uint32(len(s))); w.WriteString(s) }
func (w *atnWriter) key(k string)   { w.u32(0); w.WriteString(k) }

func (w *atnWriter) step(event, name string, desc bool) {
	w.Write([]byte{0, 1, 0, 0})
	w.WriteString("TEXT")
	w.ascii(event)
	w.ascii(name)
	if !desc {
		w.u32(0)
		return
	}
	w.u32(0xFFFFFFFF)
	w.unicode("")
	w.key("null")
	w.u32(5)
	// A reference, an enum, a unit float, a list of descriptors, a bool.
	w.key("null")
	w.WriteString("obj ")
	w.u32(1)
	w.WriteString("Enmr")
	w.unicode("")
	w.key("Lyr ")
	w.key("Ordn")
	w.key("Trgt")
	w.key("Md  ")
	w.WriteString("enum")
	w.key("BlnM")
	w.key("Scrn")
	w.key("Opct")
	w.WriteString("UntF")
	w.WriteString("#Prc")
	binary.Write(w, binary.BigEndian, 55.0)
	w.key("Adjs")
	w.WriteString("VlLs")
	w.u32(1)
	w.WriteString("Objc")
	w.unicode("")
	w.key("CrvA")
	w.u32(1)
	w.key("Nm  ")
	w.WriteString("TEXT")
	w.unicode("Curve ✓")
	w.key("Dthr")
	w.WriteString("bool")
	w.WriteByte(1)
}

func TestParseATN(t *testing.T) {
	var w atnWriter
	w.u32(16)
	w.unicode("Vicent Looks")
	w.WriteByte(1)
	w.u32(2)
	for i, a := range []struct {
		name  string
		steps [][2]string
	}{{"Soft Glow", [][2]string{{"Dplc", "Duplicate"}, {"GsnB", "Gaussian Blur"}}}, {"Fade · 50%", [][2]string{{"setd", "Set"}}}} {
		binary.Write(&w, binary.BigEndian, uint16(i))
		w.Write([]byte{0, 0, 0, 0})
		w.unicode(a.name)
		w.WriteByte(0)
		w.u32(uint32(len(a.steps)))
		for j, s := range a.steps {
			w.step(s[0], s[1], j == 0)
		}
	}
	set, err := ParseATN(w.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if set.Name != "Vicent Looks" || set.Partial || len(set.Actions) != 2 {
		t.Fatalf("%+v", set)
	}
	if a := set.Actions[0]; a.Name != "Soft Glow" || strings.Join(a.Steps, ",") != "Duplicate,Gaussian Blur" {
		t.Errorf("%+v", a)
	}
	if a := set.Actions[1]; a.Name != "Fade · 50%" || len(a.Steps) != 1 {
		t.Errorf("%+v", a)
	}
	// Cut short: the first action is kept, the set is marked partial.
	cut, err := ParseATN(w.Bytes()[:w.Len()-30])
	if err != nil || !cut.Partial || len(cut.Actions) < 1 {
		t.Errorf("cut: %+v %v", cut, err)
	}
	if _, err := ParseATN([]byte("PK\x03\x04 not an action")); err == nil {
		t.Error("not an action set")
	}
}

func TestDevelop(t *testing.T) {
	img := Fit(Sample(), 300)
	if d := maxDiff(Develop(img, Params{}), img); d > 1 {
		t.Errorf("no settings change the picture by %d", d)
	}
	mean := func(m *image.NRGBA) (r, g, b float64) {
		n := 0.0
		for i := 0; i < len(m.Pix); i += 4 {
			r += float64(m.Pix[i])
			g += float64(m.Pix[i+1])
			b += float64(m.Pix[i+2])
			n++
		}
		return r / n, g / n, b / n
	}
	r0, g0, b0 := mean(img)
	if r, _, b := mean(Develop(img, Params{IncTemperature: 50})); r-b <= r0-b0+5 {
		t.Errorf("warmer: %v %v (was %v %v)", r, b, r0, b0)
	}
	if r, g, b := mean(Develop(img, Params{Exposure: 1})); r+g+b <= r0+g0+b0+30 {
		t.Errorf("brighter: %v", r+g+b)
	}
	gray := Develop(img, Params{Gray: true})
	for i := 0; i < len(gray.Pix); i += 4 * 97 {
		if gray.Pix[i] != gray.Pix[i+1] || gray.Pix[i+1] != gray.Pix[i+2] {
			t.Fatalf("black and white has color at %d", i)
		}
	}
	// Grain is the same each time (cached previews must not change).
	p := Params{Grain: 50, Vignette: -40, Clarity: 30, Curve: []Point{{0, 30}, {255, 230}}, Hue: [8]float64{10, 20}, ShadowHue: 200, ShadowSat: 30}
	if maxDiff(Develop(img, p), Develop(img, p)) != 0 {
		t.Error("the same settings render differently")
	}
}

// A phone's portrait photo: stored sideways, with an EXIF orientation.
func TestOrientation(t *testing.T) {
	var b bytes.Buffer
	jpeg.Encode(&b, gradient(40, 20), nil)
	exif := []byte("Exif\x00\x00MM\x00\x2a\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01\x00\x06\x00\x00\x00\x00\x00\x00")
	seg := append([]byte{0xFF, 0xE1, byte((len(exif) + 2) >> 8), byte(len(exif) + 2)}, exif...)
	data := append(append([]byte{0xFF, 0xD8}, seg...), b.Bytes()[2:]...)
	if o := Orientation(data); o != 6 {
		t.Fatalf("orientation %d", o)
	}
	img, err := Decode(data)
	if err != nil {
		t.Fatal(err)
	}
	if img.Rect.Dx() != 20 || img.Rect.Dy() != 40 {
		t.Errorf("not turned: %v", img.Rect)
	}
	if Orientation(b.Bytes()) != 1 {
		t.Error("no EXIF")
	}

	// A JPEG made from it keeps the EXIF, upright, and still decodes.
	out, _ := JPEG(img, 90)
	kept := KeepEXIF(data, out)
	if !bytes.Contains(kept, []byte("Exif\x00\x00MM")) || Orientation(kept) != 1 {
		t.Errorf("EXIF not kept upright: orientation %d", Orientation(kept))
	}
	if again, err := Decode(kept); err != nil || again.Rect.Dx() != 20 {
		t.Errorf("kept: %v %v", err, again.Rect)
	}
	if Orientation(data) != 6 {
		t.Error("the source changed")
	}
	if got := KeepEXIF(b.Bytes(), out); !bytes.Equal(got, out) {
		t.Error("EXIF made up")
	}
}

// A PNG that says it is 20000 × 20000 is refused before it is decoded.
func TestDecodeLimit(t *testing.T) {
	var b bytes.Buffer
	b.WriteString("\x89PNG\r\n\x1a\n")
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr, 20000)
	binary.BigEndian.PutUint32(ihdr[4:], 20000)
	ihdr[8], ihdr[9] = 8, 6
	binary.Write(&b, binary.BigEndian, uint32(13))
	chunk := append([]byte("IHDR"), ihdr...)
	b.Write(chunk)
	binary.Write(&b, binary.BigEndian, crc32.ChecksumIEEE(chunk))
	if _, err := Decode(b.Bytes()); err == nil || !strings.Contains(err.Error(), "too big") {
		t.Errorf("huge PNG: %v", err)
	}
	if _, err := Decode([]byte("hello")); err != ErrFormat {
		t.Errorf("not a photo: %v", err)
	}
}

package pptx

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"image"
	"image/png"
	"io"
	"path"
	"regexp"
	"strings"
	"testing"
	"time"
)

func tinyPNG() []byte {
	var b bytes.Buffer
	png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 4, 4)))
	return b.Bytes()
}

// The package is complete: every part has a content type, every
// relationship points at a part, every XML part is well formed.
func TestDeck(t *testing.T) {
	slides := []Slide{
		{PNG: tinyPNG(), Width: 1920, Height: 1080, Texts: []Text{
			{X: 100, Y: 80, W: 600, H: 60, Text: "Quarterly <review> & “plans”", Size: 48, LineHeight: 56, Color: "18181b", Bold: true, Align: "left", Font: `"Inter", ui-sans-serif, sans-serif`, OneLine: true},
			{X: 100, Y: 200, W: 800, H: 120, Text: "Line one\nLine two\x00\x07", Size: 24, Color: "#E11D48", Alpha: 0.5, Align: "center", Font: "system-ui, sans-serif"},
		}},
		{PNG: tinyPNG(), Width: 390, Height: 844},
	}
	var buf bytes.Buffer
	if err := Write(&buf, "Deck & co", slides, time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	z, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	if z.File[0].Name != "[Content_Types].xml" {
		t.Errorf("first part: %s", z.File[0].Name)
	}
	parts := map[string]string{}
	for _, f := range z.File {
		r, _ := f.Open()
		b, _ := io.ReadAll(r)
		parts[f.Name] = string(b)
	}
	types := parts["[Content_Types].xml"]
	for name, content := range parts {
		if strings.HasSuffix(name, ".xml") || strings.HasSuffix(name, ".rels") {
			d := xml.NewDecoder(strings.NewReader(content))
			for {
				if _, err := d.Token(); err == io.EOF {
					break
				} else if err != nil {
					t.Fatalf("%s: %v", name, err)
				}
			}
		}
		ext := path.Ext(name)
		if name != "[Content_Types].xml" && !strings.Contains(types, `PartName="/`+name+`"`) && !strings.Contains(types, `Extension="`+strings.TrimPrefix(ext, ".")+`"`) {
			t.Errorf("no content type for %s", name)
		}
		if strings.HasSuffix(name, ".rels") {
			base := path.Dir(path.Dir(name))
			for _, m := range regexp.MustCompile(`Target="([^"]+)"`).FindAllStringSubmatch(content, -1) {
				target := path.Clean(path.Join(base, m[1]))
				if _, ok := parts[target]; !ok {
					t.Errorf("%s points at a missing %s", name, target)
				}
			}
		}
	}
	for _, m := range regexp.MustCompile(`PartName="/([^"]+)"`).FindAllStringSubmatch(types, -1) {
		if _, ok := parts[m[1]]; !ok {
			t.Errorf("content type for a missing part %s", m[1])
		}
	}
	pres := parts["ppt/presentation.xml"]
	if !strings.Contains(pres, `<p:sldSz cx="18288000" cy="10287000"/>`) || strings.Count(pres, "<p:sldId ") != 2 {
		t.Errorf("presentation: %s", pres)
	}
	s1 := parts["ppt/slides/slide1.xml"]
	for _, want := range []string{
		`<a:t>Quarterly &lt;review&gt; &amp; “plans”</a:t>`,
		`sz="3600" b="1"`, // 48px is 36pt
		`<a:latin typeface="Inter"/>`,
		`wrap="none"`,
		`<a:spcPts val="4200"/>`,
		`<a:t>Line one</a:t>`, `<a:t>Line two</a:t>`,
		`<a:srgbClr val="E11D48"><a:alpha val="50000"/>`,
		`algn="ctr"`,
	} {
		if !strings.Contains(s1, want) {
			t.Errorf("slide 1 lacks %s", want)
		}
	}
	if strings.Contains(s1, "typeface=\"system-ui\"") {
		t.Error("a generic family as a font")
	}
	// The phone frame is fitted into the 16:9 slide, centered.
	s2 := parts["ppt/slides/slide2.xml"]
	if !regexp.MustCompile(`<a:off x="(\d+)" y="0"/><a:ext cx="\d+" cy="10287000"/>`).MatchString(s2) {
		t.Errorf("slide 2: %s", s2)
	}
	if !strings.Contains(parts["docProps/core.xml"], "<dc:title>Deck &amp; co</dc:title>") {
		t.Error("title")
	}
}

func TestSlideSizeLimits(t *testing.T) {
	var buf bytes.Buffer
	Write(&buf, "x", []Slide{{PNG: tinyPNG(), Width: 8000, Height: 100}}, time.Now())
	z, _ := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	for _, f := range z.File {
		if f.Name == "ppt/presentation.xml" {
			r, _ := f.Open()
			b, _ := io.ReadAll(r)
			m := regexp.MustCompile(`cx="(\d+)" cy="(\d+)"`).FindStringSubmatch(string(b))
			if m == nil || len(m[1]) > 8 || m[1] > "51206400" && len(m[1]) == 8 {
				t.Errorf("slide size: %v", m)
			}
		}
	}
	if err := Write(&buf, "x", nil, time.Now()); err == nil {
		t.Error("no slides")
	}
}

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
			{X: 100, Y: 80, W: 600, H: 60, Baseline: 128, Align: "left", Runs: []Run{
				{Text: "Quarterly <review> & “plans”", Size: 48, Color: "18181b", Bold: true, Font: `"Inter", ui-sans-serif, sans-serif`, Width: 600, Safe: map[string]float64{"Arial": 560}},
			}},
			{X: 100, Y: 200, W: 800, H: 30, Baseline: 224, Align: "center", Runs: []Run{
				{Text: "Line one\x00\x07 ", Size: 24, Color: "#E11D48", Alpha: 0.5, Font: "system-ui, sans-serif"},
				{Text: "bold", Size: 24, Color: "ffffff", Bold: true, Underline: true, Font: "Lora, serif"},
			}},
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
	// Sizes in each part's header, not after its data: LibreOffice does not
	// open a deck with a stored part followed by a data descriptor.
	for _, f := range z.File {
		if f.Flags&0x8 != 0 {
			t.Errorf("%s has a data descriptor", f.Name)
		}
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
		`<a:latin typeface="Arial" pitchFamily="34" charset="0"/>`,
		`<a:latin typeface="Georgia" pitchFamily="18" charset="0"/>`,
		// 40px wider than Arial over 28 characters: 1.43px each, at 0.75pt.
		`spc="107"`,
		`<a:t>Line one </a:t>`, `<a:t>bold</a:t>`, ` u="sng"`,
		`<a:srgbClr val="E11D48"><a:alpha val="50000"/>`,
		`<a:srgbClr val="FFFFFF"/>`,
		`algn="ctr"`, `algn="l"`,
	} {
		if !strings.Contains(s1, want) {
			t.Errorf("slide 1 lacks %s", want)
		}
	}
	// Every line is a box of one line that does not wrap.
	if strings.Count(s1, `wrap="none"`) != 2 || strings.Contains(s1, `wrap="square"`) || strings.Count(s1, "<a:p>") != 2 {
		t.Errorf("lines: %s", s1)
	}
	// The first line's box starts 1.2 em less Arial's descent (0.988 em)
	// above its baseline: 128 - 47.424 = 80.576px, 767,486 EMU.
	if !strings.Contains(s1, `<a:off x="952500" y="767486"/>`) {
		t.Errorf("first line's place: %s", s1)
	}
	if strings.Contains(s1, `typeface="Inter"`) || strings.Contains(s1, `typeface="system-ui"`) || strings.Contains(s1, `typeface="Lora"`) {
		t.Error("a font the viewers may not have")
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

func TestSubstitute(t *testing.T) {
	for list, want := range map[string]string{
		`Inter, ui-sans-serif, system-ui, sans-serif`: "Arial",
		`"Playfair Display", serif`:                   "Georgia",
		`Lora`:                                        "Georgia",
		`"JetBrains Mono", monospace`:                 "Courier New",
		`ui-monospace, Menlo`:                         "Courier New",
		`Verdana, sans-serif`:                         "Verdana",
		`"Times New Roman", serif`:                    "Times New Roman",
		`"Brand Font", Georgia`:                       "Georgia",
		`"Open Sans", serif`:                          "Arial",
		`Helvetica Neue, Arial`:                       "Arial",
		`Fancy`:                                       "Arial",
		``:                                            "Arial",
	} {
		if got := Substitute(list).Name; got != want {
			t.Errorf("Substitute(%q) = %s, want %s", list, got, want)
		}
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

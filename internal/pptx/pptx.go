// Package pptx writes a PowerPoint deck (Office Open XML) from rendered
// frames: each slide is the frame as a picture, with the text Vicent could
// map laid over it as editable text boxes (the picture is taken with that
// text hidden, so it is not there twice).
package pptx

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"encoding/xml"
	"fmt"
	"hash/crc32"
	"io"
	"math"
	"strings"
	"time"
	"unicode/utf8"
)

// Slide is one frame.
type Slide struct {
	// PNG is the frame's picture, without the texts below.
	PNG []byte
	// Width and Height are the frame's size in CSS pixels.
	Width, Height int
	Texts         []Text
}

// Text is one line of text on the frame, in CSS pixels, as the browser laid
// it out. It goes in a box of its own, wider than the line and with a font
// size that fits it, so it stays one line even in viewers that wrap every
// box (Quick Look, Keynote) and nothing moves onto what is below it.
type Text struct {
	X, Y, W, H float64
	Baseline   float64 // where the line's baseline is
	Align      string  // left, center or right: where the text sits if its font is wider or narrower
	Runs       []Run
}

// Run is a stretch of a line in one style.
type Run struct {
	Text      string
	Size      float64 // font size, px
	Color     string  // rrggbb
	Alpha     float64 // 0..1
	Bold      bool
	Italic    bool
	Underline bool
	Strike    bool
	Font      string  // the CSS font-family list
	Width     float64 // px, as laid out
	// Safe is the run's width in each common font the browser had, by
	// name: with it the run is spaced to keep its width in that font.
	Safe map[string]float64
}

const (
	// Slack is the room a text box has beyond its line's width on the page
	// (a share of it; at least one em).
	Slack = 0.2
	// unknownWidth is how much wider than on the page a run is taken to be
	// when the browser could not measure it in the deck's font.
	unknownWidth = 1.15

	emuPerPx = 9525     // 914400 EMU per inch, 96 px per inch
	maxEMU   = 51206400 // PowerPoint's largest slide side (56 in)
	minEMU   = 914400   // and smallest (1 in)
)

// Write writes the deck. The slide size is the first slide's; other sizes
// are fitted into it, centered.
func Write(w io.Writer, title string, slides []Slide, now time.Time) error {
	if len(slides) == 0 {
		return fmt.Errorf("no slides")
	}
	sw, sh := float64(slides[0].Width)*emuPerPx, float64(slides[0].Height)*emuPerPx
	if k := math.Min(maxEMU/sw, maxEMU/sh); k < 1 {
		sw, sh = sw*k, sh*k
	}
	if k := math.Max(minEMU/sw, minEMU/sh); k > 1 {
		sw, sh = sw*k, sh*k
	}
	// A very long frame: the slide keeps within both limits, and the
	// picture is fitted into it.
	cx, cy := int64(min(maxEMU, sw)), int64(min(maxEMU, sh))

	z := zip.NewWriter(w)
	put := func(name, content string) error { return entry(z, name, []byte(content), true, now) }
	putBytes := func(name string, b []byte) error { return entry(z, name, b, false, now) }

	var types, presRels, sldIDs strings.Builder
	for i := range slides {
		n := i + 1
		fmt.Fprintf(&types, `<Override PartName="/ppt/slides/slide%d.xml" ContentType="application/vnd.openxmlformats-officedocument.presentationml.slide+xml"/>`, n)
		fmt.Fprintf(&presRels, `<Relationship Id="rId%d" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/slide" Target="slides/slide%d.xml"/>`, n+5, n)
		fmt.Fprintf(&sldIDs, `<p:sldId id="%d" r:id="rId%d"/>`, 255+n, n+5)
	}
	files := []struct{ name, content string }{
		{"[Content_Types].xml", header + `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">` +
			`<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>` +
			`<Default Extension="xml" ContentType="application/xml"/>` +
			`<Default Extension="png" ContentType="image/png"/>` +
			`<Override PartName="/ppt/presentation.xml" ContentType="application/vnd.openxmlformats-officedocument.presentationml.presentation.main+xml"/>` +
			`<Override PartName="/ppt/slideMasters/slideMaster1.xml" ContentType="application/vnd.openxmlformats-officedocument.presentationml.slideMaster+xml"/>` +
			`<Override PartName="/ppt/slideLayouts/slideLayout1.xml" ContentType="application/vnd.openxmlformats-officedocument.presentationml.slideLayout+xml"/>` +
			`<Override PartName="/ppt/theme/theme1.xml" ContentType="application/vnd.openxmlformats-officedocument.theme+xml"/>` +
			`<Override PartName="/ppt/presProps.xml" ContentType="application/vnd.openxmlformats-officedocument.presentationml.presProps+xml"/>` +
			`<Override PartName="/ppt/viewProps.xml" ContentType="application/vnd.openxmlformats-officedocument.presentationml.viewProps+xml"/>` +
			`<Override PartName="/ppt/tableStyles.xml" ContentType="application/vnd.openxmlformats-officedocument.presentationml.tableStyles+xml"/>` +
			`<Override PartName="/docProps/core.xml" ContentType="application/vnd.openxmlformats-package.core-properties+xml"/>` +
			`<Override PartName="/docProps/app.xml" ContentType="application/vnd.openxmlformats-officedocument.extended-properties+xml"/>` +
			types.String() + `</Types>`},
		{"_rels/.rels", header + `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
			`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="ppt/presentation.xml"/>` +
			`<Relationship Id="rId2" Type="http://schemas.openxmlformats.org/package/2006/relationships/metadata/core-properties" Target="docProps/core.xml"/>` +
			`<Relationship Id="rId3" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/extended-properties" Target="docProps/app.xml"/>` +
			`</Relationships>`},
		{"docProps/core.xml", header + `<cp:coreProperties xmlns:cp="http://schemas.openxmlformats.org/package/2006/metadata/core-properties" xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:dcterms="http://purl.org/dc/terms/" xmlns:dcmitype="http://purl.org/dc/dcmitype/" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">` +
			`<dc:title>` + esc(title) + `</dc:title><dc:creator>Vicent</dc:creator>` +
			`<dcterms:created xsi:type="dcterms:W3CDTF">` + now.UTC().Format(time.RFC3339) + `</dcterms:created>` +
			`<dcterms:modified xsi:type="dcterms:W3CDTF">` + now.UTC().Format(time.RFC3339) + `</dcterms:modified>` +
			`</cp:coreProperties>`},
		{"docProps/app.xml", header + `<Properties xmlns="http://schemas.openxmlformats.org/officeDocument/2006/extended-properties" xmlns:vt="http://schemas.openxmlformats.org/officeDocument/2006/docPropsVTypes">` +
			fmt.Sprintf(`<Application>Vicent</Application><Slides>%d</Slides>`, len(slides)) + `</Properties>`},
		{"ppt/presentation.xml", header + `<p:presentation ` + ns + ` saveSubsetFonts="1">` +
			`<p:sldMasterIdLst><p:sldMasterId id="2147483648" r:id="rId1"/></p:sldMasterIdLst>` +
			`<p:sldIdLst>` + sldIDs.String() + `</p:sldIdLst>` +
			fmt.Sprintf(`<p:sldSz cx="%d" cy="%d"/>`, cx, cy) +
			`<p:notesSz cx="6858000" cy="9144000"/>` +
			`</p:presentation>`},
		{"ppt/_rels/presentation.xml.rels", header + `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
			`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/slideMaster" Target="slideMasters/slideMaster1.xml"/>` +
			`<Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/presProps" Target="presProps.xml"/>` +
			`<Relationship Id="rId3" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/viewProps" Target="viewProps.xml"/>` +
			`<Relationship Id="rId4" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/theme" Target="theme/theme1.xml"/>` +
			`<Relationship Id="rId5" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/tableStyles" Target="tableStyles.xml"/>` +
			presRels.String() + `</Relationships>`},
		{"ppt/presProps.xml", header + `<p:presentationPr ` + ns + `/>`},
		{"ppt/viewProps.xml", header + `<p:viewPr ` + ns + `/>`},
		{"ppt/tableStyles.xml", header + `<a:tblStyleLst xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" def="{5C22544A-7EE6-4342-B048-85BDC9FD1C3A}"/>`},
		{"ppt/slideMasters/slideMaster1.xml", header + `<p:sldMaster ` + ns + `>` +
			`<p:cSld><p:bg><p:bgRef idx="1001"><a:schemeClr val="bg1"/></p:bgRef></p:bg>` + emptyTree + `</p:cSld>` +
			`<p:clrMap bg1="lt1" tx1="dk1" bg2="lt2" tx2="dk2" accent1="accent1" accent2="accent2" accent3="accent3" accent4="accent4" accent5="accent5" accent6="accent6" hlink="hlink" folHlink="folHlink"/>` +
			`<p:sldLayoutIdLst><p:sldLayoutId id="2147483649" r:id="rId1"/></p:sldLayoutIdLst>` +
			`<p:txStyles><p:titleStyle>` + lvl1 + `</p:titleStyle><p:bodyStyle>` + lvl1 + `</p:bodyStyle><p:otherStyle>` + lvl1 + `</p:otherStyle></p:txStyles>` +
			`</p:sldMaster>`},
		{"ppt/slideMasters/_rels/slideMaster1.xml.rels", header + `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
			`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/slideLayout" Target="../slideLayouts/slideLayout1.xml"/>` +
			`<Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/theme" Target="../theme/theme1.xml"/>` +
			`</Relationships>`},
		{"ppt/slideLayouts/slideLayout1.xml", header + `<p:sldLayout ` + ns + ` type="blank" preserve="1">` +
			`<p:cSld name="Blank">` + emptyTree + `</p:cSld><p:clrMapOvr><a:masterClrMapping/></p:clrMapOvr></p:sldLayout>`},
		{"ppt/slideLayouts/_rels/slideLayout1.xml.rels", header + `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
			`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/slideMaster" Target="../slideMasters/slideMaster1.xml"/>` +
			`</Relationships>`},
		{"ppt/theme/theme1.xml", header + theme},
	}
	for _, f := range files {
		if err := put(f.name, f.content); err != nil {
			return err
		}
	}
	for i, s := range slides {
		n := i + 1
		if err := putBytes(fmt.Sprintf("ppt/media/image%d.png", n), s.PNG); err != nil {
			return err
		}
		if err := put(fmt.Sprintf("ppt/slides/slide%d.xml", n), slideXML(s, cx, cy)); err != nil {
			return err
		}
		if err := put(fmt.Sprintf("ppt/slides/_rels/slide%d.xml.rels", n), header+`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`+
			`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/slideLayout" Target="../slideLayouts/slideLayout1.xml"/>`+
			fmt.Sprintf(`<Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/image" Target="../media/image%d.png"/>`, n)+
			`</Relationships>`); err != nil {
			return err
		}
	}
	return z.Close()
}

// entry writes one part with its sizes and checksum in its header: Go's
// streaming entries put them after the data instead, and some readers
// (LibreOffice among them) then cannot open the deck.
func entry(z *zip.Writer, name string, data []byte, deflate bool, now time.Time) error {
	h := &zip.FileHeader{Name: name, Method: zip.Store, Modified: now,
		CRC32: crc32.ChecksumIEEE(data), UncompressedSize64: uint64(len(data))}
	body := data
	if deflate {
		var b bytes.Buffer
		fw, err := flate.NewWriter(&b, flate.DefaultCompression)
		if err != nil {
			return err
		}
		fw.Write(data)
		if err := fw.Close(); err != nil {
			return err
		}
		h.Method, body = zip.Deflate, b.Bytes()
	}
	h.CompressedSize64 = uint64(len(body))
	w, err := z.CreateRaw(h)
	if err != nil {
		return err
	}
	_, err = w.Write(body)
	return err
}

// slideXML is one slide: the picture fitted into the slide, then the texts
// at the same scale.
func slideXML(s Slide, cx, cy int64) string {
	k := math.Min(float64(cx)/float64(s.Width), float64(cy)/float64(s.Height)) // EMU per px
	ox := (float64(cx) - float64(s.Width)*k) / 2
	oy := (float64(cy) - float64(s.Height)*k) / 2
	at := func(x, y float64) (int64, int64) { return int64(ox + x*k), int64(oy + y*k) }
	var b strings.Builder
	b.WriteString(header + `<p:sld ` + ns + `><p:cSld><p:spTree>` + treeProps)
	x, y := at(0, 0)
	fmt.Fprintf(&b, `<p:pic><p:nvPicPr><p:cNvPr id="2" name="Frame"/><p:cNvPicPr><a:picLocks noChangeAspect="1"/></p:cNvPicPr><p:nvPr/></p:nvPicPr>`+
		`<p:blipFill><a:blip r:embed="rId2"/><a:stretch><a:fillRect/></a:stretch></p:blipFill>`+
		`<p:spPr><a:xfrm><a:off x="%d" y="%d"/><a:ext cx="%d" cy="%d"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></p:spPr></p:pic>`,
		x, y, int64(float64(s.Width)*k), int64(float64(s.Height)*k))
	pt := k / emuPerPx * 0.75 // points per CSS pixel on this slide
	id := 3
	for _, t := range s.Texts {
		if len(t.Runs) == 0 || t.W <= 0 || t.H <= 0 {
			continue
		}
		// How wide the line is in the deck's fonts. Wider than on the page,
		// it gets a smaller size: Quick Look and Keynote wrap every box, so
		// a line that does not fit would break onto what is below it.
		natural, known := 0.0, true
		for _, r := range t.Runs {
			if w, ok := r.Safe[Substitute(r.Font).Name]; ok && w > 0 {
				natural += w
			} else {
				natural += r.Width * unknownWidth
				known = false
			}
		}
		fit := 1.0
		if natural > t.W && natural > 0 {
			fit = t.W / natural * 0.98
		}
		var runs strings.Builder
		big, ascent := 0.0, 0.0
		for _, r := range t.Runs {
			text := strings.ReplaceAll(clean(r.Text), "\n", " ")
			if text == "" {
				continue
			}
			f := Substitute(r.Font)
			size := r.Size * fit
			if size > big {
				big, ascent = size, f.Baseline()
			}
			sz := clampInt(int(math.Round(size*pt*100)), 100, 400000)
			fmt.Fprintf(&runs, `<a:r><a:rPr lang="en-US" sz="%d" b="%d" i="%d"`, sz, boolInt(r.Bold), boolInt(r.Italic))
			if r.Underline {
				runs.WriteString(` u="sng"`)
			}
			if r.Strike {
				runs.WriteString(` strike="sngStrike"`)
			}
			// A line narrower in the deck's font is spaced out to the page's
			// width, so the next run starts where it did; viewers that
			// ignore the spacing only show it a little narrower.
			if w, ok := r.Safe[f.Name]; ok && known && fit == 1 && w > 0 && r.Width > w {
				n := float64(utf8.RuneCountInString(text))
				extra := math.Min(r.Size*0.25, (r.Width-w)/n)
				if spc := int(math.Round(extra * pt * 100)); spc != 0 {
					fmt.Fprintf(&runs, ` spc="%d"`, clampInt(spc, 0, 400000))
				}
			}
			runs.WriteString(` dirty="0">`)
			color := strings.ToUpper(strings.TrimPrefix(r.Color, "#"))
			if len(color) != 6 || strings.Trim(color, "0123456789ABCDEF") != "" {
				color = "000000"
			}
			if r.Alpha > 0 && r.Alpha < 1 {
				fmt.Fprintf(&runs, `<a:solidFill><a:srgbClr val="%s"><a:alpha val="%d"/></a:srgbClr></a:solidFill>`, color, int(r.Alpha*100000))
			} else {
				fmt.Fprintf(&runs, `<a:solidFill><a:srgbClr val="%s"/></a:solidFill>`, color)
			}
			fmt.Fprintf(&runs, `<a:latin typeface="%s" pitchFamily="%d" charset="0"/><a:cs typeface="%s" pitchFamily="%d" charset="0"/>`, esc(f.Name), f.Pitch, esc(f.Name), f.Pitch)
			runs.WriteString(`</a:rPr><a:t>` + esc(text) + `</a:t></a:r>`)
		}
		if runs.Len() == 0 {
			continue
		}
		algn := map[string]string{"center": "ctr", "right": "r"}[t.Align]
		if algn == "" {
			algn = "l"
		}
		// The box starts where the deck's font puts its baseline on the
		// page's. It is wider than the line (room on the side the text
		// grows to), and shrinks its text if a viewer still finds it short.
		top := t.Y
		if t.Baseline > 0 && ascent > 0 {
			top = t.Baseline - ascent*big
		}
		slack := math.Max(t.W*Slack, big)
		x := t.X
		switch algn {
		case "ctr":
			x -= slack / 2
		case "r":
			x -= slack
		}
		h := math.Max(t.H, t.Baseline-top+big*0.3)
		px, py := at(x, top)
		fmt.Fprintf(&b, `<p:sp><p:nvSpPr><p:cNvPr id="%d" name="Text %d"/><p:cNvSpPr txBox="1"/><p:nvPr/></p:nvSpPr>`+
			`<p:spPr><a:xfrm><a:off x="%d" y="%d"/><a:ext cx="%d" cy="%d"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom><a:noFill/></p:spPr>`+
			`<p:txBody><a:bodyPr wrap="square" lIns="0" tIns="0" rIns="0" bIns="0" rtlCol="0" anchor="t"><a:normAutofit/></a:bodyPr><a:lstStyle/>`+
			`<a:p><a:pPr algn="%s"><a:lnSpc><a:spcPct val="100000"/></a:lnSpc><a:spcBef><a:spcPts val="0"/></a:spcBef><a:spcAft><a:spcPts val="0"/></a:spcAft></a:pPr>%s</a:p></p:txBody></p:sp>`,
			id, id-2, px, py, int64((t.W+slack)*k), int64(h*k), algn, runs.String())
		id++
	}
	b.WriteString(`</p:spTree></p:cSld><p:clrMapOvr><a:masterClrMapping/></p:clrMapOvr></p:sld>`)
	return b.String()
}

// clean keeps only what XML 1.0 allows.
func clean(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' || (r >= 0x20 && r != 0xFFFE && r != 0xFFFF && !(r >= 0xD800 && r <= 0xDFFF)) {
			return r
		}
		return -1
	}, s)
}

func esc(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(clean(s)))
	return b.String()
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func clampInt(v, lo, hi int) int { return max(lo, min(hi, v)) }

const (
	header    = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n"
	ns        = `xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main"`
	treeProps = `<p:nvGrpSpPr><p:cNvPr id="1" name=""/><p:cNvGrpSpPr/><p:nvPr/></p:nvGrpSpPr>` +
		`<p:grpSpPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="0" cy="0"/><a:chOff x="0" y="0"/><a:chExt cx="0" cy="0"/></a:xfrm></p:grpSpPr>`
	emptyTree = `<p:spTree>` + treeProps + `</p:spTree>`
	lvl1      = `<a:lvl1pPr><a:defRPr sz="1800"/></a:lvl1pPr>`
)

package presets

import (
	"archive/zip"
	"bytes"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/saltbe-dev/vicent/internal/photo"
)

func coolCube() []byte {
	var s strings.Builder
	s.WriteString("TITLE \"Blue Hour\"\nLUT_3D_SIZE 9\n")
	for b := range 9 {
		for g := range 9 {
			for r := range 9 {
				fmt.Fprintf(&s, "%.4f %.4f %.4f\n", float64(r)/8*0.85, float64(g)/8*0.95, min(1, float64(b)/8*1.1+0.05))
			}
		}
	}
	return []byte(s.String())
}

func xmp(t *testing.T) []byte {
	b, err := os.ReadFile("../photo/testdata/warm-film.xmp")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func zipOf(files map[string][]byte) []byte {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for n, d := range files {
		w, _ := z.Create(n)
		w.Write(d)
	}
	z.Close()
	return b.Bytes()
}

func TestImportSearchAndKeep(t *testing.T) {
	dir := t.TempDir()
	l, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	warm := xmp(t)
	added, skipped := l.Import("warm-film.xmp", warm)
	if len(added) != 1 || len(skipped) != 0 {
		t.Fatalf("%v %v", added, skipped)
	}
	w := added[0]
	if w.Name != "Warm Film 01" || w.Kind != Lightroom || !w.Preview || w.Group != "Vicent Tests" {
		t.Errorf("%+v", w)
	}
	for _, tag := range []string{"warm", "grain", "vignette", "split toning", "teal and orange"} {
		if !slices.Contains(w.Auto, tag) {
			t.Errorf("auto tags %v lack %q", w.Auto, tag)
		}
	}
	if !slices.Contains(w.Settings, "Contrast +28") || !slices.Contains(w.Settings, "Temperature +22") {
		t.Errorf("settings: %v", w.Settings)
	}
	// The same file again is skipped; a .zip brings the rest, junk aside.
	mono, _ := os.ReadFile("../photo/testdata/mono.lrtemplate")
	added, skipped = l.Import("pack.zip", zipOf(map[string][]byte{
		"pack/Blue Hour.cube":       coolCube(),
		"pack/mono.lrtemplate":      mono,
		"pack/warm-again.xmp":       warm,
		"pack/readme.txt":           []byte("thanks"),
		"__MACOSX/pack/._mono.xmp":  []byte("junk"),
		"pack/broken.cube":          []byte("LUT_3D_SIZE 2\n1 2 3\n"),
		"pack/photoshop/sample.psd": []byte("8BPS"),
	}))
	if len(added) != 2 {
		t.Fatalf("added %v", added)
	}
	reasons := map[string]string{}
	for _, s := range skipped {
		reasons[s.File] = s.Reason
	}
	if !strings.Contains(reasons["warm-again.xmp"], "already") || reasons["broken.cube"] == "" || reasons["sample.psd"] == "" || len(reasons) != 3 {
		t.Errorf("skipped: %v", skipped)
	}
	byName := map[string]Preset{}
	for _, p := range l.List() {
		byName[p.Name] = p
	}
	blue, monoP := byName["Blue Hour"], byName["Mono Punch"]
	if blue.Kind != LUT || !slices.Contains(blue.Auto, "cool") || !slices.Contains(blue.Auto, "lut") {
		t.Errorf("LUT: %+v", blue)
	}
	if !slices.Contains(monoP.Auto, "black and white") || !slices.Contains(monoP.Settings, "Black and white") {
		t.Errorf("mono: %+v", monoP)
	}

	// The AI's words, then a search in Portuguese.
	if _, err := l.Describe(Described{ID: w.ID, Description: "A warm film look with soft highlights, kind to skin.", Tags: []string{"Warm", "film", "portrait", "portrait", " Golden  hour "}}); err != nil {
		t.Fatal(err)
	}
	res := Search(l.List(), "quente, contraste alto, retrato")
	if len(res) == 0 || res[0].ID != w.ID || !slices.Contains(res[0].Matched, "portrait") || !slices.Contains(res[0].Matched, "warm") {
		t.Fatalf("search: %+v", res)
	}
	if r := Search(l.List(), "preto e branco"); len(r) != 1 || r[0].ID != monoP.ID {
		t.Errorf("b&w: %+v", r)
	}
	if r := Search(l.List(), "frio"); len(r) != 1 || r[0].ID != blue.ID {
		t.Errorf("cool: %+v", r)
	}
	if r := Search(l.List(), ""); len(r) != 3 {
		t.Errorf("all: %d", len(r))
	}

	// Previews: rendered once, then from the cache.
	calls := 0
	src := func() (*image.NRGBA, error) { calls++; return photo.Sample(), nil }
	a, err := l.Preview(w.ID, SampleID, 320, src)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := l.Preview(w.ID, SampleID, 320, src)
	if !bytes.Equal(a, b) || calls != 1 {
		t.Errorf("cache: %d renders", calls)
	}
	img, err := photo.Decode(a)
	if err != nil || img.Rect.Dx() != 320 {
		t.Errorf("preview: %v %v", err, img)
	}

	// Kept on disk: a new library reads the same presets.
	l2, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	p, err := l2.Get(w.ID)
	if err != nil || p.Description == "" || !reflect.DeepEqual(p.Tags, []string{"warm", "film", "portrait", "golden hour"}) || p.Described == nil {
		t.Errorf("reopened: %+v %v", p, err)
	}
	if _, err := l2.Render(blue.ID, photo.Fit(photo.Sample(), 64)); err != nil {
		t.Errorf("render after reopening: %v", err)
	}
	if err := l2.Remove(w.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, w.ID)); !os.IsNotExist(err) {
		t.Error("removed preset's files are still there")
	}
	if m, _ := filepath.Glob(filepath.Join(dir, "cache", w.ID+"-*")); len(m) != 0 {
		t.Errorf("its previews are still there: %v", m)
	}
}

func TestTerms(t *testing.T) {
	for q, want := range map[string][]string{
		"quente, contraste alto, retrato": {"warm", "high contrast", "portrait"},
		"retrato quente":                  {"portrait", "warm"},
		"Preto e Branco":                  {"black and white"},
		"warm, high contrast":             {"warm", "high contrast"},
		"pôr do sol dramático":            {"sunset", "dramatic"},
		"":                                nil,
	} {
		if got := Terms(q); !reflect.DeepEqual(got, want) {
			t.Errorf("Terms(%q) = %q, want %q", q, got, want)
		}
	}
}

func TestPrompts(t *testing.T) {
	ps := []Preset{
		{ID: "aaaaaaaaaaaa", Name: "Warm | Film", Kind: Lightroom, Preview: true, Settings: []string{"Contrast +28"}, Auto: []string{"warm"}},
		{ID: "bbbbbbbbbbbb", Name: "Glow", Kind: Action, Settings: []string{"Soft Glow: Duplicate, Gaussian Blur"}},
	}
	d := DescribePrompt(ps)
	if !strings.Contains(d, "id: aaaaaaaaaaaa") || !strings.Contains(d, "picture: aaaaaaaaaaaa.jpg") || strings.Contains(d, "picture: bbbbbbbbbbbb.jpg") || !strings.Contains(d, "Gaussian Blur") {
		t.Errorf("describe prompt: %s", d)
	}
	got, err := ParseDescribed("Here you go:\n```json\n{\"presets\":[{\"id\":\"aaaaaaaaaaaa\",\"description\":\"Warm.\",\"tags\":[\"warm\"]}]}\n```")
	if err != nil || len(got) != 1 || got[0].Description != "Warm." {
		t.Errorf("%v %v", got, err)
	}
	if _, err := ParseDescribed("no json"); err == nil {
		t.Error("no JSON")
	}
	s := SuggestPrompt(ps, "mais quente")
	if !strings.Contains(s, `"mais quente"`) || !strings.Contains(s, "aaaaaaaaaaaa | Warm / Film | lightroom | warm |") {
		t.Errorf("suggest prompt: %s", s)
	}
	sg, err := ParseSuggestion(`{"photo":"A face.","picks":[{"id":"zzz","why":"no"},{"id":"aaaaaaaaaaaa","why":"warm skin"},{"id":"aaaaaaaaaaaa","why":"again"}]}`,
		func(id string) bool { return id == "aaaaaaaaaaaa" })
	if err != nil || len(sg.Picks) != 1 || sg.Picks[0].Why != "warm skin" || sg.Photo != "A face." {
		t.Errorf("%+v %v", sg, err)
	}
}

func TestPhotos(t *testing.T) {
	ps, err := OpenPhotos(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	big, _ := photo.JPEG(photo.Fit(photo.Sample(), 1500), 90)
	p, err := ps.Add("../../trip/IMG_1.jpg", big)
	if err != nil {
		t.Fatal(err)
	}
	if p.Name != "IMG_1.jpg" || p.Width != 1500 {
		t.Errorf("%+v", p)
	}
	if _, err := ps.Add("x.jpg", []byte("nope")); err == nil {
		t.Error("not a photo")
	}
	if err := ps.SetSample(p.ID); err != nil || ps.Sample() != p.ID {
		t.Fatal(err)
	}
	ps2, _ := OpenPhotos(ps.Dir)
	if ps2.Sample() != p.ID || len(ps2.List()) != 1 {
		t.Errorf("reopened: %s %v", ps2.Sample(), ps2.List())
	}
	if _, err := ps2.Work(p.ID); err != nil {
		t.Error(err)
	}
	if err := ps2.SetSample("../etc"); err == nil {
		t.Error("a bad id")
	}
	if err := ps2.Remove(p.ID); err != nil || ps2.Sample() != SampleID {
		t.Errorf("remove: %v %s", err, ps2.Sample())
	}
}

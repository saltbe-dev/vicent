package presets

import (
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/saltbe-dev/vicent/internal/photo"
)

func TestRecipe(t *testing.T) {
	r := Recipe{Amount: 250, Adjust: Adjust{Exposure: 9.123, Contrast: -300, Grain: -5, Vignette: math.NaN()}}.Clean()
	if r.Amount != 100 || r.Adjust.Exposure != 5 || r.Adjust.Contrast != -100 || r.Adjust.Grain != 0 || r.Adjust.Vignette != 0 {
		t.Errorf("not in range: %+v", r)
	}
	if !(Recipe{Amount: 100}).Plain() || (Recipe{Adjust: Adjust{Tint: 1}}).Plain() {
		t.Error("plain")
	}
	name := func(string) string { return "Warm Film" }
	cases := []struct {
		a, b Recipe
		want string
	}{
		{Recipe{}, Recipe{Preset: "p", Amount: 100}, "Preset: Warm Film"},
		{Recipe{Preset: "p", Amount: 100}, Recipe{Preset: "p", Amount: 60}, "Preset strength 60"},
		{Recipe{}, Recipe{Adjust: Adjust{Exposure: 0.5}}, "Exposure +0.50"},
		{Recipe{}, Recipe{Adjust: Adjust{Shadows: 20, Temp: -15}}, "Shadows +20, Temperature -15"},
		{Recipe{}, Recipe{Adjust: Adjust{Shadows: 20, Temp: -15, Grain: 30}}, "Shadows +20, Temperature -15 and 1 more"},
		{Recipe{Preset: "p", Adjust: Adjust{Grain: 3}}, Recipe{}, "Reset"},
		{Recipe{Preset: "p"}, Recipe{Adjust: Adjust{Grain: 3}}, "No preset, Grain +3"},
	}
	for _, c := range cases {
		if got := Label(c.a, c.b, name); got != c.want {
			t.Errorf("%+v → %+v: %q, want %q", c.a, c.b, got, c.want)
		}
	}
}

func TestDevelopRecipe(t *testing.T) {
	l, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	added, _ := l.Import("blue.cube", coolCube())
	img := photo.Fit(photo.Sample(), 200)
	before := append([]uint8(nil), img.Pix...)
	mean := func(m []uint8, c int) float64 {
		s := 0.0
		for i := c; i < len(m); i += 4 {
			s += float64(m[i])
		}
		return s / float64(len(m)/4)
	}
	full, _ := l.Develop(img, "k", Recipe{Preset: added[0].ID, Amount: 100})
	half, _ := l.Develop(img, "k", Recipe{Preset: added[0].ID, Amount: 50})
	none, _ := l.Develop(img, "k", Recipe{Preset: added[0].ID, Amount: 0})
	r0, rh, rf := mean(img.Pix, 0), mean(half.Pix, 0), mean(full.Pix, 0)
	if !(rf < rh && rh < r0) || math.Abs(rh-(r0+rf)/2) > 1 {
		t.Errorf("strength: red %.1f, %.1f at half, %.1f at full", r0, rh, rf)
	}
	if mean(none.Pix, 0) != r0 {
		t.Error("strength 0 changed the photo")
	}
	bright, _ := l.Develop(img, "k", Recipe{Adjust: Adjust{Exposure: 1}})
	if mean(bright.Pix, 1) <= mean(img.Pix, 1)+10 {
		t.Error("exposure did nothing")
	}
	if string(before) != string(img.Pix) {
		t.Error("the source picture changed")
	}
	// A preset removed since is left out.
	l.Remove(added[0].ID)
	gone, err := l.Develop(img, "k", Recipe{Preset: added[0].ID, Amount: 100})
	if err != nil || mean(gone.Pix, 0) != r0 {
		t.Errorf("removed preset: %v", err)
	}
}

func TestHistory(t *testing.T) {
	ps, err := OpenPhotos(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	name := func(string) string { return "P" }
	h, _ := ps.Edit(SampleID)
	if len(h.States) != 1 || h.Pos != 0 || h.Current() != (Recipe{Amount: 100}) {
		t.Fatalf("new: %+v", h)
	}
	a := Recipe{Adjust: Adjust{Exposure: 0.5}}
	b := Recipe{Adjust: Adjust{Exposure: 0.5, Contrast: 20}}
	ps.SetEdit(SampleID, a, "", name)
	h, _ = ps.SetEdit(SampleID, b, "", name)
	h, _ = ps.SetEdit(SampleID, b, "", name) // the same: no step
	if len(h.States) != 3 || h.States[2].Label != "Contrast +20" {
		t.Fatalf("steps: %+v", h.States)
	}
	h, _ = ps.Goto(SampleID, 1) // undo
	if h.Current().Adjust.Contrast != 0 {
		t.Error("undo")
	}
	h, _ = ps.Goto(SampleID, 2) // redo
	if h.Current().Adjust.Contrast != 20 {
		t.Error("redo")
	}
	ps.Goto(SampleID, 0)
	h, _ = ps.SetEdit(SampleID, Recipe{Adjust: Adjust{Grain: 10}}, "", name)
	if len(h.States) != 2 || h.Pos != 1 {
		t.Errorf("a new step after an undo drops what was undone: %+v", h)
	}
	if _, err := ps.Goto(SampleID, 5); err == nil {
		t.Error("goto out of range")
	}

	h, _ = ps.SaveVersion(SampleID, "  Grainy   look ")
	v := h.Versions[0]
	if v.Name != "Grainy look" || v.Recipe.Adjust.Grain != 10 {
		t.Errorf("version: %+v", v)
	}
	ps.SetEdit(SampleID, Recipe{}, "", name)
	h, _ = ps.UseVersion(SampleID, v.ID)
	if h.Current().Adjust.Grain != 10 || h.States[h.Pos].Label != "Version: Grainy look" {
		t.Errorf("use: %+v", h.States[h.Pos])
	}
	h, _ = ps.Goto(SampleID, h.Pos-1)
	if h.Current().Adjust.Grain != 0 {
		t.Error("using a version is undone like any step")
	}
	ps.RenameVersion(SampleID, v.ID, "Film")
	if _, err := ps.RenameVersion(SampleID, "nope", "x"); err != ErrNoVersion {
		t.Error(err)
	}
	h, _ = ps.RemoveVersion(SampleID, v.ID)
	if len(h.Versions) != 0 {
		t.Error("remove")
	}
	if _, err := ps.Edit("../x"); err != ErrNoPhoto {
		t.Errorf("a path as an id: %v", err)
	}

	// Kept on disk, and bounded.
	ps2, _ := OpenPhotos(ps.Dir)
	for i := range MaxStates + 5 {
		ps2.SetEdit(SampleID, Recipe{Adjust: Adjust{Exposure: float64(i%400) / 100}}, "", name)
	}
	h, _ = ps2.Edit(SampleID)
	if len(h.States) != MaxStates || h.Pos != MaxStates-1 {
		t.Errorf("bounded: %d states, at %d", len(h.States), h.Pos)
	}
}

func TestWriteNew(t *testing.T) {
	dir := t.TempDir()
	mine := filepath.Join(dir, "a.jpg")
	os.WriteFile(mine, []byte("mine"), 0o644)
	w1, err := WriteNew(dir, "a.jpg", []byte("one"))
	if err != nil || filepath.Base(w1.Path) != "a (2).jpg" {
		t.Fatalf("%v %v", w1, err)
	}
	w2, _ := WriteNew(dir, "a.jpg", []byte("two"))
	w3, _ := WriteNew(dir, "b.jpg", []byte("three"))
	if b, _ := os.ReadFile(mine); string(b) != "mine" || filepath.Base(w2.Path) != "a (3).jpg" {
		t.Error("a file was replaced")
	}
	os.WriteFile(w2.Path, []byte("changed by the person"), 0o644)
	os.Remove(w3.Path)
	removed, kept := TakeBack([]Written{w1, w2, w3})
	if removed != 1 || len(kept) != 1 || kept[0] != w2.Path {
		t.Errorf("take back: %d %v", removed, kept)
	}
	if _, err := os.Stat(mine); err != nil {
		t.Error("the person's file went")
	}
	if OutputName("IMG 01.tiff") != "IMG 01.jpg" || OutputName("../..") != "photo.jpg" || OutputName(`a:b?.png`) != "a-b-.jpg" {
		t.Error(OutputName("IMG 01.tiff"), OutputName("../.."), OutputName(`a:b?.png`))
	}
}

func TestCube(t *testing.T) {
	l, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// Nothing: the identity.
	id, err := l.Cube(Recipe{Amount: 100}, 17)
	if err != nil {
		t.Fatal(err)
	}
	for i, v := range id.Data {
		want := float32((i/3)%17) / 16
		switch i % 3 {
		case 1:
			want = float32((i/3/17)%17) / 16
		case 2:
			want = float32(i/3/17/17) / 16
		}
		if math.Abs(float64(v-want)) > 0.003 {
			t.Fatalf("identity at %d: %v, want %v", i, v, want)
		}
	}
	// A preset at half strength, plus exposure: the LUT does on a picture
	// what developing it does (but the spatial adjustments, left out).
	added, _ := l.Import("blue.cube", coolCube())
	r := Recipe{Preset: added[0].ID, Amount: 50, Adjust: Adjust{Exposure: 0.4, Saturation: -20, Vignette: -60, Grain: 50}}
	lut, err := l.Cube(r, CubeSize)
	if err != nil {
		t.Fatal(err)
	}
	img := photo.Fit(photo.Sample(), 160)
	color := r
	color.Adjust.Vignette, color.Adjust.Grain = 0, 0
	want, _ := l.Develop(img, "", color)
	got := lut.Apply(img)
	worst := 0
	for i := range got.Pix {
		d := int(got.Pix[i]) - int(want.Pix[i])
		worst = max(worst, d, -d)
	}
	if worst > 6 {
		t.Errorf("the LUT is off by up to %d", worst)
	}
	// It reads back as a .cube.
	back, err := photo.ParseCube(lut.Cube())
	if err != nil || back.Size != CubeSize || math.Abs(float64(back.Data[100]-lut.Data[100])) > 1e-5 {
		t.Errorf("round trip: %v", err)
	}
}

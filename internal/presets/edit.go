package presets

import (
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/saltbe-dev/vicent/internal/photo"
)

// Adjust are the adjustments a person makes by hand, on Lightroom's scales:
// exposure in stops (-5 to 5), grain 0 to 100, the rest -100 to 100.
// Temperature and Tint are relative (warmer, greener), as for a JPEG.
type Adjust struct {
	Exposure   float64 `json:"exposure,omitempty"`
	Contrast   float64 `json:"contrast,omitempty"`
	Highlights float64 `json:"highlights,omitempty"`
	Shadows    float64 `json:"shadows,omitempty"`
	Whites     float64 `json:"whites,omitempty"`
	Blacks     float64 `json:"blacks,omitempty"`
	Temp       float64 `json:"temp,omitempty"`
	Tint       float64 `json:"tint,omitempty"`
	Vibrance   float64 `json:"vibrance,omitempty"`
	Saturation float64 `json:"saturation,omitempty"`
	Clarity    float64 `json:"clarity,omitempty"`
	Texture    float64 `json:"texture,omitempty"`
	Dehaze     float64 `json:"dehaze,omitempty"`
	Vignette   float64 `json:"vignette,omitempty"`
	Grain      float64 `json:"grain,omitempty"`
}

// adjustField is one adjustment: its name for people, and its range.
type adjustField struct {
	name     string
	lo, hi   float64
	decimals int
	get      func(*Adjust) *float64
}

var adjustFields = []adjustField{
	{"Exposure", -5, 5, 2, func(a *Adjust) *float64 { return &a.Exposure }},
	{"Contrast", -100, 100, 0, func(a *Adjust) *float64 { return &a.Contrast }},
	{"Highlights", -100, 100, 0, func(a *Adjust) *float64 { return &a.Highlights }},
	{"Shadows", -100, 100, 0, func(a *Adjust) *float64 { return &a.Shadows }},
	{"Whites", -100, 100, 0, func(a *Adjust) *float64 { return &a.Whites }},
	{"Blacks", -100, 100, 0, func(a *Adjust) *float64 { return &a.Blacks }},
	{"Temperature", -100, 100, 0, func(a *Adjust) *float64 { return &a.Temp }},
	{"Tint", -100, 100, 0, func(a *Adjust) *float64 { return &a.Tint }},
	{"Vibrance", -100, 100, 0, func(a *Adjust) *float64 { return &a.Vibrance }},
	{"Saturation", -100, 100, 0, func(a *Adjust) *float64 { return &a.Saturation }},
	{"Clarity", -100, 100, 0, func(a *Adjust) *float64 { return &a.Clarity }},
	{"Texture", -100, 100, 0, func(a *Adjust) *float64 { return &a.Texture }},
	{"Dehaze", -100, 100, 0, func(a *Adjust) *float64 { return &a.Dehaze }},
	{"Vignette", -100, 100, 0, func(a *Adjust) *float64 { return &a.Vignette }},
	{"Grain", 0, 100, 0, func(a *Adjust) *float64 { return &a.Grain }},
}

// Params are the adjustments as develop settings.
func (a Adjust) Params() photo.Params {
	return photo.Params{
		Exposure: a.Exposure, Contrast: a.Contrast, Highlights: a.Highlights, Shadows: a.Shadows,
		Whites: a.Whites, Blacks: a.Blacks, IncTemperature: a.Temp, IncTint: a.Tint,
		Vibrance: a.Vibrance, Saturation: a.Saturation, Clarity: a.Clarity, Texture: a.Texture,
		Dehaze: a.Dehaze, Vignette: a.Vignette, Grain: a.Grain,
	}
}

// Recipe is everything done to a photo: a preset at some strength, then the
// adjustments. The photo itself is never changed: the recipe is applied
// each time a picture of it is made.
type Recipe struct {
	Preset string  `json:"preset,omitempty"`
	Amount float64 `json:"amount"` // the preset's strength, 0 to 100
	Adjust Adjust  `json:"adjust"`
}

// Clean keeps a recipe's numbers in their ranges (a NaN becomes 0).
func (r Recipe) Clean() Recipe {
	clampTo := func(v, lo, hi float64, decimals int) float64 {
		if math.IsNaN(v) {
			return 0
		}
		p := math.Pow(10, float64(decimals))
		return math.Round(math.Max(lo, math.Min(hi, v))*p) / p
	}
	for _, f := range adjustFields {
		v := f.get(&r.Adjust)
		*v = clampTo(*v, f.lo, f.hi, f.decimals)
	}
	r.Preset = strings.TrimSpace(r.Preset)
	if r.Preset == "" {
		r.Amount = 100
	}
	r.Amount = clampTo(r.Amount, 0, 100, 0)
	return r
}

// Plain is a recipe that changes nothing.
func (r Recipe) Plain() bool { return r.Preset == "" && r.Adjust == Adjust{} }

// Label says, for a history list, what changed from a to b. name is a
// preset's name.
func Label(a, b Recipe, name func(id string) string) string {
	var parts []string
	if a.Preset != b.Preset {
		if b.Preset == "" {
			parts = append(parts, "No preset")
		} else {
			parts = append(parts, "Preset: "+name(b.Preset))
		}
	} else if a.Amount != b.Amount && b.Preset != "" {
		parts = append(parts, fmt.Sprintf("Preset strength %.0f", b.Amount))
	}
	for _, f := range adjustFields {
		va, vb := *f.get(&a.Adjust), *f.get(&b.Adjust)
		if va != vb {
			parts = append(parts, f.name+" "+signedTo(vb, f.decimals))
		}
	}
	switch {
	case len(parts) == 0:
		return "No change"
	case b.Plain():
		return "Reset"
	case len(parts) > 2:
		return parts[0] + ", " + parts[1] + fmt.Sprintf(" and %d more", len(parts)-2)
	}
	return strings.Join(parts, ", ")
}

func signedTo(v float64, decimals int) string {
	if v == 0 {
		return "0"
	}
	return fmt.Sprintf("%+.*f", decimals, v)
}

// Develop applies a recipe to img (a photo's picture at some size), as a
// new image. key names img (a photo, a size) so the preset's part is kept
// for the next call, when only the adjustments change.
func (l *Library) Develop(img *image.NRGBA, key string, r Recipe) (*image.NRGBA, error) {
	out := img
	if r.Preset != "" && r.Amount > 0 {
		// A preset removed from the library since is left out.
		looked, err := l.looked(img, key, r.Preset)
		switch {
		case err == nil:
			out = blend(img, looked, r.Amount/100)
		case !errors.Is(err, ErrNotFound):
			return nil, err
		}
	}
	if r.Adjust != (Adjust{}) {
		out = photo.Develop(out, r.Adjust.Params())
	}
	if out == img {
		out = photo.NRGBA(img) // the caller may own it
	}
	return out, nil
}

// looked is img with a preset at full strength, from a small cache.
func (l *Library) looked(img *image.NRGBA, key, preset string) (*image.NRGBA, error) {
	p, err := l.Get(preset)
	if err != nil {
		return nil, err
	}
	ck := ""
	if key != "" {
		ck = fmt.Sprintf("%s|%dx%d|%s|%s", key, img.Rect.Dx(), img.Rect.Dy(), preset, p.Hash)
		l.mu.Lock()
		got := l.lookCache[ck]
		l.mu.Unlock()
		if got != nil {
			return got, nil
		}
	}
	out, err := l.Render(preset, img)
	if err != nil {
		return nil, err
	}
	if ck != "" {
		l.mu.Lock()
		if l.lookCache == nil {
			l.lookCache = map[string]*image.NRGBA{}
		}
		if _, ok := l.lookCache[ck]; !ok {
			l.lookOrder = append(l.lookOrder, ck)
		}
		l.lookCache[ck] = out
		for len(l.lookOrder) > 6 {
			delete(l.lookCache, l.lookOrder[0])
			l.lookOrder = l.lookOrder[1:]
		}
		l.mu.Unlock()
	}
	return out, nil
}

// blend is a + (b - a) × k, as a new image.
func blend(a, b *image.NRGBA, k float64) *image.NRGBA {
	if k >= 1 {
		return b
	}
	out := image.NewNRGBA(a.Rect)
	kk := int32(math.Round(k * 256))
	for i := range out.Pix {
		va, vb := int32(a.Pix[i]), int32(b.Pix[i])
		out.Pix[i] = uint8(va + ((vb-va)*kk+128)>>8)
	}
	return out
}

// History is a photo's edits: every state it has been in, which one it is
// in now (undo and redo move along them), and the versions the person
// saved by name.
type History struct {
	States   []State   `json:"states"`
	Pos      int       `json:"pos"`
	Versions []Version `json:"versions"`
}

// State is one step of a photo's history.
type State struct {
	Recipe Recipe    `json:"recipe"`
	Label  string    `json:"label"`
	At     time.Time `json:"at"`
}

// Version is a recipe the person saved by name, to come back to.
type Version struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Recipe  Recipe    `json:"recipe"`
	Created time.Time `json:"created"`
}

// MaxStates bounds a photo's history; the oldest steps go first.
const MaxStates = 300

// Current is the recipe the photo is in now.
func (h History) Current() Recipe { return h.States[h.Pos].Recipe }

// ErrNoVersion is a version that is not there.
var ErrNoVersion = errors.New("no such version")

func (ps *Photos) editFile(id string) (string, error) {
	if id == SampleID {
		return filepath.Join(ps.Dir, SampleID, "edit.json"), nil
	}
	if !ps.exists(id) {
		return "", ErrNoPhoto
	}
	return filepath.Join(ps.Dir, id, "edit.json"), nil
}

// Edit is a photo's history (a new photo has one state: as imported).
func (ps *Photos) Edit(id string) (History, error) {
	ps.editMu.Lock()
	defer ps.editMu.Unlock()
	return ps.readEdit(id)
}

func (ps *Photos) readEdit(id string) (History, error) {
	f, err := ps.editFile(id)
	if err != nil {
		return History{}, err
	}
	var h History
	if b, err := os.ReadFile(f); err == nil {
		if json.Unmarshal(b, &h) != nil {
			h = History{}
		}
	}
	if len(h.States) == 0 {
		h.States = []State{{Recipe: Recipe{}.Clean(), Label: "Original"}}
	}
	h.Pos = max(0, min(h.Pos, len(h.States)-1))
	if h.Versions == nil {
		h.Versions = []Version{}
	}
	return h, nil
}

// change reads a photo's history, lets f change it and saves it.
func (ps *Photos) change(id string, f func(h *History) error) (History, error) {
	ps.editMu.Lock()
	defer ps.editMu.Unlock()
	h, err := ps.readEdit(id)
	if err != nil {
		return h, err
	}
	if err := f(&h); err != nil {
		return h, err
	}
	file, _ := ps.editFile(id)
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return h, err
	}
	b, _ := json.Marshal(h)
	tmp := file + ".tmp" + newID()
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return h, err
	}
	return h, os.Rename(tmp, file)
}

// push makes r the photo's state, after the current one (what was undone
// is dropped, as in any editor). The same recipe again is no step.
func (h *History) push(r Recipe, label string) {
	if h.Current() == r {
		return
	}
	h.States = append(h.States[:h.Pos+1], State{Recipe: r, Label: label, At: time.Now().UTC()})
	if n := len(h.States) - MaxStates; n > 0 {
		h.States = append([]State(nil), h.States[n:]...)
	}
	h.Pos = len(h.States) - 1
}

// SetEdit puts a photo in a new state. name is a preset's name, for the
// step's label; label, when given, is used instead.
func (ps *Photos) SetEdit(id string, r Recipe, label string, name func(string) string) (History, error) {
	r = r.Clean()
	return ps.change(id, func(h *History) error {
		if label == "" {
			label = Label(h.Current(), r, name)
		}
		h.push(r, label)
		return nil
	})
}

// Goto moves along a photo's history: undo is Pos-1, redo Pos+1.
func (ps *Photos) Goto(id string, pos int) (History, error) {
	return ps.change(id, func(h *History) error {
		if pos < 0 || pos >= len(h.States) {
			return errors.New("nothing to undo or redo there")
		}
		h.Pos = pos
		return nil
	})
}

// SaveVersion keeps the photo's current recipe under a name.
func (ps *Photos) SaveVersion(id, name string) (History, error) {
	return ps.change(id, func(h *History) error {
		name = cleanName(name)
		if name == "" {
			name = fmt.Sprintf("Version %d", len(h.Versions)+1)
		}
		if len(h.Versions) >= 100 {
			return errors.New("a photo keeps at most 100 versions: remove one first")
		}
		h.Versions = append(h.Versions, Version{ID: newID(), Name: name, Recipe: h.Current(), Created: time.Now().UTC()})
		return nil
	})
}

// UseVersion puts the photo in a saved version's state (a step that can be
// undone).
func (ps *Photos) UseVersion(id, vid string) (History, error) {
	return ps.change(id, func(h *History) error {
		for _, v := range h.Versions {
			if v.ID == vid {
				h.push(v.Recipe, "Version: "+v.Name)
				return nil
			}
		}
		return ErrNoVersion
	})
}

// RenameVersion renames a saved version.
func (ps *Photos) RenameVersion(id, vid, name string) (History, error) {
	return ps.change(id, func(h *History) error {
		name = cleanName(name)
		if name == "" {
			return errors.New("give the version a name")
		}
		for i := range h.Versions {
			if h.Versions[i].ID == vid {
				h.Versions[i].Name = name
				return nil
			}
		}
		return ErrNoVersion
	})
}

// RemoveVersion forgets a saved version (the photo's state stays).
func (ps *Photos) RemoveVersion(id, vid string) (History, error) {
	return ps.change(id, func(h *History) error {
		for i, v := range h.Versions {
			if v.ID == vid {
				h.Versions = append(h.Versions[:i], h.Versions[i+1:]...)
				return nil
			}
		}
		return ErrNoVersion
	})
}

func cleanName(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > 80 {
		s = strings.ToValidUTF8(s[:80], "")
	}
	return s
}

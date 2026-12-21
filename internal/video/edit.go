package video

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/saltbe-dev/vicent/internal/presets"
)

// Range is a stretch of the original video, in seconds.
type Range struct {
	Start float64 `json:"start"`
	End   float64 `json:"end"`
}

func (r Range) Len() float64 { return r.End - r.Start }

// Caption is text shown over the video, timed on the original.
type Caption struct {
	ID    string  `json:"id"`
	Start float64 `json:"start"`
	End   float64 `json:"end"`
	Text  string  `json:"text"`
	// Position is where it shows: "top", "middle" or "" (the bottom).
	Position string `json:"position,omitempty"`
	// Style is "title" (larger letters) or "" (a caption).
	Style string `json:"style,omitempty"`
}

// Where a caption shows and how, as written in an edit. The usual ones
// (the bottom, a caption) are written as "".
const (
	PosTop     = "top"
	PosMiddle  = "middle"
	StyleTitle = "title"
)

func cleanPosition(p string) string {
	switch strings.ToLower(strings.TrimSpace(p)) {
	case "top":
		return PosTop
	case "middle", "center", "centre":
		return PosMiddle
	}
	return ""
}

func cleanStyle(s string) string {
	if strings.EqualFold(strings.TrimSpace(s), StyleTitle) {
		return StyleTitle
	}
	return ""
}

// Frame is the picture's shape: the original's ("") or a crop to an aspect
// ratio, centered at X, Y (0 to 1 across the original).
type Frame struct {
	Aspect string  `json:"aspect,omitempty"`
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
}

// Aspects are the frames offered: wide, tall (stories, reels), square,
// portrait post.
var Aspects = map[string][2]int{"16:9": {16, 9}, "9:16": {9, 16}, "1:1": {1, 1}, "4:5": {4, 5}}

// Edit is everything done to a video, as a list of decisions over the
// original, which is never changed: what is cut, the captions, the look
// (a preset and color adjustments), and the frame.
type Edit struct {
	Cuts     []Range        `json:"cuts"`
	Captions []Caption      `json:"captions"`
	Look     presets.Recipe `json:"look"`
	Frame    Frame          `json:"frame"`
}

// MinCut is the shortest cut kept: shorter is a slip of the hand.
const MinCut = 0.04

// MaxCaption is a caption's longest text.
const MaxCaption = 240

// Spatial looks (clarity, texture, dehaze, vignette, grain) work on a
// picture's neighbors, not color by color: a video's look is a 3D LUT,
// so they are left out.
func colorOnly(a presets.Adjust) presets.Adjust {
	a.Clarity, a.Texture, a.Dehaze, a.Vignette, a.Grain = 0, 0, 0, 0, 0
	return a
}

// Clean puts an edit in one form for a video of dur seconds: cuts sorted,
// inside the video and merged; captions inside, sorted, their text tidied;
// the look in range; a known frame. It fails when nothing would be left.
func (e Edit) Clean(dur float64) (Edit, error) {
	var out Edit
	var cuts []Range
	for _, c := range e.Cuts {
		if math.IsNaN(c.Start) || math.IsNaN(c.End) {
			continue
		}
		c.Start, c.End = math.Max(0, round3(c.Start)), math.Min(dur, round3(c.End))
		if c.End-c.Start >= MinCut {
			cuts = append(cuts, c)
		}
	}
	sort.Slice(cuts, func(i, j int) bool { return cuts[i].Start < cuts[j].Start })
	for _, c := range cuts {
		if n := len(out.Cuts); n > 0 && c.Start <= out.Cuts[n-1].End+0.001 {
			out.Cuts[n-1].End = math.Max(out.Cuts[n-1].End, c.End)
			continue
		}
		out.Cuts = append(out.Cuts, c)
	}
	if out.Cuts == nil {
		out.Cuts = []Range{}
	}
	if kept(out.Cuts, dur) < 0.1 {
		return out, errors.New("that would cut the whole video")
	}
	seen := map[string]bool{}
	out.Captions = []Caption{}
	for _, c := range e.Captions {
		text := strings.Join(strings.Fields(c.Text), " ")
		if r := []rune(text); len(r) > MaxCaption {
			text = string(r[:MaxCaption])
		}
		if text == "" || math.IsNaN(c.Start) || math.IsNaN(c.End) {
			continue
		}
		c.Start, c.End = math.Max(0, round3(c.Start)), math.Min(dur, round3(c.End))
		if c.End-c.Start < 0.1 {
			continue
		}
		if !captionID(c.ID) || seen[c.ID] {
			c.ID = NewID()
		}
		seen[c.ID] = true
		c.Text = text
		c.Position, c.Style = cleanPosition(c.Position), cleanStyle(c.Style)
		out.Captions = append(out.Captions, c)
	}
	if len(out.Captions) > 2000 {
		return out, errors.New("at most 2000 captions")
	}
	sort.SliceStable(out.Captions, func(i, j int) bool { return out.Captions[i].Start < out.Captions[j].Start })
	out.Look = e.Look.Clean()
	out.Look.Adjust = colorOnly(out.Look.Adjust)
	out.Frame = e.Frame
	if _, ok := Aspects[out.Frame.Aspect]; !ok {
		out.Frame = Frame{}
	}
	clamp := func(v float64) float64 {
		if math.IsNaN(v) {
			return 0.5
		}
		return math.Round(math.Max(0, math.Min(1, v))*1000) / 1000
	}
	out.Frame.X, out.Frame.Y = clamp(out.Frame.X), clamp(out.Frame.Y)
	if out.Frame.Aspect == "" {
		out.Frame.X, out.Frame.Y = 0.5, 0.5
	}
	return out, nil
}

// Blank is an edit that changes nothing.
func Blank() Edit {
	return Edit{Cuts: []Range{}, Captions: []Caption{}, Look: presets.Recipe{Amount: 100}, Frame: Frame{X: 0.5, Y: 0.5}}
}

func round3(v float64) float64 { return math.Round(v*1000) / 1000 }

func captionID(s string) bool {
	if len(s) == 0 || len(s) > 16 {
		return false
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9') {
			return false
		}
	}
	return true
}

// NewID is a short random id.
func NewID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func kept(cuts []Range, dur float64) float64 {
	k := dur
	for _, c := range cuts {
		k -= c.Len()
	}
	return k
}

// Kept are the stretches of the original that stay, in order. cuts must be
// clean.
func Kept(cuts []Range, dur float64) []Range {
	var out []Range
	at := 0.0
	for _, c := range cuts {
		if c.Start-at >= 0.001 {
			out = append(out, Range{at, c.Start})
		}
		at = c.End
	}
	if dur-at >= 0.001 {
		out = append(out, Range{at, dur})
	}
	return out
}

// Length is the edited video's length.
func (e Edit) Length(dur float64) float64 { return kept(e.Cuts, dur) }

// OutTime is where time t of the original lands in the edited video, and
// whether it is kept at all.
func OutTime(cuts []Range, t float64) (float64, bool) {
	out := t
	for _, c := range cuts {
		if t >= c.End {
			out -= c.Len()
		} else if t >= c.Start {
			return out - (t - c.Start), false
		}
	}
	return out, true
}

// Shown is a caption as it shows in the edited video: its time there
// (a caption over a cut is shortened, or left out).
type Shown struct {
	Start, End float64
	Text       string
	Position   string
	Style      string
}

// ShownCaptions are the captions on the edited video's clock.
func ShownCaptions(e Edit) []Shown {
	var out []Shown
	for _, c := range e.Captions {
		a, _ := OutTime(e.Cuts, c.Start)
		b, _ := OutTime(e.Cuts, c.End)
		if b-a >= 0.05 {
			out = append(out, Shown{a, b, c.Text, c.Position, c.Style})
		}
	}
	// Overlapping captions: the later one takes over.
	for i := 0; i+1 < len(out); i++ {
		if out[i].End > out[i+1].Start {
			out[i].End = out[i+1].Start
		}
	}
	return slices.DeleteFunc(out, func(s Shown) bool { return s.End-s.Start < 0.05 })
}

// Silences are the quiet stretches in levels (a level per LevelStep), at
// most db dBFS for at least min seconds. pad seconds of each edge are kept,
// so words are not clipped.
func Silences(levels []byte, db, min, pad float64) []Range {
	limit := LevelByte(db)
	var out []Range
	start := -1
	flush := func(end int) {
		if start < 0 {
			return
		}
		a, b := float64(start)*LevelStep, float64(end)*LevelStep
		long := b-a >= min-1e-9
		if start > 0 {
			a += pad
		}
		if end < len(levels) {
			b -= pad
		}
		if long && b-a >= MinCut {
			out = append(out, Range{round3(a), round3(b)})
		}
		start = -1
	}
	for i, l := range levels {
		if l <= limit {
			if start < 0 {
				start = i
			}
		} else {
			flush(i)
		}
	}
	flush(len(levels))
	return out
}

// Change is a change made by name, as the agent makes them: what to cut,
// what to put back, captions to add or take away, a new look or frame.
type Change struct {
	Cut            []Range         `json:"cut,omitempty"`
	Restore        []Range         `json:"restore,omitempty"`
	AddCaptions    []Caption       `json:"add_captions,omitempty"`
	RemoveCaptions []string        `json:"remove_captions,omitempty"`
	ClearCaptions  bool            `json:"clear_captions,omitempty"`
	Look           *presets.Recipe `json:"look,omitempty"`
	Frame          *Frame          `json:"frame,omitempty"`
}

// Apply makes a change to an edit (not yet clean).
func (e Edit) Apply(c Change) Edit {
	out := Edit{Look: e.Look, Frame: e.Frame}
	out.Cuts = append(slices.Clone(e.Cuts), c.Cut...)
	for _, r := range c.Restore {
		out.Cuts = subtract(out.Cuts, r)
	}
	if !c.ClearCaptions {
		for _, cp := range e.Captions {
			if !slices.Contains(c.RemoveCaptions, cp.ID) {
				out.Captions = append(out.Captions, cp)
			}
		}
	}
	for _, cp := range c.AddCaptions {
		cp.ID = ""
		out.Captions = append(out.Captions, cp)
	}
	if c.Look != nil {
		out.Look = *c.Look
	}
	if c.Frame != nil {
		out.Frame = *c.Frame
	}
	return out
}

// subtract takes r out of the ranges.
func subtract(rs []Range, r Range) []Range {
	var out []Range
	for _, x := range rs {
		if x.End <= r.Start || x.Start >= r.End {
			out = append(out, x)
			continue
		}
		if x.Start < r.Start {
			out = append(out, Range{x.Start, r.Start})
		}
		if x.End > r.End {
			out = append(out, Range{r.End, x.End})
		}
	}
	return out
}

// Clock is a time as it reads on the timeline: 1:05.3.
func Clock(t float64) string {
	t = math.Max(0, t)
	m := int(t) / 60
	s := t - float64(m*60)
	if m >= 60 {
		return fmt.Sprintf("%d:%02d:%04.1f", m/60, m%60, s)
	}
	return fmt.Sprintf("%d:%04.1f", m, s)
}

// Label says what changed from a to b, for the history.
func Label(a, b Edit, name func(id string) string) string {
	var parts []string
	added := subtractAll(b.Cuts, a.Cuts)
	removed := subtractAll(a.Cuts, b.Cuts)
	switch {
	case len(added) == 1 && len(removed) == 0:
		parts = append(parts, "Cut "+Clock(added[0].Start)+"–"+Clock(added[0].End))
	case len(added) > 1 && len(removed) == 0:
		parts = append(parts, fmt.Sprintf("Cut %d stretches", len(added)))
	case len(removed) == 1 && len(added) == 0:
		parts = append(parts, "Restored "+Clock(removed[0].Start)+"–"+Clock(removed[0].End))
	case len(removed) > 0 && len(added) == 0:
		parts = append(parts, fmt.Sprintf("Restored %d stretches", len(removed)))
	case len(removed) > 0:
		parts = append(parts, "Changed the cuts")
	}
	ac, rc, cc := captionDiff(a.Captions, b.Captions)
	switch {
	case ac == 1 && rc == 0 && cc == 0:
		for _, c := range b.Captions {
			if !slices.ContainsFunc(a.Captions, func(x Caption) bool { return x.ID == c.ID }) {
				parts = append(parts, "Caption “"+short(c.Text, 24)+"”")
			}
		}
	case ac > 0 && rc == 0 && cc == 0:
		parts = append(parts, fmt.Sprintf("Added %d captions", ac))
	case rc > 0 && ac == 0 && cc == 0:
		parts = append(parts, plural(rc, "Removed a caption", "Removed %d captions"))
	case ac+rc+cc > 0:
		parts = append(parts, plural(ac+rc+cc, "Edited a caption", "Edited %d captions"))
	}
	if a.Look != b.Look {
		l := presets.Label(a.Look, b.Look, name)
		if l == "Reset" {
			l = "Look reset"
		}
		parts = append(parts, l)
	}
	if a.Frame != b.Frame {
		switch {
		case b.Frame.Aspect == "":
			parts = append(parts, "Original frame")
		case a.Frame.Aspect != b.Frame.Aspect:
			parts = append(parts, "Frame "+b.Frame.Aspect)
		default:
			parts = append(parts, "Moved the frame")
		}
	}
	if len(parts) == 0 {
		return "Edit"
	}
	return strings.Join(parts, ", ")
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return fmt.Sprintf(many, n)
}

func short(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return strings.TrimSpace(string(r[:n-1])) + "…"
}

// subtractAll are the parts of a not in b.
func subtractAll(a, b []Range) []Range {
	out := slices.Clone(a)
	for _, r := range b {
		out = subtract(out, r)
	}
	return slices.DeleteFunc(out, func(r Range) bool { return r.Len() < 0.001 })
}

func captionDiff(a, b []Caption) (added, removed, changed int) {
	byID := map[string]Caption{}
	for _, c := range a {
		byID[c.ID] = c
	}
	for _, c := range b {
		old, ok := byID[c.ID]
		switch {
		case !ok:
			added++
		case old != c:
			changed++
		}
		delete(byID, c.ID)
	}
	return added, len(byID), changed
}

// State is a step in an edit's history.
type State struct {
	Edit  Edit      `json:"edit"`
	Label string    `json:"label"`
	At    time.Time `json:"at"`
}

// History is a video's edits, to go back and forth along.
type History struct {
	States []State `json:"states"`
	Pos    int     `json:"pos"`
	// Changed is whether the last change made a step (an edit the same as
	// the current one makes none).
	Changed bool `json:"-"`
}

// MaxStates bounds a history.
const MaxStates = 300

// Current is the edit in force.
func (h History) Current() Edit { return h.States[h.Pos].Edit }

func newHistory() History {
	return History{States: []State{{Edit: Blank(), Label: "Original", At: time.Now().UTC()}}}
}

// push adds a step after the current one (dropping what was undone); an
// edit the same as the current one adds nothing.
func (h *History) push(e Edit, label string) bool {
	if same(h.Current(), e) {
		return false
	}
	h.States = append(h.States[:h.Pos+1], State{Edit: e, Label: label, At: time.Now().UTC()})
	if over := len(h.States) - MaxStates; over > 0 {
		h.States = h.States[over:]
	}
	h.Pos = len(h.States) - 1
	return true
}

func same(a, b Edit) bool {
	return slices.Equal(a.Cuts, b.Cuts) && slices.Equal(a.Captions, b.Captions) && a.Look == b.Look && a.Frame == b.Frame
}

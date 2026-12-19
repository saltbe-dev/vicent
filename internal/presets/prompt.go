package presets

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Described is the AI's description of one preset.
type Described struct {
	ID          string   `json:"id"`
	Description string   `json:"description"`
	Tags        []string `json:"tags"`
}

// DescribePrompt asks Claude Code to describe presets. The run's folder
// has sample.jpg and, for each preset with a preview, <id>.jpg.
func DescribePrompt(ps []Preset) string {
	var b strings.Builder
	b.WriteString(`You describe photo presets for a preset library in Vicent, a creative app.

In this folder, sample.jpg is a sample photo, and <id>.jpg is that photo with the preset <id> applied (Photoshop actions have no picture: describe them from their steps). Look at the pictures with the Read tool and compare each with sample.jpg. The settings below are the preset's own; previews of Lightroom presets are an approximation.

For each preset write:
- "description": one or two plain sentences: the look and mood, what it does to tone and color, and the photos it suits. No marketing words.
- "tags": 6 to 12 lowercase English tags. Use words like: warm, cool, high contrast, low contrast, matte, faded, film, black and white, vibrant, muted, moody, dark, bright, airy, soft, crisp, vintage, cinematic, teal and orange, pastel, golden, grain, vignette, natural, dramatic; and the subjects it suits: portrait, landscape, street, food, wedding, travel, product, night, nature, fashion, architecture, beach, sunset.

Answer with JSON only, no other text:
{"presets":[{"id":"…","description":"…","tags":["…"]}]}

The presets:
`)
	for _, p := range ps {
		fmt.Fprintf(&b, "\n## %s\nid: %s\nkind: %s\n", p.Name, p.ID, kindName(p.Kind))
		if p.Group != "" {
			fmt.Fprintf(&b, "group: %s\n", p.Group)
		}
		if p.Preview {
			fmt.Fprintf(&b, "picture: %s.jpg\n", p.ID)
		}
		if len(p.Auto) > 0 {
			fmt.Fprintf(&b, "measured: %s\n", strings.Join(p.Auto, ", "))
		}
		if len(p.Unsupported) > 0 {
			fmt.Fprintf(&b, "not in the picture: %s\n", strings.Join(p.Unsupported, ", "))
		}
		b.WriteString("settings:\n")
		for _, s := range firstN(p.Settings, 40) {
			fmt.Fprintf(&b, "- %s\n", s)
		}
	}
	return b.String()
}

func kindName(k Kind) string {
	switch k {
	case Lightroom:
		return "Lightroom preset"
	case LUT:
		return "LUT (.cube)"
	case Action:
		return "Photoshop action set (runs only in Photoshop)"
	}
	return string(k)
}

// ParseDescribed reads the AI's answer.
func ParseDescribed(text string) ([]Described, error) {
	var out struct {
		Presets []Described `json:"presets"`
	}
	if err := json.Unmarshal([]byte(jsonPart(text)), &out); err != nil {
		return nil, errors.New("the AI's answer was not the JSON asked for")
	}
	return out.Presets, nil
}

// jsonPart is the JSON object in a text (the AI may wrap it in a fence).
func jsonPart(s string) string {
	a, b := strings.Index(s, "{"), strings.LastIndex(s, "}")
	if a < 0 || b < a {
		return s
	}
	return s[a : b+1]
}

// Pick is a preset the AI suggests for a photo.
type Pick struct {
	ID  string `json:"id"`
	Why string `json:"why"`
}

// Suggestion is the AI's answer to "which preset for this photo?".
type Suggestion struct {
	Photo string `json:"photo"`
	Picks []Pick `json:"picks"`
}

// MaxCatalog bounds how many presets one suggestion considers.
const MaxCatalog = 400

// SuggestPrompt asks Claude Code which presets suit a photo. The run's
// folder has photo.jpg.
func SuggestPrompt(ps []Preset, note string) string {
	var b strings.Builder
	b.WriteString(`You help pick a photo preset in Vicent, a creative app.

photo.jpg in this folder is the person's photo: look at it with the Read tool. Below is their preset library. Choose the presets that would suit this photo best (up to 4, best first), from the library only, by their ids. Think about the subject, the light, the colors and the mood of the photo.
`)
	if note = strings.TrimSpace(note); note != "" {
		fmt.Fprintf(&b, "\nWhat the person wants (in their words): %q\n", note)
	}
	b.WriteString(`
Answer with JSON only, no other text, in the language of the person's words when they gave any, else English:
{"photo":"one sentence about the photo","picks":[{"id":"…","why":"one sentence: why it suits this photo"}]}

The library (id | name | kind | tags | description):
`)
	for i, p := range ps {
		if i == MaxCatalog {
			break
		}
		tags := append(append([]string{}, p.Tags...), p.Auto...)
		fmt.Fprintf(&b, "%s | %s | %s | %s | %s\n", p.ID, oneLine(p.Name), p.Kind, strings.Join(CleanTags(tags), ", "), oneLine(p.Description))
	}
	return b.String()
}

func oneLine(s string) string {
	return strings.Join(strings.Fields(strings.NewReplacer("|", "/").Replace(s)), " ")
}

// ParseSuggestion reads the AI's answer, keeping only presets that exist.
func ParseSuggestion(text string, ok func(id string) bool) (Suggestion, error) {
	var s Suggestion
	if err := json.Unmarshal([]byte(jsonPart(text)), &s); err != nil {
		return s, errors.New("the AI's answer was not the JSON asked for")
	}
	var picks []Pick
	seen := map[string]bool{}
	for _, p := range s.Picks {
		if ok(p.ID) && !seen[p.ID] && len(picks) < 4 {
			seen[p.ID] = true
			picks = append(picks, Pick{ID: p.ID, Why: strings.TrimSpace(p.Why)})
		}
	}
	s.Picks = picks
	return s, nil
}

// Describe records the AI's description of a preset.
func (l *Library) Describe(d Described) (Preset, error) {
	desc := strings.TrimSpace(d.Description)
	if len(desc) > 2000 {
		desc = strings.ToValidUTF8(desc[:2000], "")
	}
	tags := CleanTags(d.Tags)
	return l.Update(d.ID, Edit{Description: &desc, Tags: &tags, described: true})
}

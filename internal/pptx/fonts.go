package pptx

import "strings"

// Font is the font a run gets in the deck.
type Font struct {
	Name string
	// Pitch is DrawingML's pitch and family byte: what a viewer that lacks
	// the font should fall back to (34 sans serif, 18 serif, 49 monospace).
	Pitch int
	// Ascent and Descent are the font's, in ems.
	Ascent, Descent float64
}

// Baseline is how far below the top of a box the first baseline is, in ems,
// with single line spacing: PowerPoint makes that line 1.2 em tall and puts
// the extra above the text (LibreOffice does the same).
func (f Font) Baseline() float64 { return max(f.Ascent, 1.2-f.Descent) }

// Fonts every PowerPoint and Keynote has (they ship with both Windows and
// macOS). A page font that is not one of them is not in the deck either:
// a viewer without it falls back to its default, often a serif like Times.
var safeFonts = map[string]Font{
	"arial":           {"Arial", 34, 0.905, 0.212},
	"arial black":     {"Arial Black", 34, 1.1, 0.31},
	"verdana":         {"Verdana", 34, 1.005, 0.21},
	"tahoma":          {"Tahoma", 34, 1.0, 0.207},
	"trebuchet ms":    {"Trebuchet MS", 34, 0.939, 0.222},
	"impact":          {"Impact", 34, 1.009, 0.21},
	"georgia":         {"Georgia", 18, 0.917, 0.219},
	"times new roman": {"Times New Roman", 18, 0.891, 0.216},
	"courier new":     {"Courier New", 49, 0.833, 0.3},
}

var (
	sans  = safeFonts["arial"]
	serif = safeFonts["georgia"]
	mono  = safeFonts["courier new"]
)

// Serif and monospaced web fonts people use often; any other family is
// taken as sans serif unless its name or the list's generic family says.
var serifNames = []string{"serif", "playfair", "merriweather", "lora", "garamond", "baskerville", "crimson", "caslon",
	"bodoni", "cormorant", "spectral", "fraunces", "literata", "times", "cambria", "slab", "arvo", "bitter", "domine",
	"newsreader", "instrument serif", "libre caslon", "gelasio", "charter", "iowan", "palatino", "book antiqua", "didot"}

var monoNames = []string{"mono", "code", "courier", "consol", "menlo", "monaco", "inconsolata", "hack", "fira code", "iosevka"}

// Substitute is the font a CSS font-family list gets in the deck: its first
// family when every viewer has it, or else the common font of its kind
// (Arial, Georgia or Courier New). Never a serif for a sans-serif page.
func Substitute(list string) Font {
	first := true
	for _, f := range strings.Split(list, ",") {
		f = strings.ToLower(strings.Trim(strings.TrimSpace(f), `"'`))
		switch f {
		case "":
			continue
		case "serif", "ui-serif":
			return serif
		case "monospace", "ui-monospace":
			return mono
		case "sans-serif", "ui-sans-serif", "system-ui", "-apple-system", "blinkmacsystemfont", "ui-rounded":
			return sans
		case "helvetica", "helvetica neue", "segoe ui", "roboto", "san francisco", "sf pro text", "sf pro display":
			return sans
		}
		if font, ok := safeFonts[f]; ok {
			return font
		}
		// The first real family decides the kind; later ones are fallbacks.
		if first {
			first = false
			if strings.Contains(f, "sans") {
				return sans
			}
			for _, n := range monoNames {
				if strings.Contains(f, n) {
					return mono
				}
			}
			for _, n := range serifNames {
				if strings.Contains(f, n) {
					return serif
				}
			}
		}
	}
	return sans
}

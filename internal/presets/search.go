package presets

import (
	"sort"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// synonyms maps words people search with, in Portuguese, Spanish and
// English, to the words of the tags (which are English).
var synonyms = map[string]string{
	// Portuguese
	"quente": "warm", "quentes": "warm", "frio": "cool", "fria": "cool", "frios": "cool", "frias": "cool",
	"contraste alto": "high contrast", "alto contraste": "high contrast", "muito contraste": "high contrast",
	"contraste baixo": "low contrast", "baixo contraste": "low contrast", "pouco contraste": "low contrast",
	"retrato": "portrait", "retratos": "portrait", "pessoas": "portrait", "pele": "skin",
	"paisagem": "landscape", "paisagens": "landscape", "natureza": "nature",
	"preto e branco": "black and white", "p&b": "black and white", "pb": "black and white", "monocromatico": "black and white",
	"retro": "vintage", "antigo": "vintage", "filme": "film", "analogico": "film", "pelicula": "film",
	"granulado": "grain", "grao": "grain", "escuro": "dark", "escura": "dark", "sombrio": "moody", "sombria": "moody",
	"claro": "bright", "clara": "bright", "luminoso": "bright", "iluminado": "bright", "arejado": "airy",
	"suave": "soft", "vibrante": "vibrant", "vivo": "vibrant", "saturado": "vibrant", "dessaturado": "muted", "lavado": "muted",
	"desbotado": "faded", "fosco": "matte", "cinema": "cinematic", "cinematografico": "cinematic",
	"comida": "food", "gastronomia": "food", "casamento": "wedding", "rua": "street", "urbano": "street",
	"viagem": "travel", "noite": "night", "noturno": "night", "produto": "product", "produtos": "product",
	"por do sol": "sunset", "praia": "beach", "verao": "summer", "outono": "autumn", "inverno": "winter",
	"primavera": "spring", "dramatico": "dramatic", "vinheta": "vignette", "rosado": "pink", "rosa": "pink",
	"dourado": "golden", "azulado": "blue", "azul": "blue", "verde": "green", "esverdeado": "green tint",
	"sepia": "sepia", "nitido": "crisp", "limpo": "clean", "natural": "natural", "moda": "fashion",
	"arquitetura": "architecture", "interior": "interior", "neve": "snow", "ceu": "sky",
	// Spanish
	"calido": "warm", "calida": "warm", "blanco y negro": "black and white", "paisaje": "landscape",
	"oscuro": "dark", "boda": "wedding", "calle": "street", "comida rapida": "food",
	// English variants
	"b&w": "black and white", "bw": "black and white", "monochrome": "black and white", "contrasty": "high contrast",
	"portraits": "portrait", "landscapes": "landscape", "warmer": "warm", "cooler": "cool", "cold": "cool",
	"black and white": "black and white", "high contrast": "high contrast", "low contrast": "low contrast",
	"split toning": "split toning", "teal and orange": "teal and orange", "teal orange": "teal and orange", "teal & orange": "teal and orange",
}

// fold lowercases and drops accents.
func fold(s string) string {
	var b strings.Builder
	for _, r := range norm.NFD.String(strings.ToLower(s)) {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		b.WriteRune(r)
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// Terms splits a search into what each part asks for: by commas, else by
// known phrases and words; each in the tags' words.
func Terms(q string) []string {
	q = fold(q)
	var parts []string
	if strings.ContainsAny(q, ",;") {
		parts = strings.FieldsFunc(q, func(r rune) bool { return r == ',' || r == ';' })
	} else {
		parts = phrases(q)
	}
	var out []string
	seen := map[string]bool{}
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if s, ok := synonyms[p]; ok {
			p = s
		} else if words := strings.Fields(p); len(words) > 1 {
			// "retrato quente" as two terms.
			for _, w := range phrases(p) {
				if s, ok := synonyms[w]; ok {
					w = s
				}
				if !seen[w] && !stop[w] {
					seen[w] = true
					out = append(out, w)
				}
			}
			continue
		}
		if !seen[p] && !stop[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	return out
}

var stop = map[string]bool{"e": true, "and": true, "de": true, "com": true, "para": true, "with": true, "for": true, "a": true, "o": true, "the": true, "y": true, "con": true}

// phrases splits words, keeping known two- and three-word phrases whole.
func phrases(q string) []string {
	w := strings.Fields(q)
	var out []string
	for i := 0; i < len(w); i++ {
		if i+2 < len(w) {
			if p := w[i] + " " + w[i+1] + " " + w[i+2]; synonyms[p] != "" {
				out = append(out, p)
				i += 2
				continue
			}
		}
		if i+1 < len(w) {
			p := w[i] + " " + w[i+1]
			if synonyms[p] != "" {
				out = append(out, p)
				i++
				continue
			}
		}
		out = append(out, w[i])
	}
	return out
}

// Result is a preset a search found, and how well.
type Result struct {
	Preset
	Matched []string `json:"matched"` // the terms it matched
	Score   float64  `json:"score"`
}

// Search ranks the presets for a search: those that match more of its
// terms first. An empty search lists them all.
func Search(all []Preset, q string) []Result {
	terms := Terms(q)
	var out []Result
	for _, p := range all {
		if len(terms) == 0 {
			out = append(out, Result{Preset: p, Matched: []string{}})
			continue
		}
		r := Result{Preset: p, Matched: []string{}}
		tags := map[string]bool{}
		for _, t := range p.Tags {
			tags[fold(t)] = true
		}
		for _, t := range p.Auto {
			tags[fold(t)] = true
		}
		name := fold(p.Name + " " + p.Group + " " + p.File)
		desc := fold(p.Description)
		for _, t := range terms {
			s := 0.0
			switch {
			case tags[t]:
				s = 3
			case anyTagHas(tags, t):
				s = 2
			}
			if strings.Contains(name, t) {
				s += 2
			}
			if strings.Contains(desc, t) || (strings.HasSuffix(t, "s") && strings.Contains(desc, strings.TrimSuffix(t, "s"))) {
				s += 1
			}
			if s > 0 {
				r.Matched = append(r.Matched, t)
				r.Score += s
			}
		}
		if len(r.Matched) > 0 {
			r.Score += float64(len(r.Matched)) * 10
			out = append(out, r)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Score > out[j].Score })
	return out
}

func anyTagHas(tags map[string]bool, t string) bool {
	if len(t) < 3 {
		return false
	}
	for tag := range tags {
		if strings.Contains(tag, t) {
			return true
		}
	}
	return false
}

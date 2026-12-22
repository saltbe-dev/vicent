package agent

import (
	"regexp"
	"strings"
	"unicode"
)

// Languages Vicent tells apart, by code, with the line that asks the agent
// to answer in each.
var languageLines = map[string]string{
	"pt": "Answer the person in Brazilian Portuguese, the language of their request.",
	"es": "Answer the person in Spanish, the language of their request.",
	"fr": "Answer the person in French, the language of their request.",
	"en": "Answer the person in English, the language of their request.",
	"de": "Answer the person in German, the language of their request.",
	"it": "Answer the person in Italian, the language of their request.",
}

// LanguageLine is the line that asks the agent to answer in lang ("" when
// Vicent does not know lang).
func LanguageLine(lang string) string { return languageLines[lang] }

// words that are common in each language and rare in the others. Words
// shared by several (como, para, de, que) weigh nothing.
var markers = map[string][]string{
	"pt": {"o", "os", "a", "e", "as", "um", "uma", "do", "da", "dos", "das", "no", "na", "nos", "nas", "ao", "em", "é", "não", "isso", "esse", "essa", "este", "esta", "você", "troca", "trocar", "mude", "muda", "mudar", "coloca", "coloque", "deixa", "deixe", "faz", "faça", "botão", "cor", "fundo", "texto", "tela", "também", "mais", "agora", "pra", "com", "sem", "por", "favor", "aqui", "seja", "fica", "ficar", "maior", "menor", "tire", "tira", "remova", "adicione", "adiciona", "quero", "título", "página", "letra", "onde", "então", "mas", "tem", "ser", "está", "estão", "obrigado"},
	"es": {"el", "los", "la", "las", "un", "una", "del", "al", "en", "es", "y", "no", "esto", "ese", "esa", "este", "esta", "usted", "cambia", "cambiar", "cambie", "pon", "ponga", "poner", "haz", "haga", "botón", "color", "fondo", "texto", "pantalla", "también", "más", "ahora", "con", "sin", "por", "favor", "aquí", "sea", "quiero", "título", "página", "letra", "donde", "pero", "tiene", "ser", "está", "están", "gracias", "quita", "elimina", "añade", "agrega", "grande", "pequeño"},
	"fr": {"le", "les", "la", "un", "une", "du", "des", "au", "aux", "en", "est", "et", "ne", "pas", "ce", "cette", "ces", "vous", "tu", "change", "changer", "changez", "mets", "mettez", "mettre", "fais", "faites", "bouton", "couleur", "fond", "texte", "écran", "aussi", "plus", "maintenant", "avec", "sans", "pour", "merci", "ici", "veux", "titre", "page", "où", "mais", "être", "sur", "dans", "plus", "grand", "petit", "enlève", "ajoute", "ajoutez", "s'il", "plaît"},
	"en": {"the", "a", "an", "of", "to", "in", "is", "and", "not", "this", "that", "these", "you", "change", "make", "put", "set", "button", "color", "colour", "background", "text", "screen", "also", "more", "now", "with", "without", "for", "please", "here", "want", "title", "page", "font", "where", "but", "has", "be", "it", "on", "bigger", "smaller", "remove", "add", "thanks"},
	"de": {"der", "die", "das", "ein", "eine", "und", "ist", "nicht", "mit", "ohne", "für", "bitte", "hier", "ändere", "ändern", "mach", "mache", "knopf", "farbe", "hintergrund", "auch", "jetzt", "seite", "größer", "kleiner", "entferne", "füge", "hinzu", "danke", "auf", "zu", "den", "dem"},
	"it": {"il", "lo", "gli", "le", "un", "una", "del", "della", "e", "è", "non", "con", "senza", "per", "favore", "qui", "cambia", "cambiare", "metti", "fai", "pulsante", "colore", "sfondo", "testo", "schermo", "anche", "più", "adesso", "ora", "pagina", "titolo", "grazie", "togli", "aggiungi", "nel", "nella", "sul"},
}

var markerSet = func() map[string]map[string]bool {
	out := map[string]map[string]bool{}
	for lang, ws := range markers {
		out[lang] = map[string]bool{}
		for _, w := range ws {
			out[lang][w] = true
		}
	}
	return out
}()

// letters that belong to one language among these.
var letterHints = map[rune]string{'ã': "pt", 'õ': "pt", 'ñ': "es", '¿': "es", '¡': "es", 'œ': "fr", 'è': "fr", 'ù': "fr", 'û': "fr", 'ë': "fr", 'ï': "fr", 'ä': "de", 'ö': "de", 'ü': "de", 'ß': "de", 'ì': "it", 'ò': "it"}

// quoted is text in quotes: words the person wants on the page, not the
// language they write in ("Change the title to “Agende agora”").
var quoted = regexp.MustCompile(`"[^"]*"|“[^”]*”|«[^»]*»|„[^“”]*[“”]|'[^']{2,}'|‘[^’]*’|` + "`[^`]*`")

// Language is the language a request is written in ("pt", "es", "fr",
// "en", "de", "it"), and whether Vicent is sure of it. A short or mixed
// request is not sure.
func Language(text string) (string, bool) {
	text = strings.ToLower(quoted.ReplaceAllString(text, " "))
	score := map[string]float64{}
	for _, r := range text {
		if l, ok := letterHints[r]; ok {
			score[l] += 2
		}
	}
	words := strings.FieldsFunc(text, func(r rune) bool { return !unicode.IsLetter(r) && r != '\'' })
	for _, w := range words {
		in := 0
		for _, set := range markerSet {
			if set[w] {
				in++
			}
		}
		if in == 0 {
			continue
		}
		for lang, set := range markerSet {
			if set[w] {
				score[lang] += 1 / float64(in)
			}
		}
	}
	best, second := "", 0.0
	for _, lang := range []string{"pt", "es", "fr", "en", "de", "it"} {
		switch v := score[lang]; {
		case best == "" || v > score[best]:
			if best != "" {
				second = score[best]
			}
			best = lang
		case v > second:
			second = v
		}
	}
	top := score[best]
	if top == 0 {
		return "", false
	}
	return best, top >= 1.5 && top >= 1.5*second
}

// AcceptLanguage is the first language of an Accept-Language header that
// Vicent tells apart ("" when none is).
func AcceptLanguage(header string) string {
	for _, part := range strings.Split(header, ",") {
		tag, _, _ := strings.Cut(strings.TrimSpace(part), ";")
		base, _, _ := strings.Cut(strings.ToLower(tag), "-")
		if _, ok := languageLines[base]; ok {
			return base
		}
	}
	return ""
}

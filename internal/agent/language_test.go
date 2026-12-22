package agent

import "testing"

func TestLanguage(t *testing.T) {
	for text, want := range map[string]string{
		`No botão "Como funciona" do topo, troca o texto para "Agende agora".`: "pt",
		"Deixa o fundo da tela mais escuro":                                    "pt",
		"Cambia el color del botón a azul, por favor":                          "es",
		"¿Puedes hacer el título más grande?":                                  "es",
		"Mets le bouton en bleu et agrandis le titre":                          "fr",
		"Make the button blue and the title bigger":                            "en",
		`Change the title to "Agende agora para o seu horário"`:                "en",
		"Mach den Knopf bitte größer":                                          "de",
		"Cambia il colore del pulsante, per favore":                            "it",
	} {
		if got, sure := Language(text); got != want || !sure {
			t.Errorf("%q: %q sure=%v, want %q", text, got, sure, want)
		}
	}
	for _, text := range []string{"ok", "", "👍", "#ff0000", `"Agende agora"`} {
		if got, sure := Language(text); sure {
			t.Errorf("%q: sure of %q", text, got)
		}
	}
}

func TestAcceptLanguage(t *testing.T) {
	for h, want := range map[string]string{"pt-BR,pt;q=0.9,en;q=0.8": "pt", "zh-CN,fr;q=0.5": "fr", "": "", "ja": ""} {
		if got := AcceptLanguage(h); got != want {
			t.Errorf("%q: %q", h, got)
		}
	}
	if LanguageLine("pt") != "Answer the person in Brazilian Portuguese, the language of their request." || LanguageLine("") != "" {
		t.Error("lines")
	}
}

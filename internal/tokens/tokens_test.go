package tokens

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const doc = `{
  "$description": "kept",
  "color": {
    "$type": "color",
    "primary": { "$value": "#4f46e5", "$description": "Main actions" },
    "brand": { "$value": { "colorSpace": "srgb", "components": [1, 0, 0], "hex": "#ff0000" } },
    "bad": { "$value": "red; } body { display: none" },
    "Upper": { "$value": "#000" }
  },
  "radius": { "$type": "dimension", "control": { "$value": { "value": 8, "unit": "px" } } },
  "font": { "sans": { "$type": "fontFamily", "$value": ["Inter", "Helvetica Neue", "sans-serif"] } },
  "spacing": { "gutter": { "$value": 24 } },
  "x-extension": { "anything": [1, 2, {"a": null}] }
}
`

func TestLoadAndSet(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, File), []byte(doc), 0o644)
	list, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, tk := range list {
		got = append(got, tk.Var+"="+tk.Value)
	}
	want := "--color-primary=#4f46e5 --color-brand=#ff0000 --radius-control=8px --font-sans=Inter, \"Helvetica Neue\", sans-serif --spacing-gutter=24"
	if strings.Join(got, " ") != want {
		t.Errorf("tokens:\n%s\nwant\n%s", strings.Join(got, " "), want)
	}
	if list[0].Type != "color" || list[0].Description != "Main actions" || list[0].Path != "color.primary" {
		t.Errorf("first: %+v", list[0])
	}

	if _, err := Set(dir, "color.primary", "#e11d48"); err != nil {
		t.Fatal(err)
	}
	tk, err := Set(dir, "color.brand", "#00FF00")
	if err != nil || tk.Value != "#00ff00" {
		t.Fatalf("brand: %+v %v", tk, err)
	}
	if tk, err := Set(dir, "radius.control", "999px"); err != nil || tk.Value != "999px" {
		t.Fatalf("radius: %+v %v", tk, err)
	}
	if tk, err := Set(dir, "font.sans", `"Geist", system-ui`); err != nil || tk.Value != "Geist, system-ui" {
		t.Fatalf("font: %+v %v", tk, err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, File))
	s := string(b)
	for _, want := range []string{
		`"primary": { "$value": "#e11d48", "$description": "Main actions" }`,
		`"components": [0, 1, 0]`,
		`"control": { "$value": { "value": 999, "unit": "px" } }`,
		`"$value": ["Geist", "system-ui"]`,
		`"$description": "kept"`,
		`"anything": [1, 2, {`,
	} {
		if !strings.Contains(s, want) {
			t.Errorf("file lacks %s:\n%s", want, s)
		}
	}
	// The order of the file stays.
	if strings.Index(s, `"color"`) > strings.Index(s, `"radius"`) || strings.Index(s, `"primary"`) > strings.Index(s, `"brand"`) {
		t.Errorf("order changed:\n%s", s)
	}

	for _, bad := range []string{"red; } body {", "x */", "", "a\nb", "</style>"} {
		if _, err := Set(dir, "color.primary", bad); err == nil {
			t.Errorf("value %q accepted", bad)
		}
	}
	for _, p := range []string{"color", "color.nope", "nope.x", "color.primary.$value", "", "x-extension.anything"} {
		if _, err := Set(dir, p, "#000"); err != ErrNoToken {
			t.Errorf("path %q: %v", p, err)
		}
	}
}

func TestNoFile(t *testing.T) {
	list, err := Load(t.TempDir())
	if err != nil || len(list) != 0 {
		t.Fatalf("%v %v", list, err)
	}
	if _, err := Set(t.TempDir(), "color.primary", "#fff"); err != ErrNoToken {
		t.Fatal(err)
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, File), []byte(`[1]`), 0o644)
	if _, err := Load(dir); err == nil {
		t.Error("a list is not a tokens file")
	}
}

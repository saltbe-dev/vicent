package project

import (
	"embed"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

//go:embed all:template
var templates embed.FS

// ErrNotEmpty is a folder that already has files in it.
var ErrNotEmpty = errors.New("the folder is not empty")

// Scaffold writes Vicent's app template into dir (new or empty).
func Scaffold(dir, name string) error {
	if entries, err := os.ReadDir(dir); err == nil && len(entries) > 0 {
		return ErrNotEmpty
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	root := "template/app"
	jsonName, _ := json.Marshal(name)
	jsonText := strings.Trim(string(jsonName), `"`)
	return fs.WalkDir(templates, root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel := strings.TrimPrefix(strings.TrimPrefix(p, root), "/")
		if rel == "" {
			return nil
		}
		out := filepath.Join(dir, filepath.FromSlash(rel))
		if d.IsDir() {
			return os.MkdirAll(out, 0o755)
		}
		b, err := templates.ReadFile(p)
		if err != nil {
			return err
		}
		text := string(b)
		switch path.Ext(p) {
		case ".json":
			text = strings.ReplaceAll(text, "__NAME__", jsonText)
		case ".html":
			text = strings.ReplaceAll(text, "__NAME__", htmlEscape(name))
		case ".tsx":
			text = strings.ReplaceAll(text, "__NAME__", htmlText(name))
		default:
			text = strings.ReplaceAll(text, "__NAME__", name)
		}
		text = strings.ReplaceAll(text, "__PACKAGE__", packageName(name))
		return os.WriteFile(out, []byte(text), 0o644)
	})
}

func htmlEscape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;").Replace(s)
}

var nonPkg = regexp.MustCompile(`[^a-z0-9-]+`)

func packageName(name string) string {
	p := strings.Trim(nonPkg.ReplaceAllString(strings.ToLower(name), "-"), "-")
	if p == "" {
		return "vicent-project"
	}
	return p
}

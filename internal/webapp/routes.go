package webapp

import (
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Routes are the pages of the app in dir that its code names: the paths of
// react-router (and the like: `path: "/x"`, `<Route path="/x">`), the
// folders of Next.js (app/ and pages/) and of SvelteKit (src/routes/).
// Only plain paths: none with a parameter or a wildcard. At most 60.
func Routes(dir string) []string {
	found := map[string]bool{}
	files := 0
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if p != dir && (strings.HasPrefix(name, ".") || skipRouteDirs[name]) {
				return filepath.SkipDir
			}
			return nil
		}
		if files++; files > 5000 || d.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		rel, _ := filepath.Rel(dir, p)
		rel = filepath.ToSlash(rel)
		if r, ok := folderRoute(rel); ok {
			found[r] = true
			return nil
		}
		switch path.Ext(name) {
		case ".tsx", ".jsx", ".ts", ".js", ".mjs", ".vue", ".svelte":
		default:
			return nil
		}
		info, err := d.Info()
		if err != nil || info.Size() > 512<<10 {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return nil
		}
		for _, m := range routeProp.FindAllStringSubmatch(string(b), 200) {
			if plainRoute(m[1]) {
				found[cleanRoute(m[1])] = true
			}
		}
		return nil
	})
	out := make([]string, 0, len(found))
	for r := range found {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool {
		if len(out[i]) != len(out[j]) && (out[i] == "/" || out[j] == "/") {
			return out[i] == "/"
		}
		return out[i] < out[j]
	})
	if len(out) > 60 {
		out = out[:60]
	}
	return out
}

var skipRouteDirs = map[string]bool{"node_modules": true, "dist": true, "build": true, "out": true, "coverage": true, "public": true, "static": true, "vendor": true, "test": true, "tests": true, "__tests__": true}

var routeProp = regexp.MustCompile(`\bpath\s*[:=]\s*\{?\s*["'\x60](/[^"'\x60\s{}]*)["'\x60]`)

func plainRoute(r string) bool {
	return strings.HasPrefix(r, "/") && !strings.HasPrefix(r, "//") && len(r) <= 120 && !strings.ContainsAny(r, ":*?#[]()$<>\\") && !strings.HasPrefix(r, "/api/") && r != "/api"
}

func cleanRoute(r string) string {
	if len(r) > 1 {
		r = strings.TrimSuffix(r, "/")
	}
	return r
}

// folderRoute is the page a file is, by the folders of Next.js and SvelteKit.
func folderRoute(rel string) (string, bool) {
	segs := strings.Split(rel, "/")
	if len(segs) > 0 && segs[0] == "src" {
		segs = segs[1:]
	}
	if len(segs) < 2 {
		return "", false
	}
	file := segs[len(segs)-1]
	stem := strings.TrimSuffix(file, path.Ext(file))
	var parts []string
	switch {
	case segs[0] == "app" && stem == "page":
		parts = segs[1 : len(segs)-1]
	case segs[0] == "routes" && file == "+page.svelte":
		parts = segs[1 : len(segs)-1]
	case segs[0] == "pages" && (path.Ext(file) == ".tsx" || path.Ext(file) == ".jsx" || path.Ext(file) == ".js" || path.Ext(file) == ".ts") && !strings.HasPrefix(stem, "_"):
		if len(segs) > 1 && segs[1] == "api" {
			return "", false
		}
		parts = segs[1 : len(segs)-1]
		if stem != "index" {
			parts = append(parts, stem)
		}
	default:
		return "", false
	}
	var keep []string
	for _, s := range parts {
		switch {
		case strings.HasPrefix(s, "(") && strings.HasSuffix(s, ")"): // a group: no segment
		case strings.HasPrefix(s, "[") || strings.HasPrefix(s, "@") || strings.HasPrefix(s, "_"):
			return "", false // a parameter, a slot, a private folder
		default:
			keep = append(keep, s)
		}
	}
	r := "/" + strings.Join(keep, "/")
	return r, plainRoute(r)
}

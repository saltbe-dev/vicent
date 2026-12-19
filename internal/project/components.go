package project

import (
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// ComponentsDir is where a project keeps its shared components.
const ComponentsDir = "src/components"

// Component is a shared component and the frames that use it.
type Component struct {
	Name string `json:"name"`
	File string `json:"file"` // relative, slash-separated
	// Frames are the ids of the frames whose page imports it.
	Frames []string `json:"frames"`
}

var (
	exportRe = regexp.MustCompile(`(?m)^export\s+(?:default\s+)?(?:function|const|class)\s+([A-Z][A-Za-z0-9_]*)`)
	importRe = regexp.MustCompile(`(?s)import\s+(?:type\s+)?([^;]*?)\s+from\s+["']([^"']+)["']`)
	nameRe   = regexp.MustCompile(`[A-Z][A-Za-z0-9_]*`)
)

// maxSource bounds a file read for components.
const maxSource = 1 << 20

// Components lists the exported components of src/components (names
// starting with a capital) and which frames import each one, directly or
// through another component. A project without the folder has none.
func Components(dir string, cfg *Config) ([]Component, error) {
	root := filepath.Join(dir, filepath.FromSlash(ComponentsDir))
	var list []Component
	byFile := map[string][]int{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if os.IsNotExist(err) {
				return filepath.SkipAll
			}
			return err
		}
		if d.IsDir() {
			if d.Name() == "node_modules" || strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if !sourceFile(p) || d.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		rel, _ := filepath.Rel(dir, p)
		rel = filepath.ToSlash(rel)
		src := readSource(p)
		for _, m := range exportRe.FindAllStringSubmatch(src, -1) {
			byFile[rel] = append(byFile[rel], len(list))
			list = append(list, Component{Name: m[1], File: rel, Frames: []string{}})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(list) == 0 || cfg == nil || cfg.FramesDir == "" {
		return list, nil
	}
	// A frame uses what its page imports, and what those import in turn.
	for _, f := range cfg.Frames {
		page := path.Join(cfg.FramesDir, f.ID+".tsx")
		seen := map[string]bool{}
		var visit func(file string)
		visit = func(file string) {
			if seen[file] {
				return
			}
			seen[file] = true
			for _, imp := range imports(dir, file) {
				for _, i := range byFile[imp.file] {
					c := &list[i]
					if (imp.all || imp.names[c.Name]) && !contains(c.Frames, f.ID) {
						c.Frames = append(c.Frames, f.ID)
					}
				}
				if strings.HasPrefix(imp.file, ComponentsDir+"/") {
					visit(imp.file)
				}
			}
		}
		visit(page)
	}
	sort.SliceStable(list, func(a, b int) bool { return len(list[a].Frames) > len(list[b].Frames) })
	return list, nil
}

type imported struct {
	file  string
	names map[string]bool
	all   bool // a default or namespace import: any export
}

// imports lists the project files a source file imports, resolved.
func imports(dir, file string) []imported {
	src := readSource(filepath.Join(dir, filepath.FromSlash(file)))
	var out []imported
	for _, m := range importRe.FindAllStringSubmatch(src, -1) {
		spec, from := m[1], m[2]
		if !strings.HasPrefix(from, ".") {
			continue
		}
		target := resolve(dir, path.Join(path.Dir(file), from))
		if target == "" {
			continue
		}
		imp := imported{file: target, names: map[string]bool{}}
		named := spec
		if i := strings.Index(spec, "{"); i >= 0 {
			if strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(spec[:i]), ",")) != "" {
				imp.all = true // default import beside the named ones
			}
			named = spec[i:]
			for _, part := range strings.Split(strings.Trim(named, "{} \n\t"), ",") {
				f := strings.Fields(strings.TrimPrefix(strings.TrimSpace(part), "type "))
				if len(f) > 0 && nameRe.MatchString(f[0]) {
					imp.names[f[0]] = true
				}
			}
		} else {
			imp.all = true
		}
		out = append(out, imp)
	}
	return out
}

// resolve finds the file an import names (with or without its extension,
// or a folder's index), inside the project.
func resolve(dir, p string) string {
	p = path.Clean(p)
	if strings.HasPrefix(p, "..") || path.IsAbs(p) {
		return ""
	}
	for _, c := range []string{p, p + ".tsx", p + ".ts", p + ".jsx", p + ".js", p + "/index.tsx", p + "/index.ts", p + "/index.jsx", p + "/index.js"} {
		if st, err := os.Stat(filepath.Join(dir, filepath.FromSlash(c))); err == nil && !st.IsDir() && sourceFile(c) {
			return c
		}
	}
	return ""
}

func sourceFile(p string) bool {
	switch path.Ext(filepath.ToSlash(p)) {
	case ".tsx", ".jsx", ".ts", ".js":
		return !strings.HasSuffix(p, ".d.ts") && !strings.Contains(p, ".test.")
	}
	return false
}

func readSource(p string) string {
	f, err := os.Open(p)
	if err != nil {
		return ""
	}
	defer f.Close()
	b := make([]byte, maxSource)
	n, _ := f.Read(b)
	return string(b[:n])
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

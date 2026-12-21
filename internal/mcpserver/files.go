package mcpserver

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

// The project's files, for a CLI whose own file and shell tools are off
// (every CLI but Claude Code, whose own tools have the same limits set on
// its command line): read, list, search, write and edit, inside the
// project's folder only. A link that leads out of it is refused (os.Root),
// and so is every file of environment variables and Git's own folder,
// whatever a request or a file of the project says.

const (
	maxRead    = 256 << 10
	maxWrite   = 2 << 20
	maxListed  = 400
	maxMatches = 100
)

// skipDirs are never listed or searched: built, installed or Git's.
var skipDirs = map[string]bool{".git": true, "node_modules": true, ".next": true, "dist": true, "build": true, ".turbo": true, ".cache": true}

// Refused says why a path of the project may not be used, or "".
func Refused(rel string) string {
	for _, part := range strings.Split(rel, "/") {
		low := strings.ToLower(part)
		switch {
		case low == ".git":
			return "Git's own folder is not for the agent"
		case low == ".env" || strings.HasPrefix(low, ".env."):
			return "files of environment variables are never read or written"
		}
	}
	return ""
}

// clean turns the agent's path into one inside the project ("." for the
// project itself).
func clean(p string) (string, error) {
	p = strings.TrimSpace(strings.ReplaceAll(p, "\\", "/"))
	p = path.Clean("/" + p)[1:]
	if p == "" {
		p = "."
	}
	if why := Refused(p); why != "" {
		return "", errors.New(why)
	}
	return p, nil
}

var fileTools = []map[string]any{
	{
		"name":        "read_project_file",
		"description": "Read a text file of the project. Paths are relative to the project's folder. Long files come in parts: give offset (first line, from 1) and limit (lines).",
		"inputSchema": obj(map[string]any{"path": map[string]any{"type": "string"}, "offset": intProp("First line, from 1."), "limit": intProp("How many lines.")}, "path"),
	},
	{
		"name":        "list_project_files",
		"description": "List the files of the project, or of one of its folders (installed and built folders are left out).",
		"inputSchema": obj(map[string]any{"path": map[string]any{"type": "string", "description": "A folder. Leave out for the whole project."}}),
	},
	{
		"name":        "search_project",
		"description": "Search the project's text files for a regular expression (RE2). Answers file:line: text, at most 100 lines.",
		"inputSchema": obj(map[string]any{"pattern": map[string]any{"type": "string"}, "path": map[string]any{"type": "string", "description": "A folder to search in. Leave out for the whole project."}}, "pattern"),
	},
	{
		"name":        "write_project_file",
		"description": "Write a whole text file of the project (it is created, with its folders, or replaced).",
		"inputSchema": obj(map[string]any{"path": map[string]any{"type": "string"}, "content": map[string]any{"type": "string"}}, "path", "content"),
	},
	{
		"name":        "edit_project_file",
		"description": "Replace one exact piece of text in a file of the project by another. The piece must be found once, unless all is true.",
		"inputSchema": obj(map[string]any{"path": map[string]any{"type": "string"}, "old": map[string]any{"type": "string"}, "new": map[string]any{"type": "string"}, "all": map[string]any{"type": "boolean"}}, "path", "old", "new"),
	},
}

// writing are the file tools that change something.
var writing = map[string]bool{"write_project_file": true, "edit_project_file": true}

func (s *Server) fileCall(name string, args json.RawMessage) (string, error) {
	var a struct {
		Path    string `json:"path"`
		Offset  int    `json:"offset"`
		Limit   int    `json:"limit"`
		Pattern string `json:"pattern"`
		Content string `json:"content"`
		Old     string `json:"old"`
		New     string `json:"new"`
		All     bool   `json:"all"`
	}
	if len(args) > 0 && json.Unmarshal(args, &a) != nil {
		return "", errors.New("bad arguments")
	}
	if writing[name] && s.ReadOnly {
		return "", errors.New("this run only reads")
	}
	rel, err := clean(a.Path)
	if err != nil {
		return "", err
	}
	root, err := os.OpenRoot(s.Files)
	if err != nil {
		return "", err
	}
	defer root.Close()
	switch name {
	case "read_project_file":
		return readText(root, rel, a.Offset, a.Limit)
	case "list_project_files":
		return list(root, rel)
	case "search_project":
		return search(root, rel, a.Pattern)
	case "write_project_file":
		if rel == "." {
			return "", errors.New("give a file's path")
		}
		if len(a.Content) > maxWrite {
			return "", errors.New("the file is too big to write at once")
		}
		if d := path.Dir(rel); d != "." {
			if err := root.MkdirAll(d, 0o755); err != nil {
				return "", err
			}
		}
		if err := root.WriteFile(rel, []byte(a.Content), 0o644); err != nil {
			return "", err
		}
		return "Wrote " + rel + ".", nil
	case "edit_project_file":
		b, err := root.ReadFile(rel)
		if err != nil {
			return "", err
		}
		n := strings.Count(string(b), a.Old)
		switch {
		case a.Old == "":
			return "", errors.New("old is empty")
		case n == 0:
			return "", errors.New("old was not found in " + rel)
		case n > 1 && !a.All:
			return "", fmt.Errorf("old was found %d times in %s: give more of the text around it, or all", n, rel)
		}
		out := strings.Replace(string(b), a.Old, a.New, map[bool]int{true: -1, false: 1}[a.All])
		st, _ := root.Stat(rel)
		mode := fs.FileMode(0o644)
		if st != nil {
			mode = st.Mode().Perm()
		}
		if err := root.WriteFile(rel, []byte(out), mode); err != nil {
			return "", err
		}
		return fmt.Sprintf("Edited %s (%d change(s)).", rel, map[bool]int{true: n, false: 1}[a.All]), nil
	}
	return "", fmt.Errorf("unknown tool %s", name)
}

func readText(root *os.Root, rel string, offset, limit int) (string, error) {
	f, err := root.Open(rel)
	if err != nil {
		return "", err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 64<<20))
	if err != nil {
		return "", err
	}
	if !utf8.Valid(b[:min(len(b), 8<<10)]) || strings.ContainsRune(string(b[:min(len(b), 8<<10)]), 0) {
		return "", errors.New(rel + " is not a text file")
	}
	lines := strings.Split(string(b), "\n")
	if offset < 1 {
		offset = 1
	}
	if limit <= 0 {
		limit = len(lines)
	}
	var out strings.Builder
	for i := offset - 1; i < len(lines) && i < offset-1+limit; i++ {
		if out.Len() > maxRead {
			fmt.Fprintf(&out, "… (more from line %d: read with offset)\n", i+1)
			break
		}
		fmt.Fprintf(&out, "%6d\t%s\n", i+1, lines[i])
	}
	return out.String(), nil
}

// walk calls fn for every file under rel, leaving skipDirs out.
func walk(root *os.Root, rel string, fn func(p string) bool) error {
	return fs.WalkDir(root.FS(), rel, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if p != rel && (skipDirs[d.Name()] || Refused(p) != "") {
				return fs.SkipDir
			}
			return nil
		}
		if Refused(p) != "" || !d.Type().IsRegular() {
			return nil
		}
		if !fn(p) {
			return fs.SkipAll
		}
		return nil
	})
}

func list(root *os.Root, rel string) (string, error) {
	var files []string
	more := false
	err := walk(root, rel, func(p string) bool {
		if len(files) == maxListed {
			more = true
			return false
		}
		files = append(files, p)
		return true
	})
	if err != nil {
		return "", err
	}
	sort.Strings(files)
	out := strings.Join(files, "\n")
	if more {
		out += "\n… (more: list a folder)"
	}
	if out == "" {
		out = "(no files)"
	}
	return out, nil
}

func search(root *os.Root, rel, pattern string) (string, error) {
	re, err := regexp.Compile(pattern)
	if err != nil {
		return "", fmt.Errorf("bad pattern: %v", err)
	}
	var out []string
	_ = walk(root, rel, func(p string) bool {
		f, err := root.Open(p)
		if err != nil {
			return true
		}
		defer f.Close()
		sc := bufio.NewScanner(io.LimitReader(f, 4<<20))
		sc.Buffer(make([]byte, 64<<10), 1<<20)
		for n := 1; sc.Scan(); n++ {
			line := sc.Text()
			if strings.ContainsRune(line, 0) {
				return true // not text
			}
			if re.MatchString(line) {
				if len(line) > 300 {
					line = line[:300] + "…"
				}
				out = append(out, fmt.Sprintf("%s:%d: %s", p, n, line))
				if len(out) == maxMatches {
					return false
				}
			}
		}
		return true
	})
	if len(out) == 0 {
		return "(nothing found)", nil
	}
	return strings.Join(out, "\n"), nil
}

// Package quick makes the small changes a person asks for with a click
// (new words, a color token, a step of spacing) straight in the project's
// source, without the agent, when the source makes it certain what to
// change. Whatever is not certain is ErrNotDirect: the caller asks the agent
// instead, so nothing is ever guessed.
//
// It reads the source as text, not as a syntax tree: it only acts on the
// plain cases (a tag with a literal className, words written between two
// tags or in one string) and leaves the rest.
package quick

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// ErrNotDirect means the source does not make the change certain: ask the
// agent.
var ErrNotDirect = errors.New("this cannot be changed directly")

// ErrNoChange means there is nothing to change (no padding left to remove).
var ErrNoChange = errors.New("nothing to change")

const maxFile = 512 << 10

// Place is where an element is written: a file inside the project, a line
// and a column (as Vicent's source plugin counts them: from 1, the column
// in UTF-16 units), and the element's tag.
type Place struct {
	File      string
	Line, Col int
	Tag       string
}

var placeRe = regexp.MustCompile(`^([A-Za-z0-9_./@+-]{1,180}\.[jt]sx?):(\d{1,6}):(\d{1,5})$`)

// ParsePlace reads "src/frames/home.tsx:12:5".
func ParsePlace(s, tag string) (Place, bool) {
	m := placeRe.FindStringSubmatch(s)
	if m == nil {
		return Place{}, false
	}
	line, _ := strconv.Atoi(m[2])
	col, _ := strconv.Atoi(m[3])
	if line < 1 || col < 1 {
		return Place{}, false
	}
	return Place{File: m[1], Line: line, Col: col, Tag: tag}, true
}

// inside is the path of file in dir, when it is a regular file that is
// really there (no link out of the project).
func inside(dir, file string) (string, error) {
	if file == "" || filepath.IsAbs(file) || strings.Contains(file, `\`) {
		return "", ErrNotDirect
	}
	clean := filepath.Clean(filepath.FromSlash(file))
	if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", ErrNotDirect
	}
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", err
	}
	p, err := filepath.EvalSymlinks(filepath.Join(root, clean))
	if err != nil {
		return "", ErrNotDirect
	}
	if rel, err := filepath.Rel(root, p); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", ErrNotDirect
	}
	for _, part := range strings.Split(filepath.ToSlash(clean), "/") {
		if part == ".git" || part == "node_modules" {
			return "", ErrNotDirect
		}
	}
	st, err := os.Stat(p)
	if err != nil || !st.Mode().IsRegular() || st.Size() > maxFile {
		return "", ErrNotDirect
	}
	return p, nil
}

func write(path string, b []byte) error {
	st, err := os.Stat(path)
	if err != nil {
		return err
	}
	tmp := path + ".vicent-tmp"
	if err := os.WriteFile(tmp, b, st.Mode().Perm()); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// offset is where line:col is in s, or -1.
func offset(s string, line, col int) int {
	at := 0
	for l := 1; l < line; l++ {
		i := strings.IndexByte(s[at:], '\n')
		if i < 0 {
			return -1
		}
		at += i + 1
	}
	units := 1
	for at < len(s) && units < col {
		r, n := utf8.DecodeRuneInString(s[at:])
		if r == '\n' {
			return -1
		}
		units += len(utf16.Encode([]rune{r}))
		at += n
	}
	if units != col || at >= len(s) {
		return -1
	}
	return at
}

// --- an opening tag

type attr struct {
	name       string
	start, end int  // the whole attribute
	vs, ve     int  // its value with the quotes or braces, or 0, 0
	spread     bool // {...props}
}

type tag struct {
	name     string
	nameEnd  int
	attrs    []attr
	end      int // after the >
	selfEnds bool
}

func isName(c byte) bool {
	return c == '_' || c == '-' || c == '.' || c == ':' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

func skipSpace(s string, i int) int {
	for i < len(s) && (s[i] == ' ' || s[i] == '\t' || s[i] == '\n' || s[i] == '\r') {
		i++
	}
	return i
}

// skipString is the index after the string that starts at s[i] (a quote).
func skipString(s string, i int) int {
	q := s[i]
	for j := i + 1; j < len(s); j++ {
		switch {
		case s[j] == '\\':
			j++
		case s[j] == q:
			return j + 1
		case q == '`' && s[j] == '$' && j+1 < len(s) && s[j+1] == '{':
			e := skipBraces(s, j+1)
			if e < 0 {
				return -1
			}
			j = e - 1
		case q != '`' && s[j] == '\n':
			return -1
		}
	}
	return -1
}

// skipBraces is the index after the } that closes the { at s[i].
func skipBraces(s string, i int) int {
	depth := 0
	for j := i; j < len(s); j++ {
		switch c := s[j]; {
		case c == '{':
			depth++
		case c == '}':
			depth--
			if depth == 0 {
				return j + 1
			}
		case c == '"' || c == '\'' || c == '`':
			e := skipString(s, j)
			if e < 0 {
				return -1
			}
			j = e - 1
		case c == '/' && j+1 < len(s) && s[j+1] == '*':
			e := strings.Index(s[j+2:], "*/")
			if e < 0 {
				return -1
			}
			j += e + 3
		case c == '/' && j+1 < len(s) && s[j+1] == '/':
			e := strings.IndexByte(s[j:], '\n')
			if e < 0 {
				return -1
			}
			j += e
		}
	}
	return -1
}

// parseTag reads the JSX opening tag at s[at] ("<").
func parseTag(s string, at int) (tag, bool) {
	var t tag
	if at < 0 || at >= len(s) || s[at] != '<' {
		return t, false
	}
	i := at + 1
	for i < len(s) && isName(s[i]) {
		i++
	}
	t.name, t.nameEnd = s[at+1:i], i
	if t.name == "" {
		return t, false
	}
	for {
		i = skipSpace(s, i)
		if i >= len(s) {
			return t, false
		}
		switch {
		case s[i] == '>':
			t.end = i + 1
			return t, true
		case s[i] == '/' && i+1 < len(s) && s[i+1] == '>':
			t.end, t.selfEnds = i+2, true
			return t, true
		case s[i] == '{':
			e := skipBraces(s, i)
			if e < 0 {
				return t, false
			}
			t.attrs = append(t.attrs, attr{start: i, end: e, spread: strings.HasPrefix(strings.TrimSpace(s[i+1:e]), "...")})
			i = e
		case isName(s[i]):
			a := attr{start: i}
			for i < len(s) && isName(s[i]) {
				i++
			}
			a.name, a.end = s[a.start:i], i
			if j := skipSpace(s, i); j < len(s) && s[j] == '=' {
				j = skipSpace(s, j+1)
				if j >= len(s) {
					return t, false
				}
				e := -1
				switch s[j] {
				case '"', '\'':
					if k := strings.IndexByte(s[j+1:], s[j]); k >= 0 {
						e = j + k + 2
					}
				case '{':
					e = skipBraces(s, j)
				}
				if e < 0 {
					return t, false
				}
				a.vs, a.ve, a.end = j, e, e
				i = e
			}
			t.attrs = append(t.attrs, a)
		default:
			return t, false
		}
	}
}

// tagAt reads the file and the tag written at p.
func tagAt(dir string, p Place) (path, src string, t tag, err error) {
	if path, err = inside(dir, p.File); err != nil {
		return
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return
	}
	src = string(b)
	at := offset(src, p.Line, p.Col)
	var ok bool
	if t, ok = parseTag(src, at); !ok || t.name != p.Tag {
		err = ErrNotDirect // the source is not what the page was made from
	}
	return
}

// --- classes

// literal is the plain string inside an attribute's value ("a b", {"a b"},
// {`a b`}), as the range of its text, when it is one.
func literal(s string, a attr) (int, int, bool) {
	if a.vs == a.ve {
		return 0, 0, false
	}
	v := s[a.vs:a.ve]
	from, to := a.vs, a.ve
	if v[0] == '{' {
		in := strings.TrimSpace(v[1 : len(v)-1])
		if len(in) < 2 {
			return 0, 0, false
		}
		from = a.vs + strings.Index(v, in)
		to = from + len(in)
		v = in
	}
	q := v[0]
	if q != '"' && q != '\'' && q != '`' || v[len(v)-1] != q {
		return 0, 0, false
	}
	body := v[1 : len(v)-1]
	if strings.ContainsAny(body, "\\\n"+string(q)) || q == '`' && strings.Contains(body, "${") {
		return 0, 0, false
	}
	return from + 1, to - 1, true
}

// Classes changes the classes of the element written at p: f is given the
// ones it has and answers the ones it should have (false: not directly).
// It answers the file changed.
func Classes(dir string, p Place, f func([]string) ([]string, error)) (string, error) {
	path, src, t, err := tagAt(dir, p)
	if err != nil {
		return "", err
	}
	var cls *attr
	for i := range t.attrs {
		a := &t.attrs[i]
		if a.spread {
			return "", ErrNotDirect // what is spread may bring its own classes
		}
		if a.name == "className" || a.name == "class" {
			if cls != nil {
				return "", ErrNotDirect
			}
			cls = a
		}
	}
	var out string
	if cls == nil {
		next, err := f(nil)
		if err != nil {
			return "", err
		}
		if len(next) == 0 {
			return "", ErrNoChange
		}
		out = src[:t.nameEnd] + ` className="` + strings.Join(next, " ") + `"` + src[t.nameEnd:]
	} else {
		from, to, ok := literal(src, *cls)
		if !ok {
			return "", ErrNotDirect
		}
		was := strings.Fields(src[from:to])
		next, err := f(append([]string(nil), was...))
		if err != nil {
			return "", err
		}
		if strings.Join(next, " ") == strings.Join(was, " ") {
			return "", ErrNoChange
		}
		for _, c := range next {
			if !classRe.MatchString(c) {
				return "", ErrNotDirect
			}
		}
		out = src[:from] + strings.Join(next, " ") + src[to:]
	}
	return p.File, write(path, []byte(out))
}

var classRe = regexp.MustCompile(`^[A-Za-z0-9_./:%!\[\]()#,+*-]{1,80}$`)

var colorRe = regexp.MustCompile(`^(inherit|current|transparent|black|white|[a-z]+-(50|[1-9]00|950)|\[(#|rgb|hsl|oklch|oklab|color\(|var\()[^\]]*\])(/[0-9.]+|/\[[^\]]+\])?$`)

// SetColor makes name (a color token's class name: "primary") the text or
// the background color among classes.
func SetColor(classes []string, on, name string, tokens []string) ([]string, error) {
	prefix := "text-"
	if on == "background" {
		prefix = "bg-"
	} else if on != "text" {
		return nil, ErrNotDirect
	}
	isColor := func(v string) bool {
		base, _, _ := strings.Cut(v, "/")
		for _, t := range tokens {
			if base == t {
				return true
			}
		}
		return colorRe.MatchString(v)
	}
	want := prefix + name
	out := make([]string, 0, len(classes)+1)
	put := false
	for _, c := range classes {
		if strings.HasPrefix(c, prefix) && isColor(strings.TrimPrefix(c, prefix)) {
			if !put {
				out = append(out, want)
				put = true
			}
			continue
		}
		if strings.HasPrefix(c, "!"+prefix) || strings.HasSuffix(c, "!") && strings.HasPrefix(c, prefix) {
			return nil, ErrNotDirect // an important color would win over ours
		}
		out = append(out, c)
	}
	if !put {
		out = append(out, want)
	}
	return out, nil
}

// scale is Tailwind's spacing scale, the steps a click moves along.
var scale = []float64{0, 0.5, 1, 1.5, 2, 2.5, 3, 3.5, 4, 5, 6, 7, 8, 9, 10, 11, 12, 14, 16, 20, 24, 28, 32, 36, 40, 44, 48, 52, 56, 60, 64, 72, 80, 96}

var spaceRe = map[string]*regexp.Regexp{
	"padding": regexp.MustCompile(`^(p[xytrblse]?)-(\d+(?:\.\d+)?|px)$`),
	"gap":     regexp.MustCompile(`^(gap(?:-[xy])?|space-[xy])-(\d+(?:\.\d+)?|px)$`),
}

var spaceAny = map[string]*regexp.Regexp{
	"padding": regexp.MustCompile(`(^|:)!?p[xytrblse]?-`),
	"gap":     regexp.MustCompile(`(^|:)!?(gap(-[xy])?|space-[xy])-`),
}

func stepValue(v string, step int) string {
	n := 0.25 // px
	if v != "px" {
		n, _ = strconv.ParseFloat(v, 64)
	}
	if step > 0 {
		for _, s := range scale {
			if s > n {
				return strconv.FormatFloat(s, 'f', -1, 64)
			}
		}
		return v
	}
	for i := len(scale) - 1; i >= 0; i-- {
		if scale[i] < n {
			return strconv.FormatFloat(scale[i], 'f', -1, 64)
		}
	}
	return v
}

// StepSpace moves the padding or the gap among classes one step along the
// spacing scale. computed is the element's padding or gap in the page
// ("0px", "8px 16px", "normal"): with no class for it and none in the page,
// a first step is added.
func StepSpace(classes []string, on string, step int, computed string) ([]string, error) {
	re := spaceRe[on]
	if re == nil || step == 0 {
		return nil, ErrNotDirect
	}
	out := make([]string, len(classes))
	found, moved := false, false
	for i, c := range classes {
		out[i] = c
		if m := re.FindStringSubmatch(c); m != nil {
			found = true
			if v := stepValue(m[2], step); v != m[2] {
				out[i] = m[1] + "-" + v
				moved = true
			}
		} else if spaceAny[on].MatchString(c) {
			return nil, ErrNotDirect // a breakpoint, an arbitrary value: not ours to step
		}
	}
	if found {
		if !moved {
			return nil, ErrNoChange
		}
		return out, nil
	}
	none := true
	for _, f := range strings.Fields(computed) {
		if f != "0px" && f != "normal" && f != "0" {
			none = false
		}
	}
	if !none {
		return nil, ErrNotDirect // it has some, from somewhere else
	}
	if step < 0 {
		return nil, ErrNoChange
	}
	if on == "gap" {
		return append(out, "gap-2"), nil
	}
	return append(out, "p-2"), nil
}

// --- words

var wsRe = regexp.MustCompile(`\s+`)

func norm(s string) string { return strings.TrimSpace(wsRe.ReplaceAllString(s, " ")) }

// jsxText is to as it is written between two tags.
func jsxText(to string) string {
	if !strings.ContainsAny(to, "{}<>&") {
		return to
	}
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	_ = e.Encode(to)
	return "{" + strings.TrimSpace(b.String()) + "}"
}

type found struct {
	path, file string
	from, to   int
	quoted     byte
}

// Text rewrites an element's words, from to to. It looks first where the
// element is written (p, when known); else for the one place in the
// project's source where exactly those words are written, between two tags
// or as one string. It answers the file changed.
func Text(dir string, p *Place, from, to string) (string, error) {
	from, to = norm(from), norm(to)
	if from == "" || to == "" || from == to || len(to) > 300 || strings.IndexFunc(to, func(r rune) bool { return r < 0x20 || r == 0x7f || r == 0x2028 || r == 0x2029 }) >= 0 {
		return "", ErrNotDirect
	}
	if p != nil {
		if path, src, t, err := tagAt(dir, *p); err == nil && !t.selfEnds {
			if end := strings.IndexByte(src[t.end:], '<'); end >= 0 {
				body := src[t.end : t.end+end]
				if strings.HasPrefix(src[t.end+end:], "</"+t.name) && !strings.ContainsAny(body, "{}") && norm(body) == from {
					return p.File, write(path, []byte(src[:t.end]+around(body, jsxText(to))+src[t.end+end:]))
				}
			}
		}
	}
	// Anywhere in the source, when there is one place only.
	words := strings.Fields(from)
	for i := range words {
		words[i] = regexp.QuoteMeta(words[i])
	}
	between := regexp.MustCompile(`>(\s*` + strings.Join(words, `\s+`) + `\s*)<`)
	var all []found
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", err
	}
	files := 0
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if path != root && (strings.HasPrefix(name, ".") || name == "node_modules" || name == "dist" || name == "build" || name == "vicent") {
				return filepath.SkipDir
			}
			return nil
		}
		ext := filepath.Ext(name)
		jsx := ext == ".tsx" || ext == ".jsx"
		if !jsx && ext != ".ts" && ext != ".js" || !d.Type().IsRegular() {
			return nil
		}
		if files++; files > 3000 {
			return fs.SkipAll
		}
		st, err := d.Info()
		if err != nil || st.Size() > maxFile {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		src := string(b)
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		if jsx {
			for _, m := range between.FindAllStringSubmatchIndex(src, -1) {
				all = append(all, found{path: path, file: rel, from: m[2], to: m[3]})
			}
		}
		for _, q := range []byte{'"', '\'', '`'} {
			needle := string(q) + from + string(q)
			for at := 0; ; {
				i := strings.Index(src[at:], needle)
				if i < 0 {
					break
				}
				all = append(all, found{path: path, file: rel, from: at + i + 1, to: at + i + 1 + len(from), quoted: q})
				at += i + len(needle)
			}
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	if len(all) != 1 {
		return "", ErrNotDirect // nowhere as written (it is computed), or in several places
	}
	f := all[0]
	b, err := os.ReadFile(f.path)
	if err != nil {
		return "", err
	}
	src := string(b)
	var put string
	if f.quoted == 0 {
		put = around(src[f.from:f.to], jsxText(to))
	} else {
		if strings.ContainsAny(to, "\\\"'`") || strings.Contains(to, "${") {
			return "", ErrNotDirect // would need escaping that depends on where the string is
		}
		put = to
	}
	return f.file, write(f.path, []byte(src[:f.from]+put+src[f.to:]))
}

// around is text with the space body had before and after its words.
func around(body, text string) string {
	lead := body[:len(body)-len(strings.TrimLeft(body, " \t\r\n"))]
	trail := body[len(strings.TrimRight(body, " \t\r\n")):]
	return lead + text + trail
}

// Describe is a short title for a change of words.
func Describe(from, to string) string {
	cut := func(s string) string {
		if r := []rune(s); len(r) > 28 {
			return string(r[:27]) + "…"
		}
		return s
	}
	return fmt.Sprintf("Text “%s” → “%s”", cut(norm(from)), cut(norm(to)))
}

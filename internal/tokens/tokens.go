// Package tokens reads and changes a design project's tokens.json (the
// Design Tokens format: groups of {"$value": …}, with "$type" inherited
// from the groups), keeping the file's order and everything it does not
// know.
//
// Each token is a CSS variable named after its path: color.primary is
// --color-primary. The project's Vite plugin makes the CSS.
package tokens

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// File is the tokens file in a project.
const File = "tokens.json"

// Token is one design token.
type Token struct {
	Path        string `json:"path"` // color.primary
	Type        string `json:"type,omitempty"`
	Value       string `json:"value"` // as CSS
	Var         string `json:"var"`   // --color-primary
	Description string `json:"description,omitempty"`
}

var (
	// ErrNoToken is a path that names no token.
	ErrNoToken = errors.New("no such token")
	name       = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
	bare       = regexp.MustCompile(`^[\w-]+$`)
)

// Load lists the project's tokens, in the file's order. A project without
// tokens.json has none.
func Load(dir string) ([]Token, error) {
	root, err := read(dir)
	if err != nil {
		return nil, err
	}
	var out []Token
	var walk func(o *object, names []string, typ string)
	walk = func(o *object, names []string, typ string) {
		if t, ok := o.get("$type").(string); ok {
			typ = t
		}
		if v, ok := o.has("$value"); ok {
			if len(names) < 2 {
				return
			}
			css, ok := CSS(typ, v)
			if !ok {
				return
			}
			d, _ := o.get("$description").(string)
			out = append(out, Token{Path: strings.Join(names, "."), Type: typ, Value: css, Var: "--" + strings.Join(names, "-"), Description: d})
			return
		}
		for _, k := range o.keys {
			if strings.HasPrefix(k, "$") || !name.MatchString(k) {
				continue
			}
			if c, ok := o.vals[k].(*object); ok {
				walk(c, append(append([]string{}, names...), k), typ)
			}
		}
	}
	if root != nil {
		walk(root, nil, "")
	}
	return out, nil
}

// CSS is a token's value as CSS (the project's Vite plugin does the same).
func CSS(typ string, v any) (string, bool) {
	switch x := v.(type) {
	case string:
		if !SafeValue(x) {
			return "", false
		}
		if typ == "fontFamily" && !strings.Contains(x, ",") && strings.ContainsAny(x, " \t") {
			return strconv.Quote(x), true
		}
		return x, true
	case json.Number:
		return x.String(), true
	case []any:
		parts := make([]string, len(x))
		for i, e := range x {
			s, ok := e.(string)
			if !ok {
				return "", false
			}
			if bare.MatchString(s) {
				parts[i] = s
			} else {
				parts[i] = strconv.Quote(s)
			}
		}
		return strings.Join(parts, ", "), true
	case *object:
		if n, ok := x.get("value").(json.Number); ok {
			if u, ok := x.get("unit").(string); ok {
				return n.String() + u, SafeValue(u)
			}
		}
		if h, ok := x.get("hex").(string); ok && SafeValue(h) {
			return h, true
		}
		if cs, _ := x.get("colorSpace").(string); cs == "srgb" {
			if c, ok := x.get("components").([]any); ok && len(c) == 3 {
				var rgb [3]int
				for i, e := range c {
					n, ok := e.(json.Number)
					f, err := n.Float64()
					if !ok || err != nil {
						return "", false
					}
					rgb[i] = int(math.Round(f * 255))
				}
				out := fmt.Sprintf("rgb(%d %d %d", rgb[0], rgb[1], rgb[2])
				if a, ok := x.get("alpha").(json.Number); ok && a.String() != "1" {
					out += " / " + a.String()
				}
				return out + ")", true
			}
		}
	}
	return "", false
}

// SafeValue reports whether a value can go into the CSS as it is: it
// cannot end the rule or the file.
func SafeValue(v string) bool {
	v = strings.TrimSpace(v)
	return v != "" && len(v) <= 500 && !strings.ContainsAny(v, ";{}\n\r") && !strings.Contains(v, "</") &&
		!strings.Contains(v, "/*") && !strings.Contains(v, "*/")
}

// Set changes one token's value (as CSS). It keeps the token's form: an
// array stays an array (a font list), a {value, unit} stays one.
func Set(dir, path, value string) (Token, error) {
	value = strings.TrimSpace(value)
	if !SafeValue(value) {
		return Token{}, fmt.Errorf("%q cannot be a token's value", value)
	}
	root, err := read(dir)
	if err != nil {
		return Token{}, err
	}
	if root == nil {
		return Token{}, ErrNoToken
	}
	names := strings.Split(path, ".")
	o := root
	for _, n := range names {
		c, ok := o.vals[n].(*object)
		if !ok || !name.MatchString(n) {
			return Token{}, ErrNoToken
		}
		o = c
	}
	old, ok := o.has("$value")
	if !ok {
		return Token{}, ErrNoToken
	}
	var nv any = value
	switch x := old.(type) {
	case []any:
		var list []any
		for _, p := range strings.Split(value, ",") {
			if p = strings.Trim(strings.TrimSpace(p), `"'`); p != "" {
				list = append(list, p)
			}
		}
		nv = list
	case *object:
		if _, ok := x.get("unit").(string); ok {
			if m := regexp.MustCompile(`^(-?[0-9.]+)([a-z%]*)$`).FindStringSubmatch(value); m != nil && m[2] != "" {
				c := x.clone()
				c.set("value", json.Number(m[1]))
				c.set("unit", m[2])
				nv = c
			}
		} else if _, ok := x.get("hex").(string); ok && regexp.MustCompile(`^#[0-9a-fA-F]{6}$`).MatchString(value) {
			c := x.clone()
			c.set("hex", strings.ToLower(value))
			r, _ := strconv.ParseUint(value[1:3], 16, 8)
			g, _ := strconv.ParseUint(value[3:5], 16, 8)
			b, _ := strconv.ParseUint(value[5:7], 16, 8)
			c.set("components", []any{num(float64(r) / 255), num(float64(g) / 255), num(float64(b) / 255)})
			nv = c
		}
	}
	o.set("$value", nv)
	if err := write(dir, root); err != nil {
		return Token{}, err
	}
	list, err := Load(dir)
	if err != nil {
		return Token{}, err
	}
	for _, t := range list {
		if t.Path == path {
			return t, nil
		}
	}
	return Token{}, ErrNoToken
}

func num(f float64) json.Number {
	return json.Number(strconv.FormatFloat(math.Round(f*1e4)/1e4, 'f', -1, 64))
}

func read(dir string) (*object, error) {
	b, err := os.ReadFile(filepath.Join(dir, File))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	v, err := decode(dec)
	if err != nil {
		return nil, fmt.Errorf("tokens.json: %w", err)
	}
	o, ok := v.(*object)
	if !ok {
		return nil, errors.New("tokens.json: not an object")
	}
	return o, nil
}

func write(dir string, root *object) error {
	var buf bytes.Buffer
	encode(&buf, root, "")
	buf.WriteByte('\n')
	// In place, not renamed over: the dev server's watcher keeps following
	// the file.
	return os.WriteFile(filepath.Join(dir, File), buf.Bytes(), 0o644)
}

// object is a JSON object that keeps its keys' order.
type object struct {
	keys []string
	vals map[string]any
}

func (o *object) get(k string) any { return o.vals[k] }

func (o *object) has(k string) (any, bool) {
	v, ok := o.vals[k]
	return v, ok
}

func (o *object) set(k string, v any) {
	if _, ok := o.vals[k]; !ok {
		o.keys = append(o.keys, k)
	}
	o.vals[k] = v
}

func (o *object) clone() *object {
	c := &object{keys: append([]string{}, o.keys...), vals: map[string]any{}}
	for k, v := range o.vals {
		c.vals[k] = v
	}
	return c
}

func decode(dec *json.Decoder) (any, error) {
	t, err := dec.Token()
	if err != nil {
		return nil, err
	}
	switch d := t.(type) {
	case json.Delim:
		switch d {
		case '{':
			o := &object{vals: map[string]any{}}
			for dec.More() {
				kt, err := dec.Token()
				if err != nil {
					return nil, err
				}
				k, _ := kt.(string)
				v, err := decode(dec)
				if err != nil {
					return nil, err
				}
				o.set(k, v)
			}
			if _, err := dec.Token(); err != nil {
				return nil, err
			}
			return o, nil
		case '[':
			var a []any
			for dec.More() {
				v, err := decode(dec)
				if err != nil {
					return nil, err
				}
				a = append(a, v)
			}
			if _, err := dec.Token(); err != nil {
				return nil, err
			}
			if a == nil {
				a = []any{}
			}
			return a, nil
		}
		return nil, fmt.Errorf("unexpected %v", d)
	default:
		return t, nil
	}
}

func encode(w io.Writer, v any, indent string) { encodeIn(w, v, indent, false) }

func encodeIn(w io.Writer, v any, indent string, inline bool) {
	in := indent + "  "
	switch x := v.(type) {
	case *object:
		if len(x.keys) == 0 {
			io.WriteString(w, "{}")
			return
		}
		// A token on one line, as people write them.
		if _, ok := x.vals["$value"]; inline || ok && flat(x) {
			io.WriteString(w, "{ ")
			for i, k := range x.keys {
				if i > 0 {
					io.WriteString(w, ", ")
				}
				kb, _ := json.Marshal(k)
				w.Write(kb)
				io.WriteString(w, ": ")
				encodeIn(w, x.vals[k], in, true)
			}
			io.WriteString(w, " }")
			return
		}
		io.WriteString(w, "{\n")
		for i, k := range x.keys {
			kb, _ := json.Marshal(k)
			io.WriteString(w, in)
			w.Write(kb)
			io.WriteString(w, ": ")
			encode(w, x.vals[k], in)
			if i < len(x.keys)-1 {
				io.WriteString(w, ",")
			}
			io.WriteString(w, "\n")
		}
		io.WriteString(w, indent+"}")
	case []any:
		io.WriteString(w, "[")
		for i, e := range x {
			if i > 0 {
				io.WriteString(w, ", ")
			}
			encodeIn(w, e, in, inline)
		}
		io.WriteString(w, "]")
	case json.Number:
		io.WriteString(w, x.String())
	default:
		b, _ := json.Marshal(x)
		w.Write(b)
	}
}

// flat: an object of scalars and short lists, written on one line.
func flat(o *object) bool {
	for _, v := range o.vals {
		switch x := v.(type) {
		case *object:
			if !flat(x) {
				return false
			}
		case []any:
			for _, e := range x {
				if _, ok := e.(*object); ok {
					return false
				}
			}
		}
	}
	return true
}

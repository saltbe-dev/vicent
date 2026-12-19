package photo

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"strings"
	"unicode/utf16"
)

// ActionSet is a set of Photoshop actions (.atn). Vicent reads its names
// and steps; the actions themselves run only in Photoshop.
type ActionSet struct {
	Name    string
	Actions []Action
	// Partial is true when the file was read only in part (a step Vicent
	// could not follow): the actions after it are missing.
	Partial bool
}

// Action is one action and the names of its steps ("Curves", "Levels"...).
type Action struct {
	Name  string
	Steps []string
}

// ParseATN reads an action set.
func ParseATN(data []byte) (*ActionSet, error) {
	r := &atnReader{b: data}
	version := r.u32()
	if r.err != nil || (version != 16 && version != 12) {
		return nil, errors.New("not a Photoshop action set (.atn)")
	}
	set := &ActionSet{Name: r.unicode()}
	r.u8() // expanded
	n := int(r.u32())
	if r.err != nil || n < 0 || n > 10000 {
		return nil, errors.New("not a Photoshop action set (.atn)")
	}
	for range n {
		var a Action
		r.u16() // index
		r.u8()  // shift
		r.u8()  // command
		r.u16() // color
		a.Name = r.unicode()
		r.u8() // expanded
		steps := int(r.u32())
		if r.err != nil || steps < 0 || steps > 100000 {
			set.Partial = true
			break
		}
		for range steps {
			r.u8() // expanded
			r.u8() // enabled
			r.u8() // with dialog
			r.u8() // dialog options
			var event string
			switch r.key4() {
			case "TEXT":
				event = r.ascii()
			case "long":
				event = r.key4()
			default:
				r.fail("event")
			}
			name := r.ascii()
			if r.i32() == -1 {
				r.descriptor(0)
			}
			if r.err != nil {
				break
			}
			if name == "" {
				name = event
			}
			if len(a.Steps) < 200 {
				a.Steps = append(a.Steps, name)
			}
		}
		if r.err != nil {
			if a.Name != "" {
				set.Actions = append(set.Actions, a)
			}
			set.Partial = true
			break
		}
		set.Actions = append(set.Actions, a)
	}
	if set.Name == "" && len(set.Actions) == 0 {
		return nil, errors.New("not a Photoshop action set (.atn)")
	}
	return set, nil
}

type atnReader struct {
	b   []byte
	i   int
	err error
}

func (r *atnReader) fail(what string) {
	if r.err == nil {
		r.err = fmt.Errorf("bad %s at %d", what, r.i)
	}
}

func (r *atnReader) take(n int) []byte {
	if r.err != nil || n < 0 || r.i+n > len(r.b) {
		r.fail("length")
		return nil
	}
	s := r.b[r.i : r.i+n]
	r.i += n
	return s
}

func (r *atnReader) u8() byte {
	b := r.take(1)
	if b == nil {
		return 0
	}
	return b[0]
}

func (r *atnReader) u16() uint16 {
	b := r.take(2)
	if b == nil {
		return 0
	}
	return binary.BigEndian.Uint16(b)
}

func (r *atnReader) u32() uint32 {
	b := r.take(4)
	if b == nil {
		return 0
	}
	return binary.BigEndian.Uint32(b)
}

func (r *atnReader) i32() int32 { return int32(r.u32()) }

func (r *atnReader) key4() string { return string(r.take(4)) }

// unicode is a length (in UTF-16 units, with the final zero) and the text.
func (r *atnReader) unicode() string {
	n := int(r.u32())
	if n > 1<<16 {
		r.fail("text")
		return ""
	}
	b := r.take(n * 2)
	u := make([]uint16, 0, n)
	for i := 0; i+1 < len(b); i += 2 {
		if c := binary.BigEndian.Uint16(b[i:]); c != 0 {
			u = append(u, c)
		}
	}
	return string(utf16.Decode(u))
}

func (r *atnReader) ascii() string {
	n := int(r.u32())
	if n > 1<<16 {
		r.fail("text")
		return ""
	}
	return strings.TrimRight(string(r.take(n)), "\x00")
}

// id is a class or key id: a length and a string, or four characters when
// the length is zero.
func (r *atnReader) id() string {
	n := int(r.u32())
	if n == 0 {
		return r.key4()
	}
	if n > 1<<16 {
		r.fail("id")
		return ""
	}
	return string(r.take(n))
}

func (r *atnReader) descriptor(depth int) {
	if depth > 32 {
		r.fail("depth")
		return
	}
	r.unicode() // class name
	r.id()      // class id
	n := int(r.u32())
	if n > 100000 {
		r.fail("items")
		return
	}
	for i := 0; i < n && r.err == nil; i++ {
		r.id()
		r.value(r.key4(), depth)
	}
}

func (r *atnReader) value(t string, depth int) {
	if depth > 32 {
		r.fail("depth")
		return
	}
	switch t {
	case "obj ":
		r.reference()
	case "Objc", "GlbO":
		r.descriptor(depth + 1)
	case "VlLs":
		n := int(r.u32())
		if n > 100000 {
			r.fail("list")
			return
		}
		for i := 0; i < n && r.err == nil; i++ {
			r.value(r.key4(), depth+1)
		}
	case "doub":
		r.take(8)
	case "UntF":
		r.take(4)
		r.take(8)
	case "UnFl":
		r.take(4)
		n := int(r.u32())
		if n > 1<<20 {
			r.fail("floats")
			return
		}
		r.take(n * 8)
	case "TEXT":
		r.unicode()
	case "enum":
		r.id()
		r.id()
	case "long":
		r.take(4)
	case "comp":
		r.take(8)
	case "bool":
		r.take(1)
	case "type", "GlbC":
		r.unicode()
		r.id()
	case "alis", "tdta", "Pth ":
		n := r.u32()
		if n > math.MaxInt32 {
			r.fail("data")
			return
		}
		r.take(int(n))
	case "ObAr":
		r.objectArray(depth)
	default:
		r.fail("type " + t)
	}
}

func (r *atnReader) reference() {
	n := int(r.u32())
	if n > 10000 {
		r.fail("reference")
		return
	}
	for i := 0; i < n && r.err == nil; i++ {
		switch r.key4() {
		case "prop":
			r.unicode()
			r.id()
			r.id()
		case "Clss":
			r.unicode()
			r.id()
		case "Enmr":
			r.unicode()
			r.id()
			r.id()
			r.id()
		case "rele":
			r.unicode()
			r.id()
			r.take(4)
		case "Idnt", "indx":
			r.take(4)
		case "name":
			r.unicode()
			r.id()
			r.unicode()
		default:
			r.fail("reference item")
		}
	}
}

// objectArray: a count, a class, then items that are each a key, a type
// ("UnFl" in practice) and its values.
func (r *atnReader) objectArray(depth int) {
	count := int(r.u32())
	r.unicode()
	r.id()
	n := int(r.u32())
	if n > 10000 || count > 1<<20 {
		r.fail("object array")
		return
	}
	for i := 0; i < n && r.err == nil; i++ {
		r.id()
		t := r.key4()
		if t == "UnFl" {
			r.take(4)
			k := int(r.u32())
			if k > 1<<20 {
				r.fail("floats")
				return
			}
			r.take(k * 8)
			continue
		}
		r.value(t, depth+1)
	}
}

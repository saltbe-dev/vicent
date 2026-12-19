// Package presets is Vicent's library of photo presets: Lightroom presets
// (.xmp, .lrtemplate), LUTs (.cube) and Photoshop action sets (.atn).
//
// Importing copies the file into Vicent's data (the person's own file is
// never changed). Each preset gets tags read from what it does to a sample
// photo, and can get a description and more tags from the person's own
// Claude Code. Previews are rendered on demand and kept in a cache.
package presets

import (
	"archive/zip"
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/saltbe-dev/vicent/internal/photo"
)

// Kind is what a preset is.
type Kind string

const (
	Lightroom Kind = "lightroom" // .xmp or .lrtemplate
	LUT       Kind = "lut"       // .cube
	Action    Kind = "action"    // .atn, runs only in Photoshop
)

// Preset is one preset in the library.
type Preset struct {
	ID    string    `json:"id"`
	Name  string    `json:"name"`
	Kind  Kind      `json:"kind"`
	Group string    `json:"group,omitempty"`
	File  string    `json:"file"` // the imported file's name
	Hash  string    `json:"hash"`
	Added time.Time `json:"added"`
	// Description and Tags come from the AI (or the person); Auto tags from
	// what the preset does to the sample photo.
	Description string     `json:"description,omitempty"`
	Tags        []string   `json:"tags"`
	Auto        []string   `json:"auto"`
	Described   *time.Time `json:"described,omitempty"`
	// Settings says what the preset does, one line each.
	Settings []string `json:"settings"`
	// Unsupported is what the preview does not show.
	Unsupported []string       `json:"unsupported,omitempty"`
	Actions     []photo.Action `json:"actions,omitempty"`
	Partial     bool           `json:"partial,omitempty"`
	// Preview is false for Photoshop actions: they run only in Photoshop.
	Preview bool `json:"preview"`
}

// Limits on what is imported.
const (
	MaxFile    = 32 << 20  // one preset file
	MaxArchive = 256 << 20 // a .zip of presets, uncompressed
	MaxEntries = 2000      // files in a .zip
)

// Library is the presets on disk, under Dir.
type Library struct {
	Dir string

	mu      sync.Mutex
	presets map[string]*Preset
	looks   map[string]any // parsed: photo.Params or *photo.LUT

	lookCache map[string]*image.NRGBA // a photo with a preset, for editing
	lookOrder []string
}

// Open loads the library (an empty one when Dir does not exist).
func Open(dir string) (*Library, error) {
	l := &Library{Dir: dir, presets: map[string]*Preset{}, looks: map[string]any{}}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	for _, e := range ents {
		if !e.IsDir() || !validID(e.Name()) {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name(), "preset.json"))
		if err != nil {
			continue
		}
		var p Preset
		if json.Unmarshal(b, &p) == nil && p.ID == e.Name() {
			if p.Tags == nil {
				p.Tags = []string{}
			}
			l.presets[p.ID] = &p
		}
	}
	return l, nil
}

func validID(s string) bool {
	if len(s) != 12 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

func newID() string {
	b := make([]byte, 6)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// List is every preset, newest first.
func (l *Library) List() []Preset {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]Preset, 0, len(l.presets))
	for _, p := range l.presets {
		out = append(out, *p)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].Added.Equal(out[j].Added) {
			return out[i].Added.After(out[j].Added)
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// ErrNotFound is a preset that is not in the library.
var ErrNotFound = errors.New("no such preset")

// Get is one preset.
func (l *Library) Get(id string) (Preset, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	p, ok := l.presets[id]
	if !ok {
		return Preset{}, ErrNotFound
	}
	return *p, nil
}

// Skipped is a file an import did not add, and why.
type Skipped struct {
	File   string `json:"file"`
	Reason string `json:"reason"`
}

// Import adds the presets in a file (or in a .zip of them).
func (l *Library) Import(name string, data []byte) ([]Preset, []Skipped) {
	name = filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	if strings.EqualFold(path.Ext(name), ".zip") {
		return l.importZip(name, data)
	}
	p, err := l.add(name, data)
	if err != nil {
		return nil, []Skipped{{name, err.Error()}}
	}
	return []Preset{p}, nil
}

func (l *Library) importZip(name string, data []byte) ([]Preset, []Skipped) {
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, []Skipped{{name, "not a valid .zip"}}
	}
	if len(z.File) > MaxEntries {
		return nil, []Skipped{{name, fmt.Sprintf("too many files in it (at most %d)", MaxEntries)}}
	}
	var added []Preset
	var skipped []Skipped
	var total int64
	for _, f := range z.File {
		base := path.Base(f.Name)
		if f.FileInfo().IsDir() || strings.HasPrefix(f.Name, "__MACOSX/") || strings.HasPrefix(base, ".") {
			continue
		}
		ext := strings.ToLower(path.Ext(base))
		if !Supported(ext) {
			if ext != ".txt" && ext != ".pdf" && ext != ".jpg" && ext != ".png" && ext != ".md" && ext != ".rtf" {
				skipped = append(skipped, Skipped{base, "not a preset Vicent reads"})
			}
			continue
		}
		if f.UncompressedSize64 > MaxFile {
			skipped = append(skipped, Skipped{base, "too big"})
			continue
		}
		total += int64(f.UncompressedSize64)
		if total > MaxArchive {
			skipped = append(skipped, Skipped{base, "the .zip is too big"})
			break
		}
		rc, err := f.Open()
		if err != nil {
			skipped = append(skipped, Skipped{base, err.Error()})
			continue
		}
		b, err := io.ReadAll(io.LimitReader(rc, MaxFile+1))
		rc.Close()
		if err != nil || len(b) > MaxFile {
			skipped = append(skipped, Skipped{base, "could not read it"})
			continue
		}
		p, err := l.add(base, b)
		if err != nil {
			skipped = append(skipped, Skipped{base, err.Error()})
			continue
		}
		added = append(added, p)
	}
	if len(added) == 0 && len(skipped) == 0 {
		skipped = append(skipped, Skipped{name, "no presets in it"})
	}
	return added, skipped
}

// Supported reports whether Vicent imports files with this extension.
func Supported(ext string) bool {
	switch strings.ToLower(ext) {
	case ".xmp", ".lrtemplate", ".cube", ".atn":
		return true
	}
	return false
}

// ErrDuplicate is a file already in the library.
var ErrDuplicate = errors.New("already in the library")

func (l *Library) add(name string, data []byte) (Preset, error) {
	if len(data) > MaxFile {
		return Preset{}, errors.New("too big")
	}
	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:])
	l.mu.Lock()
	for _, p := range l.presets {
		if p.Hash == hash {
			l.mu.Unlock()
			return Preset{}, fmt.Errorf("%w (%s)", ErrDuplicate, p.Name)
		}
	}
	l.mu.Unlock()

	ext := strings.ToLower(path.Ext(name))
	stem := strings.TrimSuffix(name, path.Ext(name))
	p := Preset{ID: newID(), File: name, Hash: hash, Added: time.Now().UTC(), Tags: []string{}, Name: stem}
	var look any
	switch ext {
	case ".xmp", ".lrtemplate":
		var x *photo.XMP
		var err error
		if ext == ".xmp" {
			x, err = photo.ParseXMP(data)
		} else {
			x, err = photo.ParseLRTemplate(data)
		}
		if err != nil {
			return Preset{}, err
		}
		p.Kind, p.Preview = Lightroom, true
		if x.Name != "" {
			p.Name = x.Name
		}
		p.Group = x.Group
		p.Settings = Summary(x.Params)
		p.Unsupported = x.Unsupported
		look = x.Params
	case ".cube":
		lut, err := photo.ParseCube(data)
		if err != nil {
			return Preset{}, err
		}
		p.Kind, p.Preview = LUT, true
		if lut.Title != "" && !strings.EqualFold(lut.Title, "Untitled") {
			p.Name = lut.Title
		}
		dim := "1D"
		if lut.Is3D {
			dim = "3D"
		}
		p.Settings = []string{fmt.Sprintf("%s LUT, %d points per side", dim, lut.Size)}
		look = lut
	case ".atn":
		set, err := photo.ParseATN(data)
		if err != nil {
			return Preset{}, err
		}
		p.Kind = Action
		if set.Name != "" {
			p.Name = set.Name
		}
		p.Actions, p.Partial = set.Actions, set.Partial
		for _, a := range set.Actions {
			line := a.Name
			if len(a.Steps) > 0 {
				line += ": " + strings.Join(firstN(a.Steps, 12), ", ")
			}
			p.Settings = append(p.Settings, line)
		}
		p.Auto = []string{"photoshop action"}
	default:
		return Preset{}, errors.New("not a preset Vicent reads (.xmp, .lrtemplate, .cube, .atn)")
	}
	p.Name = strings.TrimSpace(p.Name)
	if p.Name == "" {
		p.Name = "Untitled"
	}
	if look != nil {
		p.Auto = AutoTags(look)
	}

	dir := filepath.Join(l.Dir, p.ID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return Preset{}, err
	}
	if err := os.WriteFile(filepath.Join(dir, "source"+ext), data, 0o600); err != nil {
		return Preset{}, err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := l.save(&p); err != nil {
		os.RemoveAll(dir)
		return Preset{}, err
	}
	l.presets[p.ID] = &p
	if look != nil {
		l.looks[p.ID] = look
	}
	return p, nil
}

func firstN(s []string, n int) []string {
	if len(s) > n {
		return append(s[:n:n], "…")
	}
	return s
}

// save writes a preset's record (l.mu held).
func (l *Library) save(p *Preset) error {
	b, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	f := filepath.Join(l.Dir, p.ID, "preset.json")
	tmp := f + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, f)
}

// Edit is a change the person (or the AI) makes to a preset.
type Edit struct {
	Name        *string   `json:"name,omitempty"`
	Description *string   `json:"description,omitempty"`
	Tags        *[]string `json:"tags,omitempty"`
	described   bool
}

// Update changes a preset's name, description or tags.
func (l *Library) Update(id string, e Edit) (Preset, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	p, ok := l.presets[id]
	if !ok {
		return Preset{}, ErrNotFound
	}
	q := *p
	if e.Name != nil {
		n := strings.TrimSpace(*e.Name)
		if n == "" || len(n) > 200 {
			return Preset{}, errors.New("a name of 1 to 200 characters")
		}
		q.Name = n
	}
	if e.Description != nil {
		d := strings.TrimSpace(*e.Description)
		if len(d) > 2000 {
			return Preset{}, errors.New("the description is too long")
		}
		q.Description = d
	}
	if e.Tags != nil {
		q.Tags = CleanTags(*e.Tags)
	}
	if e.described {
		now := time.Now().UTC()
		q.Described = &now
	}
	if err := l.save(&q); err != nil {
		return Preset{}, err
	}
	*p = q
	return q, nil
}

// CleanTags lowercases, trims and dedupes tags, at most 24 of 40 chars.
func CleanTags(tags []string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, t := range tags {
		t = strings.ToLower(strings.Join(strings.Fields(t), " "))
		t = strings.Trim(t, "#.,;")
		if t == "" || len(t) > 40 || seen[t] {
			continue
		}
		seen[t] = true
		out = append(out, t)
		if len(out) == 24 {
			break
		}
	}
	return out
}

// Remove deletes a preset (Vicent's copy; the imported file was never
// touched) and its previews.
func (l *Library) Remove(id string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, ok := l.presets[id]; !ok {
		return ErrNotFound
	}
	delete(l.presets, id)
	delete(l.looks, id)
	os.RemoveAll(filepath.Join(l.Dir, id))
	if ents, err := os.ReadDir(l.cacheDir()); err == nil {
		for _, e := range ents {
			if strings.HasPrefix(e.Name(), id+"-") {
				os.Remove(filepath.Join(l.cacheDir(), e.Name()))
			}
		}
	}
	return nil
}

func (l *Library) cacheDir() string { return filepath.Join(l.Dir, "cache") }

// look is a preset's parsed settings or LUT, read from its file once.
func (l *Library) look(id string) (any, error) {
	l.mu.Lock()
	p, ok := l.presets[id]
	lk := l.looks[id]
	l.mu.Unlock()
	if !ok {
		return nil, ErrNotFound
	}
	if !p.Preview {
		return nil, errors.New("a Photoshop action runs only in Photoshop: it has no preview")
	}
	if lk != nil {
		return lk, nil
	}
	ext := strings.ToLower(path.Ext(p.File))
	data, err := os.ReadFile(filepath.Join(l.Dir, id, "source"+ext))
	if err != nil {
		return nil, err
	}
	switch ext {
	case ".xmp", ".lrtemplate":
		var x *photo.XMP
		if ext == ".xmp" {
			x, err = photo.ParseXMP(data)
		} else {
			x, err = photo.ParseLRTemplate(data)
		}
		if err == nil {
			lk = x.Params
		}
	case ".cube":
		lk, err = photo.ParseCube(data)
	default:
		err = errors.New("no preview")
	}
	if err != nil {
		return nil, err
	}
	l.mu.Lock()
	l.looks[id] = lk
	l.mu.Unlock()
	return lk, nil
}

// Render applies a preset to img, as a new image.
func (l *Library) Render(id string, img *image.NRGBA) (*image.NRGBA, error) {
	lk, err := l.look(id)
	if err != nil {
		return nil, err
	}
	return render(lk, img), nil
}

func render(lk any, img *image.NRGBA) *image.NRGBA {
	switch v := lk.(type) {
	case photo.Params:
		return photo.Develop(img, v)
	case *photo.LUT:
		return v.Apply(img)
	}
	return img
}

// pipeline changes when previews would look different: old ones are not
// used.
const pipeline = "1"

// Preview is a preset on a photo, as a JPEG of at most edge pixels, from
// the cache when it is there. key names the photo (its id and version).
func (l *Library) Preview(id, key string, edge int, photoImg func() (*image.NRGBA, error)) ([]byte, error) {
	if key != SampleID && !validID(key) {
		return nil, ErrNoPhoto
	}
	p, err := l.Get(id)
	if err != nil {
		return nil, err
	}
	name := fmt.Sprintf("%s-%s-%s-%d-%s.jpg", id, p.Hash[:12], key, edge, pipeline)
	f := filepath.Join(l.cacheDir(), name)
	if b, err := os.ReadFile(f); err == nil {
		return b, nil
	}
	src, err := photoImg()
	if err != nil {
		return nil, err
	}
	out, err := l.Render(id, photo.Fit(src, edge))
	if err != nil {
		return nil, err
	}
	b, err := photo.JPEG(out, 88)
	if err != nil {
		return nil, err
	}
	if os.MkdirAll(l.cacheDir(), 0o700) == nil {
		tmp := f + ".tmp" + newID()
		if os.WriteFile(tmp, b, 0o600) == nil {
			os.Rename(tmp, f)
		}
	}
	return b, nil
}

// ForgetPreviews removes the cached previews of one photo.
func (l *Library) ForgetPreviews(key string) {
	ents, err := os.ReadDir(l.cacheDir())
	if err != nil {
		return
	}
	for _, e := range ents {
		if strings.Contains(e.Name(), "-"+key+"-") {
			os.Remove(filepath.Join(l.cacheDir(), e.Name()))
		}
	}
}

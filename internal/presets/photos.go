package presets

import (
	"encoding/json"
	"errors"
	"image"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/saltbe-dev/vicent/internal/photo"
)

// SampleID is Vicent's own sample photo.
const SampleID = "sample"

// WorkEdge is the long edge of a photo's working copy, which previews and
// the AI see.
const WorkEdge = 2048

// MaxPhoto bounds an uploaded photo's file.
const MaxPhoto = 80 << 20

// Photo is a photo the person gave Vicent to try presets on. Vicent keeps
// a copy; the person's own file is never touched.
type Photo struct {
	ID     string    `json:"id"`
	Name   string    `json:"name"`
	Width  int       `json:"width"`
	Height int       `json:"height"`
	Added  time.Time `json:"added"`
}

// Photos are the photos, under Dir, and which one previews use.
type Photos struct {
	Dir string

	editMu sync.Mutex // edit.json files

	mu     sync.Mutex
	work   map[string]*image.NRGBA // working copies in memory (a few)
	order  []string
	sample string
}

// OpenPhotos opens the photo store.
func OpenPhotos(dir string) (*Photos, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	ps := &Photos{Dir: dir, work: map[string]*image.NRGBA{}, sample: SampleID}
	var cfg struct {
		Sample string `json:"sample"`
	}
	if b, err := os.ReadFile(filepath.Join(dir, "settings.json")); err == nil && json.Unmarshal(b, &cfg) == nil && cfg.Sample != "" {
		if cfg.Sample == SampleID || ps.exists(cfg.Sample) {
			ps.sample = cfg.Sample
		}
	}
	return ps, nil
}

func (ps *Photos) exists(id string) bool {
	if !validID(id) {
		return false
	}
	_, err := os.Stat(filepath.Join(ps.Dir, id, "photo.json"))
	return err == nil
}

// List is the photos, newest first.
func (ps *Photos) List() []Photo {
	ents, _ := os.ReadDir(ps.Dir)
	var out []Photo
	for _, e := range ents {
		if !e.IsDir() || !validID(e.Name()) {
			continue
		}
		b, err := os.ReadFile(filepath.Join(ps.Dir, e.Name(), "photo.json"))
		if err != nil {
			continue
		}
		var p Photo
		if json.Unmarshal(b, &p) == nil && p.ID == e.Name() {
			out = append(out, p)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Added.After(out[j].Added) })
	return out
}

// Add keeps a copy of a photo and makes its working copy.
func (ps *Photos) Add(name string, data []byte) (Photo, error) {
	if len(data) > MaxPhoto {
		return Photo{}, errors.New("the photo is too big (at most 80 MB)")
	}
	img, err := photo.Decode(data)
	if err != nil {
		return Photo{}, err
	}
	name = filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	ext := strings.ToLower(path.Ext(name))
	if len(ext) > 6 || strings.ContainsAny(ext, "/\\") {
		ext = ""
	}
	p := Photo{ID: newID(), Name: name, Width: img.Rect.Dx(), Height: img.Rect.Dy(), Added: time.Now().UTC()}
	dir := filepath.Join(ps.Dir, p.ID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return Photo{}, err
	}
	work := photo.Fit(img, WorkEdge)
	wb, err := photo.JPEG(work, 92)
	if err == nil {
		err = os.WriteFile(filepath.Join(dir, "original"+ext), data, 0o600)
	}
	if err == nil {
		err = os.WriteFile(filepath.Join(dir, "work.jpg"), wb, 0o600)
	}
	if err == nil {
		b, _ := json.MarshalIndent(p, "", "  ")
		err = os.WriteFile(filepath.Join(dir, "photo.json"), b, 0o600)
	}
	if err != nil {
		os.RemoveAll(dir)
		return Photo{}, err
	}
	ps.keep(p.ID, work)
	return p, nil
}

func (ps *Photos) keep(id string, img *image.NRGBA) {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	if _, ok := ps.work[id]; !ok {
		ps.order = append(ps.order, id)
	}
	ps.work[id] = img
	for len(ps.order) > 4 {
		delete(ps.work, ps.order[0])
		ps.order = ps.order[1:]
	}
}

// ErrNoPhoto is a photo that is not there.
var ErrNoPhoto = errors.New("no such photo")

// Work is a photo's working copy (at most WorkEdge pixels).
func (ps *Photos) Work(id string) (*image.NRGBA, error) {
	if id == SampleID {
		return photo.Sample(), nil
	}
	if !ps.exists(id) {
		return nil, ErrNoPhoto
	}
	ps.mu.Lock()
	img := ps.work[id]
	ps.mu.Unlock()
	if img != nil {
		return img, nil
	}
	b, err := os.ReadFile(filepath.Join(ps.Dir, id, "work.jpg"))
	if err != nil {
		return nil, err
	}
	img, err = photo.Decode(b)
	if err != nil {
		return nil, err
	}
	ps.keep(id, img)
	return img, nil
}

// Get is a photo's record.
func (ps *Photos) Get(id string) (Photo, error) {
	if id == SampleID {
		return Photo{ID: SampleID, Name: "sample.jpg"}, nil
	}
	if !ps.exists(id) {
		return Photo{}, ErrNoPhoto
	}
	var p Photo
	b, err := os.ReadFile(filepath.Join(ps.Dir, id, "photo.json"))
	if err == nil {
		err = json.Unmarshal(b, &p)
	}
	return p, err
}

// Rename gives a photo another name (Vicent's copy only).
func (ps *Photos) Rename(id, name string) (Photo, error) {
	ps.editMu.Lock()
	defer ps.editMu.Unlock()
	p, err := ps.Get(id)
	if err != nil || id == SampleID {
		return p, ErrNoPhoto
	}
	p.Name = name
	b, _ := json.MarshalIndent(p, "", "  ")
	f := filepath.Join(ps.Dir, id, "photo.json")
	if err := os.WriteFile(f+".tmp", b, 0o600); err != nil {
		return p, err
	}
	return p, os.Rename(f+".tmp", f)
}

// Original is a photo at its full size, upright.
func (ps *Photos) Original(id string) (*image.NRGBA, Photo, error) {
	if id == SampleID {
		return photo.Sample(), Photo{ID: SampleID, Name: "sample.jpg"}, nil
	}
	data, p, err := ps.OriginalBytes(id)
	if err != nil {
		return nil, Photo{}, err
	}
	img, err := photo.Decode(data)
	return img, p, err
}

// Remove forgets a photo (Vicent's copy).
func (ps *Photos) Remove(id string) error {
	if !ps.exists(id) {
		return ErrNoPhoto
	}
	ps.mu.Lock()
	delete(ps.work, id)
	if ps.sample == id {
		ps.sample = SampleID
	}
	ps.mu.Unlock()
	ps.saveSettings()
	return os.RemoveAll(filepath.Join(ps.Dir, id))
}

// Sample is the photo previews use.
func (ps *Photos) Sample() string {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	return ps.sample
}

// SetSample picks the photo previews use.
func (ps *Photos) SetSample(id string) error {
	if id != SampleID && !ps.exists(id) {
		return ErrNoPhoto
	}
	ps.mu.Lock()
	ps.sample = id
	ps.mu.Unlock()
	return ps.saveSettings()
}

func (ps *Photos) saveSettings() error {
	ps.mu.Lock()
	b, _ := json.Marshal(map[string]string{"sample": ps.sample})
	ps.mu.Unlock()
	return os.WriteFile(filepath.Join(ps.Dir, "settings.json"), b, 0o600)
}

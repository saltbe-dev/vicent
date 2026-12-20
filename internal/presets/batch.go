package presets

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// PhotoExts are the files a batch reads from a folder.
var PhotoExts = []string{".jpg", ".jpeg", ".png", ".webp", ".tif", ".tiff"}

// IsPhotoFile is a file name a batch reads.
func IsPhotoFile(name string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	for _, e := range PhotoExts {
		if ext == e {
			return true
		}
	}
	return false
}

// PhotoFiles are the photos in a folder (not in its sub-folders, not
// hidden), by name.
func PhotoFiles(dir string) ([]string, error) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range ents {
		if e.Type().IsRegular() && !strings.HasPrefix(e.Name(), ".") && IsPhotoFile(e.Name()) {
			out = append(out, filepath.Join(dir, e.Name()))
		}
	}
	sort.Strings(out)
	return out, nil
}

// Written is a file Vicent wrote, and what it held, so it can be taken back
// only while nobody has changed it.
type Written struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
}

// WriteNew writes data to a new file in dir: name, else "name (2)" and so
// on. It never replaces a file, even one made at the same moment.
func WriteNew(dir, name string, data []byte) (Written, error) {
	p, f, err := createNew(dir, name)
	if err != nil {
		return Written{}, err
	}
	_, err = f.Write(data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(p) // ours, half written
		return Written{}, err
	}
	sum := sha256.Sum256(data)
	return Written{Path: p, SHA256: hex.EncodeToString(sum[:])}, nil
}

// ReserveNew makes a new, empty file in dir, named as WriteNew names them,
// for something written later (a video's export): its name is taken now.
func ReserveNew(dir, name string) (string, error) {
	p, f, err := createNew(dir, name)
	if err != nil {
		return "", err
	}
	return p, f.Close()
}

func createNew(dir, name string) (string, *os.File, error) {
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for i := 1; i <= 1000; i++ {
		n := name
		if i > 1 {
			n = fmt.Sprintf("%s (%d)%s", stem, i, ext)
		}
		p := filepath.Join(dir, n)
		f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return "", nil, err
		}
		return p, f, nil
	}
	return "", nil, fmt.Errorf("%s: too many files with this name", name)
}

// Hashed is the file at p as Vicent wrote it, to know later whether it
// changed.
func Hashed(p string) (Written, error) {
	f, err := os.Open(p)
	if err != nil {
		return Written{}, err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return Written{}, err
	}
	return Written{Path: p, SHA256: hex.EncodeToString(h.Sum(nil))}, nil
}

// Unchanged is whether a file is still what Vicent wrote.
func (w Written) Unchanged() bool {
	f, err := os.Open(w.Path)
	if err != nil {
		return false
	}
	defer f.Close()
	if st, err := f.Stat(); err != nil || !st.Mode().IsRegular() {
		return false
	}
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return false
	}
	return hex.EncodeToString(h.Sum(nil)) == w.SHA256
}

// TakeBack removes files Vicent wrote, those still as it wrote them. The
// others (changed, moved, gone) stay, and are returned.
func TakeBack(files []Written) (removed int, kept []string) {
	for _, w := range files {
		if !w.Unchanged() {
			if _, err := os.Lstat(w.Path); err == nil {
				kept = append(kept, w.Path)
			}
			continue
		}
		if err := os.Remove(w.Path); err != nil {
			kept = append(kept, w.Path)
			continue
		}
		removed++
	}
	return removed, kept
}

// OutputName is a photo's file name in a batch: its name, as a JPEG.
func OutputName(name string) string {
	stem := strings.TrimSuffix(filepath.Base(name), filepath.Ext(name))
	stem = strings.Trim(strings.Map(func(r rune) rune {
		if r < 32 || strings.ContainsRune(`/\:*?"<>|`, r) {
			return '-'
		}
		return r
	}, stem), " .")
	if stem == "" {
		stem = "photo"
	}
	return stem + ".jpg"
}

// OriginalBytes is the file of a photo Vicent keeps a copy of.
func (ps *Photos) OriginalBytes(id string) ([]byte, Photo, error) {
	if !ps.exists(id) {
		return nil, Photo{}, ErrNoPhoto
	}
	p, err := ps.Get(id)
	if err != nil {
		return nil, Photo{}, err
	}
	m, _ := filepath.Glob(filepath.Join(ps.Dir, id, "original*"))
	if len(m) == 0 {
		return nil, Photo{}, ErrNoPhoto
	}
	data, err := os.ReadFile(m[0])
	return data, p, err
}

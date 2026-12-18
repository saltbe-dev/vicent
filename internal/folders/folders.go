// Package folders enforces the rule that Vicent only reads and writes inside
// the folders the user allowed.
package folders

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// ErrNotAllowed is a path outside every allowed folder.
var ErrNotAllowed = errors.New("this folder is not allowed: allow it first (vicent folders allow PATH, or Settings in the app)")

// Resolve makes p absolute, clean and free of symbolic links. A path that
// does not exist yet is resolved through its nearest existing parent.
func Resolve(p string) (string, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	rest := ""
	cur := abs
	for {
		real, err := filepath.EvalSymlinks(cur)
		if err == nil {
			if rest == "" {
				return real, nil
			}
			return filepath.Join(real, rest), nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return abs, nil
		}
		rest = filepath.Join(filepath.Base(cur), rest)
		cur = parent
	}
}

// Within reports whether p is root or inside it. Both must be resolved.
func Within(root, p string) bool {
	if root == p {
		return true
	}
	rel, err := filepath.Rel(root, p)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// Check resolves p and returns it when it is inside one of the allowed
// folders (each resolved too).
func Check(allowed []string, p string) (string, error) {
	rp, err := Resolve(p)
	if err != nil {
		return "", err
	}
	for _, a := range allowed {
		ra, err := Resolve(a)
		if err != nil {
			continue
		}
		if Within(ra, rp) {
			return rp, nil
		}
	}
	return "", ErrNotAllowed
}

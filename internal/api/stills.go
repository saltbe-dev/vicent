package api

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/saltbe-dev/vicent/internal/project"
)

// A still is a picture of a screen as the session's own preview shows it
// (docs/brine-embed.md, "A screen always opens"). Brine takes it and sends
// it with the copy; Vicent shows it in the frame while the app is not up
// here yet, and when the screen cannot be shown live. Stills are Vicent's
// own files, next to its state: never in the project.

// Limits of what comes as stills.
const (
	MaxStills    = 64 << 20 // the zip
	maxStill     = 16 << 20 // one picture
	maxStillList = 48
)

var pngMagic = []byte("\x89PNG\r\n\x1a\n")

func (s *Server) stillsDir(id string) string {
	return filepath.Join(filepath.Dir(s.Home), "stills", id)
}

// stillFile is where the still of a route is kept.
func (s *Server) stillFile(id, route string) string {
	h := sha256.Sum256([]byte(route))
	return filepath.Join(s.stillsDir(id), hex.EncodeToString(h[:12])+".png")
}

func (s *Server) hasStill(id, route string) bool {
	if s.Home == "" {
		return false
	}
	st, err := os.Stat(s.stillFile(id, route))
	return err == nil && st.Mode().IsRegular()
}

// stillNames are the names a route's picture may have in the zip, when
// the zip does not say (stills.json): its place among the paths, or the
// route itself as a file's name.
func stillNames(route string, index int) []string {
	names := []string{strconv.Itoa(index) + ".png", url.PathEscape(route) + ".png", url.QueryEscape(route) + ".png"}
	plain := strings.Trim(route, "/")
	if plain == "" {
		return append(names, "index.png", "_.png", "root.png", "home.png")
	}
	return append(names, plain+".png", plain+"/index.png", strings.ReplaceAll(plain, "/", "_")+".png", strings.ReplaceAll(plain, "/", "-")+".png")
}

// keepStills reads the zip a session sent and keeps one picture per route
// it has one for. A picture that is not a PNG, or too large, is left out;
// a broken zip keeps nothing. It answers how many it kept.
func (s *Server) keepStills(id, file string, routes []string, named map[string]string) (int, error) {
	zr, err := zip.OpenReader(file)
	if err != nil {
		return 0, errors.New("the pictures of the screens are not a zip Vicent can read")
	}
	defer zr.Close()
	if len(zr.File) > maxStillList*4 {
		return 0, errors.New("too many pictures of screens")
	}
	byName := map[string]*zip.File{}
	for _, f := range zr.File {
		if !f.FileInfo().IsDir() {
			byName[strings.TrimPrefix(f.Name, "./")] = f
		}
	}
	read := func(f *zip.File) []byte {
		if f == nil || f.UncompressedSize64 > maxStill {
			return nil
		}
		rc, err := f.Open()
		if err != nil {
			return nil
		}
		defer rc.Close()
		b, err := io.ReadAll(io.LimitReader(rc, maxStill+1))
		if err != nil || len(b) > maxStill || !bytes.HasPrefix(b, pngMagic) {
			return nil
		}
		return b
	}
	if named == nil {
		named = map[string]string{}
		if b := readSmall(byName["stills.json"]); b != nil {
			_ = json.Unmarshal(b, &named)
		}
	}
	dir := s.stillsDir(id)
	if err := os.RemoveAll(dir); err != nil {
		return 0, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return 0, err
	}
	kept := 0
	for i, route := range routes {
		if i >= maxStillList {
			break
		}
		names := stillNames(route, i)
		if n := named[route]; n != "" {
			names = []string{n}
		}
		for _, n := range names {
			if b := read(byName[n]); b != nil {
				if err := os.WriteFile(s.stillFile(id, route), b, 0o600); err != nil {
					return kept, err
				}
				kept++
				break
			}
		}
	}
	return kept, nil
}

func readSmall(f *zip.File) []byte {
	if f == nil || f.UncompressedSize64 > 64<<10 {
		return nil
	}
	rc, err := f.Open()
	if err != nil {
		return nil
	}
	defer rc.Close()
	b, _ := io.ReadAll(io.LimitReader(rc, 64<<10))
	return b
}

// still serves the picture of a frame's screen to Vicent's page.
func (s *Server) still(w http.ResponseWriter, r *http.Request) {
	p, err := s.project(r.PathValue("id"))
	if err != nil {
		s.fail(w, err)
		return
	}
	cfg, err := project.Load(p.Dir)
	if err != nil {
		s.fail(w, err)
		return
	}
	i := cfg.Find(r.PathValue("fid"))
	if i < 0 || !s.hasStill(p.ID, cfg.Frames[i].Path) {
		s.fail(w, project.ErrNoFrame)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeFile(w, r, s.stillFile(p.ID, cfg.Frames[i].Path))
}

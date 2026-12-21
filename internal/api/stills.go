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
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/saltbe-dev/vicent/internal/project"
)

// A still is a picture of a screen as the session's own preview shows it
// (docs/brine-embed.md, "A screen always opens"). Brine takes it and sends
// it with the copy; Vicent shows it in the frame while the app is not up
// here yet, and when the screen cannot be shown live. Stills are Vicent's
// own files, next to its state: never in the project.

// The part "stills" is a zip with, for the path at place n of meta.paths,
// "<n>.png" (1280×800) and "<n>-phone.png" (390×844), either or both, and
// "paths.json": an object from entry name to path, which is believed over
// the number when it is there.

// Limits of what comes as stills.
const (
	MaxStills    = 20 << 20 // every picture together, and so the zip
	maxStill     = 8 << 20  // one picture
	maxStillList = 64       // entries in the zip
	phoneSuffix  = "-phone"
	// A frame narrower than this is nearer to the phone's picture (390)
	// than to the computer's (1280).
	phoneBelow = (390 + 1280) / 2
)

var pngMagic = []byte("\x89PNG\r\n\x1a\n")

func (s *Server) stillsDir(id string) string {
	return filepath.Join(filepath.Dir(s.Home), "stills", id)
}

// stillFile is where the still of a route is kept: the computer's, or the phone's.
func (s *Server) stillFile(id, route string, phone bool) string {
	h := sha256.Sum256([]byte(route))
	name := hex.EncodeToString(h[:12])
	if phone {
		name += phoneSuffix
	}
	return filepath.Join(s.stillsDir(id), name+".png")
}

// stillFor is the picture of a route for a frame of that width, or "": the
// newest one, and of two that came together, the one closest to the width.
func (s *Server) stillFor(id, route string, width int) string {
	if s.Home == "" {
		return ""
	}
	phone := width > 0 && width < phoneBelow
	best, at := "", time.Time{}
	for _, ph := range []bool{phone, !phone} {
		f := s.stillFile(id, route, ph)
		if st, err := os.Stat(f); err == nil && st.Mode().IsRegular() && (best == "" || st.ModTime().After(at.Add(2*time.Second))) {
			best, at = f, st.ModTime()
		}
	}
	return best
}

func (s *Server) hasStill(id, route string) bool { return s.stillFor(id, route, 0) != "" }

// keepStills reads the zip a session sent and keeps the pictures of the
// routes it has them for. A picture that is not a PNG, or too large, is
// left out; a broken zip keeps nothing. It answers how many it kept.
func (s *Server) keepStills(id, file string, routes []string) (int, error) {
	zr, err := zip.OpenReader(file)
	if err != nil {
		return 0, errors.New("the pictures of the screens are not a zip Vicent can read")
	}
	defer zr.Close()
	if len(zr.File) > maxStillList {
		return 0, errors.New("too many pictures of screens")
	}
	byName := map[string]*zip.File{}
	for _, f := range zr.File {
		if !f.FileInfo().IsDir() {
			byName[f.Name] = f
		}
	}
	named := map[string]string{}
	if b := readSmall(byName["paths.json"]); b != nil {
		_ = json.Unmarshal(b, &named)
	}
	known := map[string]bool{}
	for _, r := range routes {
		known[r] = true
	}
	dir := s.stillsDir(id)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return 0, err
	}
	kept, room := 0, int64(MaxStills)
	for name, f := range byName {
		stem, ok := strings.CutSuffix(name, ".png")
		if !ok {
			continue
		}
		stem, phone := strings.CutSuffix(stem, phoneSuffix)
		n, err := strconv.Atoi(stem)
		if err != nil || n < 0 || strconv.Itoa(n) != stem {
			continue
		}
		route, said := named[name]
		if !said && n < len(routes) {
			route, said = routes[n], true
		}
		// Only a screen of this copy has a picture here.
		if !said || !known[route] || f.UncompressedSize64 > maxStill {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			continue
		}
		b, err := io.ReadAll(io.LimitReader(rc, maxStill+1))
		rc.Close()
		if err != nil || len(b) > maxStill || int64(len(b)) > room || !bytes.HasPrefix(b, pngMagic) {
			continue
		}
		if err := os.WriteFile(s.stillFile(id, route, phone), b, 0o600); err != nil {
			return kept, err
		}
		room -= int64(len(b))
		kept++
	}
	return kept, nil
}

// pruneStills removes the pictures of every route but these.
func (s *Server) pruneStills(id string, routes []string) {
	keep := map[string]bool{}
	for _, r := range routes {
		for _, ph := range []bool{false, true} {
			keep[filepath.Base(s.stillFile(id, r, ph))] = true
		}
	}
	files, _ := os.ReadDir(s.stillsDir(id))
	for _, f := range files {
		if !keep[f.Name()] {
			_ = os.Remove(filepath.Join(s.stillsDir(id), f.Name()))
		}
	}
}

// bridgeStill: PUT /api/brine/projects/{id}/frames/{fid}/still, a PNG of
// a frame's screen as the session shows it, for a frame added after the
// copy was opened. The frame's width says whether it is the phone's picture.
func (s *Server) bridgeStill(w http.ResponseWriter, r *http.Request) {
	p, ok := s.linked(w, r)
	if !ok {
		return
	}
	cfg, err := project.Load(p.Dir)
	if err != nil {
		s.fail(w, err)
		return
	}
	i := cfg.Find(r.PathValue("fid"))
	if i < 0 {
		s.fail(w, project.ErrNoFrame)
		return
	}
	b, err := io.ReadAll(io.LimitReader(r.Body, maxStill+1))
	switch {
	case err != nil:
		coded(w, http.StatusBadRequest, "bad-request", "The picture did not arrive whole.")
		return
	case len(b) > maxStill:
		coded(w, http.StatusRequestEntityTooLarge, "too-large", "The picture is larger than "+sizeWords(maxStill)+".")
		return
	case !bytes.HasPrefix(b, pngMagic):
		coded(w, http.StatusUnsupportedMediaType, "not-png", "The picture must be a PNG.")
		return
	}
	f := cfg.Frames[i]
	if err := os.MkdirAll(s.stillsDir(p.ID), 0o700); err != nil {
		s.fail(w, err)
		return
	}
	phone := f.Width > 0 && f.Width < phoneBelow
	if err := os.WriteFile(s.stillFile(p.ID, f.Path, phone), b, 0o600); err != nil {
		s.fail(w, err)
		return
	}
	// It replaces every older picture of the screen: the other size's too.
	if err := os.Remove(s.stillFile(p.ID, f.Path, !phone)); err != nil && !errors.Is(err, os.ErrNotExist) {
		s.fail(w, err)
		return
	}
	s.publishScreens(p)
	w.WriteHeader(http.StatusNoContent)
}

// bridgeDropStill: DELETE /api/brine/projects/{id}/frames/{fid}/still
// drops the pictures of a frame's screen (a picture that became wrong).
// 204 also when there was none.
func (s *Server) bridgeDropStill(w http.ResponseWriter, r *http.Request) {
	p, ok := s.linked(w, r)
	if !ok {
		return
	}
	cfg, err := project.Load(p.Dir)
	if err != nil {
		s.fail(w, err)
		return
	}
	i := cfg.Find(r.PathValue("fid"))
	if i < 0 {
		s.fail(w, project.ErrNoFrame)
		return
	}
	for _, phone := range []bool{false, true} {
		if err := os.Remove(s.stillFile(p.ID, cfg.Frames[i].Path, phone)); err != nil && !errors.Is(err, os.ErrNotExist) {
			s.fail(w, err)
			return
		}
	}
	s.publishScreens(p)
	w.WriteHeader(http.StatusNoContent)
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
	file := ""
	if i >= 0 {
		file = s.stillFor(p.ID, cfg.Frames[i].Path, cfg.Frames[i].Width)
	}
	if file == "" {
		s.fail(w, project.ErrNoFrame)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeFile(w, r, file)
}

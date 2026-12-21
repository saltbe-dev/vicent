package api

import (
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode"

	"github.com/saltbe-dev/vicent/internal/events"
	"github.com/saltbe-dev/vicent/internal/state"
)

// Deleting a project (docs/plan.md, "Nothing lost"): it leaves the list at
// once and goes to Vicent's trash, from which it can be brought back for
// TrashDays; then, or when the person says "Delete for good", its files go.
//
// Inside Brine a project's files live only in Vicent, so deleting moves
// them. Alone, a project in the person's own folder is only taken off the
// list, unless they ask for its files to go too. A deletion never follows a
// link: a folder is moved whole, and removed with what is in it, links as
// links.

// TrashDays is how long a deleted project can be brought back.
const TrashDays = 30

// cleanName is a name as a person gave it: one line, not empty, not long.
func cleanName(s string) (string, error) {
	s = strings.Join(strings.Fields(s), " ")
	if s == "" || len([]rune(s)) > 80 || strings.IndexFunc(s, unicode.IsControl) >= 0 {
		return "", errors.New("give a name of 1 to 80 characters")
	}
	return s, nil
}

func (s *Server) renameProject(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
	}
	if err := readJSON(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	name, err := cleanName(in.Name)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if err := s.Store.RenameProject(r.PathValue("id"), name); err != nil {
		s.fail(w, err)
		return
	}
	s.Hub.Publish(events.Event{Type: "projects"})
	writeJSON(w, http.StatusOK, map[string]string{"name": name})
}

// size is what a folder takes, its links counted as links.
func size(dir string) int64 {
	var n int64
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			if i, err := d.Info(); err == nil {
				n += i.Size()
			}
		}
		return nil
	})
	return n
}

// trashRoot is where deleted projects wait: next to Vicent's state, or (a
// folder on another disk) next to the project.
func (s *Server) trashRoot(from string) string {
	if s.Data != "" {
		return filepath.Join(s.Data, "trash")
	}
	return filepath.Join(filepath.Dir(from), ".vicent-trash")
}

// filesOf is the folder that goes when a project's files are deleted: the
// copy Vicent made of a session's app, or the project's own folder. Never
// a link, never an allowed folder itself or anything around one.
func (s *Server) filesOf(p state.Project) (string, error) {
	dir := p.Dir
	if p.Brine != nil {
		dir = p.Repo()
	}
	st, err := os.Lstat(dir)
	if err != nil {
		return "", err
	}
	if !st.IsDir() {
		return "", errors.New("the project's folder is a link: Vicent does not delete through it")
	}
	inside := false
	for _, f := range s.Store.Folders() {
		if rel, err := filepath.Rel(f, dir); err == nil && rel != "." && !strings.HasPrefix(rel, "..") {
			inside = true
		}
	}
	if s.Home != "" {
		if rel, err := filepath.Rel(s.Home, dir); err == nil && rel != "." && !strings.HasPrefix(rel, "..") {
			inside = true
		}
	}
	if !inside {
		return "", errors.New("the project's folder is not inside a folder Vicent may use, so its files stay")
	}
	return dir, nil
}

// deleteProject stops a project, takes it off the list and keeps it in the
// trash. ?files=1 (always inside Brine) moves its files there too.
func (s *Server) deleteProject(w http.ResponseWriter, r *http.Request) {
	p, err := s.Store.Project(r.PathValue("id"))
	if err != nil {
		s.fail(w, err)
		return
	}
	files := s.Embed != nil || r.URL.Query().Get("files") == "1"
	unlock := lockProject(p.ID)
	defer unlock()
	s.closeLive(p.ID) // its dev server and its agent stop first
	t := state.Trashed{Deleted: time.Now().UTC()}
	if files {
		dir, err := s.filesOf(p)
		if err != nil {
			writeErr(w, http.StatusConflict, err)
			return
		}
		t.Size = size(dir)
		name := p.ID + "-" + strconv.FormatInt(t.Deleted.Unix(), 10)
		to := filepath.Join(s.trashRoot(dir), name)
		err = os.MkdirAll(filepath.Dir(to), 0o700)
		if err == nil {
			err = os.Rename(dir, to)
		}
		if errors.Is(err, syscall.EXDEV) { // another disk: wait next to it
			to = filepath.Join(filepath.Dir(dir), ".vicent-trash", name)
			if err = os.MkdirAll(filepath.Dir(to), 0o700); err == nil {
				err = os.Rename(dir, to)
			}
		}
		if err != nil {
			s.fail(w, err)
			return
		}
		t.Dir, t.From = to, dir
	}
	s.mu.Lock()
	delete(s.settings, p.ID)
	s.mu.Unlock()
	if t, err = s.Store.TrashProject(p.ID, t); err != nil {
		s.fail(w, err)
		return
	}
	s.Hub.Publish(events.Event{Type: "projects"})
	writeJSON(w, http.StatusOK, trashView(t))
}

type trashedView struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Deleted time.Time `json:"deleted"`
	Until   time.Time `json:"until"`
	Size    int64     `json:"size"`
	Files   bool      `json:"files"`
	Session string    `json:"session,omitempty"`
}

func trashView(t state.Trashed) trashedView {
	v := trashedView{ID: t.Project.ID, Name: t.Project.Name, Deleted: t.Deleted, Until: t.Deleted.AddDate(0, 0, TrashDays), Size: t.Size, Files: t.Dir != ""}
	if t.Project.Brine != nil {
		v.Session = t.Project.Brine.Session
		if v.Session == "" {
			v.Session = "Brine"
		}
	}
	return v
}

// purge deletes for good what is past its days.
func (s *Server) purge() {
	for _, t := range s.Store.Trash() {
		if time.Since(t.Deleted) > TrashDays*24*time.Hour {
			_ = s.forget(t)
		}
	}
}

// forget removes a deleted project's files and what Vicent kept of it.
func (s *Server) forget(t state.Trashed) error {
	if t.Dir != "" {
		// RemoveAll removes a link, never what it points to.
		if err := os.RemoveAll(t.Dir); err != nil {
			return err
		}
	}
	if s.Home != "" {
		_ = os.RemoveAll(s.stillsDir(t.Project.ID))
		_ = os.Remove(s.layerFile(t.Project.ID))
	}
	_ = s.refStore().RemoveAll(t.Project.ID)
	_ = s.attachStore().RemoveScope(t.Project.ID)
	return s.Store.Forget(t.Project.ID)
}

func (s *Server) listTrash(w http.ResponseWriter, r *http.Request) {
	s.purge()
	out := []trashedView{}
	for _, t := range s.Store.Trash() {
		out = append(out, trashView(t))
	}
	writeJSON(w, http.StatusOK, map[string]any{"trash": out, "days": TrashDays})
}

func (s *Server) restoreProject(w http.ResponseWriter, r *http.Request) {
	t, err := s.Store.Trashed(r.PathValue("id"))
	if err != nil {
		s.fail(w, err)
		return
	}
	to := t.From
	if t.Dir != "" {
		// Its place may be taken now (a new copy of the same session): it
		// comes back next to it, under another name.
		for i := 2; ; i++ {
			if _, err := os.Lstat(to); errors.Is(err, os.ErrNotExist) {
				break
			}
			if i > 99 {
				writeErr(w, http.StatusConflict, errors.New("there is no free place for the project to come back to"))
				return
			}
			to = t.From + "-" + strconv.Itoa(i)
		}
		if err := os.Rename(t.Dir, to); err != nil {
			s.fail(w, err)
			return
		}
	}
	p, err := s.Store.Restore(t.Project.ID, t.From, to)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.Hub.Publish(events.Event{Type: "projects"})
	writeJSON(w, http.StatusOK, map[string]any{"id": p.ID, "linked": p.Brine != nil})
}

func (s *Server) deleteForGood(w http.ResponseWriter, r *http.Request) {
	t, err := s.Store.Trashed(r.PathValue("id"))
	if err != nil {
		s.fail(w, err)
		return
	}
	if err := s.forget(t); err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func readName(w http.ResponseWriter, r *http.Request) (string, bool) {
	var in struct {
		Name string `json:"name"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return "", false
	}
	name, err := cleanName(in.Name)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return "", false
	}
	return name, true
}

func (s *Server) renamePhoto(w http.ResponseWriter, r *http.Request) {
	im := s.images(w)
	if im == nil {
		return
	}
	name, ok := readName(w, r)
	if !ok {
		return
	}
	p, err := im.Photos.Rename(r.PathValue("id"), name)
	if err != nil {
		imageErr(w, err)
		return
	}
	s.presetsChanged()
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) renameVideo(w http.ResponseWriter, r *http.Request) {
	vs := s.videos(w)
	if vs == nil {
		return
	}
	name, ok := readName(w, r)
	if !ok {
		return
	}
	v, err := vs.Store.Rename(r.PathValue("id"), name)
	if err != nil {
		videoErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/saltbe-dev/vicent/internal/events"
	"github.com/saltbe-dev/vicent/internal/folders"
	"github.com/saltbe-dev/vicent/internal/photo"
	"github.com/saltbe-dev/vicent/internal/presets"
)

// Editing photos: each photo has a recipe (a preset and adjustments) that
// is applied whenever a picture of it is made, a history to undo and redo
// along, and versions saved by name. Batches write new files into allowed
// folders, and can be taken back. The person's files are only read.

func (s *Server) editRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/image/photos/{id}/edit", s.getEdit)
	mux.HandleFunc("PUT /api/image/photos/{id}/edit", s.setEdit)
	mux.HandleFunc("POST /api/image/photos/{id}/edit/goto", s.gotoEdit)
	mux.HandleFunc("POST /api/image/photos/{id}/versions", s.saveVersion)
	mux.HandleFunc("POST /api/image/photos/{id}/versions/{vid}/use", s.useVersion)
	mux.HandleFunc("PATCH /api/image/photos/{id}/versions/{vid}", s.renameVersion)
	mux.HandleFunc("DELETE /api/image/photos/{id}/versions/{vid}", s.removeVersion)
	mux.HandleFunc("GET /api/image/photos/{id}/render", s.renderPhoto)
	mux.HandleFunc("GET /api/image/photos/{id}/export", s.exportPhoto)
	mux.HandleFunc("POST /api/image/apply", s.applyEdit)
	mux.HandleFunc("GET /api/image/folder", s.listFolder)
	mux.HandleFunc("GET /api/image/batches", s.listBatches)
	mux.HandleFunc("POST /api/image/batches", s.startBatch)
	mux.HandleFunc("DELETE /api/image/batches/{id}", s.stopBatch)
	mux.HandleFunc("POST /api/image/batches/{id}/undo", s.undoBatch)
	mux.HandleFunc("GET /api/image/batches/{id}/zip", s.downloadBatch)
}

// editView is a photo's history as the UI shows it.
type editView struct {
	presets.History
	Recipe presets.Recipe `json:"recipe"`
	// PresetName is the recipe's preset; Missing, a preset no longer in
	// the library (pictures leave it out).
	PresetName string `json:"presetName,omitempty"`
	Missing    bool   `json:"missing,omitempty"`
}

func (im *Images) presetName(id string) string {
	if p, err := im.Presets.Get(id); err == nil {
		return p.Name
	}
	return "a removed preset"
}

func (im *Images) view(h presets.History) editView {
	v := editView{History: h, Recipe: h.Current()}
	if v.Recipe.Preset != "" {
		if p, err := im.Presets.Get(v.Recipe.Preset); err == nil {
			v.PresetName = p.Name
		} else {
			v.Missing = true
		}
	}
	return v
}

// checkRecipe refuses a preset that is not in the library, or has no
// picture (a Photoshop action).
func (im *Images) checkRecipe(r presets.Recipe) error {
	if r.Preset == "" {
		return nil
	}
	p, err := im.Presets.Get(r.Preset)
	if err != nil {
		return err
	}
	if !p.Preview {
		return errors.New("a Photoshop action runs only in Photoshop: it cannot be applied here")
	}
	return nil
}

func (s *Server) editDone(w http.ResponseWriter, im *Images, id string, h presets.History, err error) {
	if err != nil {
		switch {
		case errors.Is(err, presets.ErrNoVersion):
			writeErr(w, http.StatusNotFound, err)
		default:
			imageErr(w, err)
		}
		return
	}
	s.Hub.Publish(events.Event{Type: "photos.edit", Data: map[string]string{"photo": id}})
	writeJSON(w, http.StatusOK, im.view(h))
}

func (s *Server) getEdit(w http.ResponseWriter, r *http.Request) {
	im := s.images(w)
	if im == nil {
		return
	}
	h, err := im.Photos.Edit(r.PathValue("id"))
	if err != nil {
		imageErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, im.view(h))
}

// setEdit puts a photo in a new state: {"recipe": {...}}.
func (s *Server) setEdit(w http.ResponseWriter, r *http.Request) {
	im := s.images(w)
	if im == nil {
		return
	}
	var in struct {
		Recipe presets.Recipe `json:"recipe"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if err := im.checkRecipe(in.Recipe); err != nil {
		imageErr(w, err)
		return
	}
	id := r.PathValue("id")
	h, err := im.Photos.SetEdit(id, in.Recipe, "", im.presetName)
	s.editDone(w, im, id, h, err)
}

// gotoEdit moves along the history: {"pos": n} (undo, redo, or a step).
func (s *Server) gotoEdit(w http.ResponseWriter, r *http.Request) {
	im := s.images(w)
	if im == nil {
		return
	}
	var in struct {
		Pos int `json:"pos"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	id := r.PathValue("id")
	h, err := im.Photos.Goto(id, in.Pos)
	s.editDone(w, im, id, h, err)
}

func (s *Server) saveVersion(w http.ResponseWriter, r *http.Request) {
	im := s.images(w)
	if im == nil {
		return
	}
	var in struct {
		Name string `json:"name"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	id := r.PathValue("id")
	h, err := im.Photos.SaveVersion(id, in.Name)
	s.editDone(w, im, id, h, err)
}

func (s *Server) useVersion(w http.ResponseWriter, r *http.Request) {
	im := s.images(w)
	if im == nil {
		return
	}
	id := r.PathValue("id")
	h, err := im.Photos.UseVersion(id, r.PathValue("vid"))
	s.editDone(w, im, id, h, err)
}

func (s *Server) renameVersion(w http.ResponseWriter, r *http.Request) {
	im := s.images(w)
	if im == nil {
		return
	}
	var in struct {
		Name string `json:"name"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	id := r.PathValue("id")
	h, err := im.Photos.RenameVersion(id, r.PathValue("vid"), in.Name)
	s.editDone(w, im, id, h, err)
}

func (s *Server) removeVersion(w http.ResponseWriter, r *http.Request) {
	im := s.images(w)
	if im == nil {
		return
	}
	id := r.PathValue("id")
	h, err := im.Photos.RemoveVersion(id, r.PathValue("vid"))
	s.editDone(w, im, id, h, err)
}

// workAt is a photo's working copy at most edge pixels, kept for the next
// preview (scaling is a good part of a preview's time).
func (im *Images) workAt(id string, edge int) (*image.NRGBA, error) {
	key := id + "|" + strconv.Itoa(edge)
	im.mu.Lock()
	img := im.fitted[key]
	im.mu.Unlock()
	if img != nil {
		return img, nil
	}
	src, err := im.Photos.Work(id)
	if err != nil {
		return nil, err
	}
	img = photo.Fit(src, edge)
	im.mu.Lock()
	if im.fitted == nil {
		im.fitted = map[string]*image.NRGBA{}
	}
	if _, ok := im.fitted[key]; !ok {
		im.fittedOrder = append(im.fittedOrder, key)
	}
	im.fitted[key] = img
	for len(im.fittedOrder) > 6 {
		delete(im.fitted, im.fittedOrder[0])
		im.fittedOrder = im.fittedOrder[1:]
	}
	im.mu.Unlock()
	return img, nil
}

// renderPhoto is a preview of a photo with a recipe (?r=, JSON; else its
// own), at most ?edge= pixels. Nothing is saved: the editor calls it while
// a slider moves.
func (s *Server) renderPhoto(w http.ResponseWriter, r *http.Request) {
	im := s.images(w)
	if im == nil {
		return
	}
	id := r.PathValue("id")
	var rec presets.Recipe
	q := r.URL.Query().Get("r")
	if q != "" {
		if err := json.Unmarshal([]byte(q), &rec); err != nil {
			writeErr(w, http.StatusBadRequest, errors.New("r is not a recipe"))
			return
		}
		rec = rec.Clean()
	} else {
		h, err := im.Photos.Edit(id)
		if err != nil {
			imageErr(w, err)
			return
		}
		rec = h.Current()
	}
	e := edge(r, 1024, presets.WorkEdge)
	img, err := im.workAt(id, e)
	if err != nil {
		imageErr(w, err)
		return
	}
	im.render <- struct{}{} // one at a time: the newest asked waits less
	out, err := im.Presets.Develop(img, id, rec)
	<-im.render
	if err != nil {
		imageErr(w, err)
		return
	}
	b, err := photo.JPEG(out, 85)
	if err != nil {
		imageErr(w, err)
		return
	}
	if q != "" { // the address names the picture: the browser may keep it
		w.Header().Set("Cache-Control", "private, max-age=3600")
	} else {
		w.Header().Set("Cache-Control", "no-store")
	}
	writeJPEG(w, b)
}

// exportPhoto is a photo at full size (or ?edge=) with its recipe, or a
// saved version's (?version=), as a new JPEG the browser saves, with the
// photo's EXIF.
func (s *Server) exportPhoto(w http.ResponseWriter, r *http.Request) {
	im := s.images(w)
	if im == nil {
		return
	}
	id := r.PathValue("id")
	h, err := im.Photos.Edit(id)
	if err != nil {
		imageErr(w, err)
		return
	}
	rec, suffix := h.Current(), "edited"
	if vid := r.URL.Query().Get("version"); vid != "" {
		found := false
		for _, v := range h.Versions {
			if v.ID == vid {
				rec, suffix, found = v.Recipe, v.Name, true
			}
		}
		if !found {
			writeErr(w, http.StatusNotFound, presets.ErrNoVersion)
			return
		}
	}
	var src []byte
	var img *image.NRGBA
	var ph presets.Photo
	if id == presets.SampleID {
		img, ph, err = im.Photos.Original(id)
	} else if src, ph, err = im.Photos.OriginalBytes(id); err == nil {
		img, err = photo.Decode(src)
	}
	if err != nil {
		imageErr(w, err)
		return
	}
	b, err := im.developFile(img, src, rec, atoi(r.URL.Query().Get("edge")), 92)
	if err != nil {
		imageErr(w, err)
		return
	}
	stem := strings.TrimSuffix(ph.Name, filepath.Ext(ph.Name))
	name := strings.Trim(notFileName.ReplaceAllString(stem+"-"+suffix, "-"), "-.")
	if name == "" {
		name = "photo"
	}
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`.jpg"`)
	writeJPEG(w, b)
}

func atoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

// developFile makes a finished JPEG: the recipe at full size (or at most
// edge pixels), with src's EXIF when src is a JPEG.
func (im *Images) developFile(img *image.NRGBA, src []byte, rec presets.Recipe, edge, quality int) ([]byte, error) {
	if edge >= 64 {
		img = photo.Fit(img, edge)
	}
	out, err := im.Presets.Develop(img, "", rec)
	if err != nil {
		return nil, err
	}
	b, err := photo.JPEG(out, max(50, min(100, quality)))
	if err != nil {
		return nil, err
	}
	return photo.KeepEXIF(src, b), nil
}

// applyEdit gives several photos one recipe, each a step it can undo:
// {"photos": [...], "recipe": {...}}.
func (s *Server) applyEdit(w http.ResponseWriter, r *http.Request) {
	im := s.images(w)
	if im == nil {
		return
	}
	var in struct {
		Photos []string       `json:"photos"`
		Recipe presets.Recipe `json:"recipe"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if err := im.checkRecipe(in.Recipe); err != nil {
		imageErr(w, err)
		return
	}
	if len(in.Photos) == 0 {
		writeErr(w, http.StatusBadRequest, errors.New("choose the photos first"))
		return
	}
	for _, id := range in.Photos {
		if _, err := im.Photos.Get(id); err != nil {
			imageErr(w, err)
			return
		}
	}
	for _, id := range in.Photos {
		h, err := im.Photos.Edit(id)
		if err != nil {
			imageErr(w, err)
			return
		}
		label := "Pasted: " + presets.Label(h.Current(), in.Recipe.Clean(), im.presetName)
		if _, err := im.Photos.SetEdit(id, in.Recipe, label, im.presetName); err != nil {
			imageErr(w, err)
			return
		}
		s.Hub.Publish(events.Event{Type: "photos.edit", Data: map[string]string{"photo": id}})
	}
	writeJSON(w, http.StatusOK, map[string]int{"applied": len(in.Photos)})
}

// allowedDir is a folder inside the allowed ones, resolved.
func (s *Server) allowedDir(p string) (string, error) {
	p = strings.TrimSpace(p)
	if p == "" {
		return "", errors.New("give a folder")
	}
	if strings.HasPrefix(p, "~/") || p == "~" {
		if home, err := os.UserHomeDir(); err == nil {
			p = filepath.Join(home, strings.TrimPrefix(p, "~"))
		}
	}
	if !filepath.IsAbs(p) {
		return "", errors.New("give the folder's full path")
	}
	return folders.Check(s.Store.Folders(), p)
}

func folderErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, folders.ErrNotAllowed):
		writeErr(w, http.StatusForbidden, err)
	case errors.Is(err, os.ErrNotExist):
		writeErr(w, http.StatusNotFound, errors.New("no such folder"))
	default:
		writeErr(w, http.StatusBadRequest, err)
	}
}

// listFolder is the photos a batch would read in a folder (?path=).
func (s *Server) listFolder(w http.ResponseWriter, r *http.Request) {
	if s.images(w) == nil {
		return
	}
	dir, err := s.allowedDir(r.URL.Query().Get("path"))
	if err != nil {
		folderErr(w, err)
		return
	}
	files, err := presets.PhotoFiles(dir)
	if err != nil {
		folderErr(w, err)
		return
	}
	names := make([]string, 0, len(files))
	for _, f := range files {
		names = append(names, filepath.Base(f))
	}
	writeJSON(w, http.StatusOK, map[string]any{"path": dir, "files": names})
}

// Batch is a batch export: photos with a recipe, written as new JPEGs into
// a folder.
type Batch struct {
	ID       string            `json:"id"`
	Label    string            `json:"label"`
	Out      string            `json:"out"`
	Started  time.Time         `json:"started"`
	Finished *time.Time        `json:"finished,omitempty"`
	Running  bool              `json:"running"`
	Total    int               `json:"total"`
	Done     int               `json:"done"`
	Files    []presets.Written `json:"files"`
	Failed   []presets.Skipped `json:"failed"`
	Stopped  bool              `json:"stopped,omitempty"`
	// Made is whether the batch made its folder (taking it back removes
	// the folder too, when empty).
	Made bool `json:"made,omitempty"`
	// Undone is when its files were taken back; Kept, those that were
	// not (changed since, so the person's now).
	Undone *time.Time `json:"undone,omitempty"`
	Kept   []string   `json:"kept,omitempty"`

	cancel func()
}

// BatchRequest starts a batch. The photos are the library's (each with its
// own recipe unless Recipe is given) or a folder's (Recipe needed).
type BatchRequest struct {
	Photos  []string        `json:"photos"`
	Folder  string          `json:"folder"`
	Recipe  *presets.Recipe `json:"recipe"`
	Out     string          `json:"out"`
	Edge    int             `json:"edge"`    // the long edge, 0 for full size
	Quality int             `json:"quality"` // JPEG, 50 to 100 (92)
}

// MaxBatches is how many past batches are remembered (to take back).
const MaxBatches = 30

func (im *Images) batchFile() string { return filepath.Join(im.Photos.Dir, "batches.json") }

func (im *Images) loadBatches() {
	im.batches = []*Batch{}
	if b, err := os.ReadFile(im.batchFile()); err == nil {
		json.Unmarshal(b, &im.batches)
	}
	for _, b := range im.batches {
		if b.Files == nil {
			b.Files = []presets.Written{}
		}
		if b.Failed == nil {
			b.Failed = []presets.Skipped{}
		}
		if b.Running { // Vicent stopped while it ran
			b.Running, b.Stopped = false, true
		}
	}
}

// saveBatches writes the list; im.mu is held.
func (im *Images) saveBatches() {
	if len(im.batches) > MaxBatches {
		im.batches = im.batches[len(im.batches)-MaxBatches:]
	}
	b, _ := json.Marshal(im.batches)
	tmp := im.batchFile() + ".tmp"
	if os.WriteFile(tmp, b, 0o600) == nil {
		os.Rename(tmp, im.batchFile())
	}
}

func (im *Images) batchList() []Batch {
	im.mu.Lock()
	defer im.mu.Unlock()
	out := make([]Batch, 0, len(im.batches))
	for i := len(im.batches) - 1; i >= 0; i-- {
		b := *im.batches[i]
		b.Files = append([]presets.Written{}, b.Files...)
		b.Failed = append([]presets.Skipped{}, b.Failed...)
		out = append(out, b)
	}
	return out
}

func (s *Server) publishBatches(im *Images) {
	s.Hub.Publish(events.Event{Type: "photos.batch", Data: im.batchList()})
}

func (s *Server) listBatches(w http.ResponseWriter, r *http.Request) {
	im := s.images(w)
	if im == nil {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"batches": im.batchList()})
}

// batchItem is one photo of a batch.
type batchItem struct {
	name  string // for the output's name and errors
	photo string // a library photo, or
	file  string // a file in an allowed folder
}

func (s *Server) startBatch(w http.ResponseWriter, r *http.Request) {
	im := s.images(w)
	if im == nil {
		return
	}
	var in BatchRequest
	if err := readJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if in.Recipe != nil {
		c := in.Recipe.Clean()
		in.Recipe = &c
		if err := im.checkRecipe(c); err != nil {
			imageErr(w, err)
			return
		}
	}
	var items []batchItem
	label := ""
	switch {
	case len(in.Photos) > 0 && in.Folder != "":
		writeErr(w, http.StatusBadRequest, errors.New("choose photos or a folder, not both"))
		return
	case len(in.Photos) > 0:
		for _, id := range in.Photos {
			p, err := im.Photos.Get(id)
			if err != nil {
				imageErr(w, err)
				return
			}
			items = append(items, batchItem{name: p.Name, photo: id})
		}
		label = fmt.Sprintf("%d photos", len(items))
		if len(items) == 1 {
			label = items[0].name
		}
	case in.Folder != "":
		if in.Recipe == nil {
			writeErr(w, http.StatusBadRequest, errors.New("choose what to apply to the folder's photos"))
			return
		}
		dir, err := s.allowedDir(in.Folder)
		if err != nil {
			folderErr(w, err)
			return
		}
		files, err := presets.PhotoFiles(dir)
		if err != nil {
			folderErr(w, err)
			return
		}
		for _, f := range files {
			items = append(items, batchItem{name: filepath.Base(f), file: f})
		}
		label = filepath.Base(dir)
	default:
		writeErr(w, http.StatusBadRequest, errors.New("choose photos or a folder"))
		return
	}
	if len(items) == 0 {
		writeErr(w, http.StatusBadRequest, errors.New("there are no photos there (JPEG, PNG, WebP or TIFF)"))
		return
	}
	if strings.TrimSpace(in.Out) == "" && s.Media != "" {
		// Inside Brine nobody types a folder: the photos stay with Vicent,
		// each batch in its own folder, and are taken with Download.
		in.Out = filepath.Join(s.Media, "photos", time.Now().UTC().Format("2006-01-02 150405"))
	}
	out, err := s.allowedDir(in.Out)
	if err != nil {
		folderErr(w, err)
		return
	}
	if in.Recipe != nil {
		if in.Recipe.Preset != "" {
			label += " · " + im.presetName(in.Recipe.Preset)
		} else if !in.Recipe.Plain() {
			label += " · adjusted"
		}
	} else {
		label += " · each with its edit"
	}
	if in.Quality == 0 {
		in.Quality = 92
	}

	im.mu.Lock()
	for _, b := range im.batches {
		if b.Running {
			im.mu.Unlock()
			writeErr(w, http.StatusConflict, errors.New("a batch is running already: wait for it, or stop it"))
			return
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Hour)
	b := &Batch{ID: presetsID(), Label: label, Out: out, Started: time.Now().UTC(), Running: true, Total: len(items),
		Files: []presets.Written{}, Failed: []presets.Skipped{}, cancel: cancel}
	im.batches = append(im.batches, b)
	im.saveBatches()
	view := *b
	im.mu.Unlock()
	go s.runBatch(ctx, im, b, items, in)
	writeJSON(w, http.StatusAccepted, view)
}

func presetsID() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func (s *Server) runBatch(ctx context.Context, im *Images, b *Batch, items []batchItem, in BatchRequest) {
	defer b.cancel()
	s.publishBatches(im)
	fail := func(name string, err error) {
		im.mu.Lock()
		b.Failed = append(b.Failed, presets.Skipped{File: name, Reason: err.Error()})
		im.mu.Unlock()
	}
	created := false
	for _, it := range items {
		if ctx.Err() != nil {
			break
		}
		if !created {
			// The folder may be new; it was checked to be allowed.
			if _, err := os.Stat(b.Out); errors.Is(err, os.ErrNotExist) {
				im.mu.Lock()
				b.Made = true
				im.mu.Unlock()
			}
			if err := os.MkdirAll(b.Out, 0o755); err != nil {
				fail(it.name, err)
				break
			}
			created = true
		}
		wr, err := s.batchOne(im, it, in)
		im.mu.Lock()
		if err == nil {
			b.Files = append(b.Files, wr)
		}
		b.Done++
		im.mu.Unlock()
		if err != nil {
			fail(it.name, err)
		}
		s.publishBatches(im)
	}
	im.mu.Lock()
	now := time.Now().UTC()
	b.Running, b.Finished = false, &now
	b.Stopped = ctx.Err() != nil && b.Done < b.Total
	im.saveBatches()
	im.mu.Unlock()
	s.publishBatches(im)
}

func (s *Server) batchOne(im *Images, it batchItem, in BatchRequest) (presets.Written, error) {
	var src []byte
	var err error
	rec := presets.Recipe{}.Clean()
	if in.Recipe != nil {
		rec = *in.Recipe
	}
	if it.photo != "" {
		if src, _, err = im.Photos.OriginalBytes(it.photo); err != nil {
			return presets.Written{}, err
		}
		if in.Recipe == nil {
			h, err := im.Photos.Edit(it.photo)
			if err != nil {
				return presets.Written{}, err
			}
			rec = h.Current()
		}
	} else {
		// Read again through the allowed folders: a link may point away.
		f, err := s.allowedDir(it.file)
		if err != nil {
			return presets.Written{}, err
		}
		st, err := os.Stat(f)
		if err != nil {
			return presets.Written{}, err
		}
		if st.Size() > presets.MaxPhoto {
			return presets.Written{}, errors.New("the photo is too big (at most 80 MB)")
		}
		if src, err = os.ReadFile(f); err != nil {
			return presets.Written{}, err
		}
	}
	img, err := photo.Decode(src)
	if err != nil {
		return presets.Written{}, err
	}
	data, err := im.developFile(img, src, rec, in.Edge, in.Quality)
	if err != nil {
		return presets.Written{}, err
	}
	// The output folder is checked again: it is written to now.
	out, err := s.allowedDir(in.Out)
	if err != nil {
		return presets.Written{}, err
	}
	return presets.WriteNew(out, presets.OutputName(it.name), data)
}

func (im *Images) batch(id string) *Batch {
	for _, b := range im.batches {
		if b.ID == id {
			return b
		}
	}
	return nil
}

func (s *Server) stopBatch(w http.ResponseWriter, r *http.Request) {
	im := s.images(w)
	if im == nil {
		return
	}
	im.mu.Lock()
	b := im.batch(r.PathValue("id"))
	if b != nil && b.cancel != nil {
		b.cancel()
	}
	im.mu.Unlock()
	if b == nil {
		writeErr(w, http.StatusNotFound, errors.New("no such batch"))
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// undoBatch takes back the files a batch wrote, the ones nobody changed
// since; then the folder, when the batch made it and it is empty.
func (s *Server) undoBatch(w http.ResponseWriter, r *http.Request) {
	im := s.images(w)
	if im == nil {
		return
	}
	im.mu.Lock()
	b := im.batch(r.PathValue("id"))
	switch {
	case b == nil:
		im.mu.Unlock()
		writeErr(w, http.StatusNotFound, errors.New("no such batch"))
		return
	case b.Running:
		im.mu.Unlock()
		writeErr(w, http.StatusConflict, errors.New("stop the batch first"))
		return
	case b.Undone != nil:
		im.mu.Unlock()
		writeErr(w, http.StatusConflict, errors.New("this batch was taken back already"))
		return
	}
	files := append([]presets.Written(nil), b.Files...)
	im.mu.Unlock()
	// Only files inside the allowed folders are touched.
	var ok []presets.Written
	var kept []string
	for _, f := range files {
		if _, err := s.allowedDir(f.Path); err != nil {
			kept = append(kept, f.Path)
			continue
		}
		ok = append(ok, f)
	}
	removed, more := presets.TakeBack(ok)
	kept = append(kept, more...)
	if ents, err := os.ReadDir(b.Out); err == nil && len(ents) == 0 && b.Made {
		os.Remove(b.Out)
	}
	im.mu.Lock()
	now := time.Now().UTC()
	b.Undone, b.Kept = &now, kept
	im.saveBatches()
	view := *b
	im.mu.Unlock()
	s.publishBatches(im)
	writeJSON(w, http.StatusOK, map[string]any{"removed": removed, "kept": kept, "batch": view})
}

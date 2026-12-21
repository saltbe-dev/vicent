package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/saltbe-dev/vicent/internal/agent"
	"github.com/saltbe-dev/vicent/internal/events"
	"github.com/saltbe-dev/vicent/internal/photo"
	"github.com/saltbe-dev/vicent/internal/presets"
	"github.com/saltbe-dev/vicent/internal/video"
)

// Videos is the video track: the videos, their exports, and their chats
// with the agent.
type Videos struct {
	Store *video.Store

	mu      sync.Mutex
	exports []*VideoExport
	chats   map[string]*videoChat
}

// VideoExport is a video rendered from its original into a new file.
type VideoExport struct {
	ID       string           `json:"id"`
	Video    string           `json:"video"`
	Name     string           `json:"name"` // the video's
	Out      string           `json:"out"`  // the folder
	Short    int              `json:"short"`
	Started  time.Time        `json:"started"`
	Finished *time.Time       `json:"finished,omitempty"`
	Running  bool             `json:"running"`
	Progress float64          `json:"progress"`
	Error    string           `json:"error,omitempty"`
	Stopped  bool             `json:"stopped,omitempty"`
	File     *presets.Written `json:"file,omitempty"`
	Made     bool             `json:"made,omitempty"` // the folder was made for it
	Undone   *time.Time       `json:"undone,omitempty"`
	Kept     bool             `json:"kept,omitempty"` // taken back, but changed since: kept
	cancel   func()
}

type videoChat struct {
	run     *run
	chat    []agent.Message
	session string
	// cli is the CLI the session is a conversation of.
	cli string
}

// OpenVideos opens the videos in Vicent's data. ff may be nil (no ffmpeg).
func (s *Server) OpenVideos(dir string, ff *video.FFmpeg) error {
	st, err := video.Open(dir, ff)
	if err != nil {
		return err
	}
	st.Changed = func(v video.Video) { s.Hub.Publish(events.Event{Type: "video", Data: v}) }
	s.Videos = &Videos{Store: st, chats: map[string]*videoChat{}}
	s.Videos.loadExports()
	return nil
}

func (vs *Videos) exportsFile() string { return filepath.Join(vs.Store.Dir, "exports.json") }

func (vs *Videos) loadExports() {
	b, err := os.ReadFile(vs.exportsFile())
	if err != nil {
		return
	}
	_ = json.Unmarshal(b, &vs.exports)
	for _, e := range vs.exports {
		if e.Running { // the daemon stopped during it
			e.Running, e.Stopped = false, true
		}
	}
}

// saveExports keeps the last 30. Under vs.mu.
func (vs *Videos) saveExports() {
	if n := len(vs.exports) - 30; n > 0 {
		vs.exports = vs.exports[n:]
	}
	b, _ := json.MarshalIndent(vs.exports, "", "  ")
	_ = os.WriteFile(vs.exportsFile(), b, 0o600)
}

func (s *Server) videoRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/video/status", s.videoStatus)
	mux.HandleFunc("GET /api/video/browse", s.browseVideos)
	mux.HandleFunc("GET /api/video/font", s.videoFont)
	mux.HandleFunc("GET /api/video/videos", s.listVideos)
	mux.HandleFunc("POST /api/video/videos", s.addVideo)
	mux.HandleFunc("POST /api/video/upload", s.uploadVideo)
	mux.HandleFunc("GET /api/video/exports/{eid}/file", s.downloadVideoExport)
	mux.HandleFunc("GET /api/video/videos/{id}", s.getVideo)
	mux.HandleFunc("DELETE /api/video/videos/{id}", s.removeVideo)
	mux.HandleFunc("PATCH /api/video/videos/{id}", s.renameVideo)
	mux.HandleFunc("GET /api/video/videos/{id}/estimate", s.videoEstimate)
	mux.HandleFunc("POST /api/video/videos/{id}/retry", s.retryVideo)
	mux.HandleFunc("GET /api/video/videos/{id}/proxy", s.videoFile("proxy"))
	mux.HandleFunc("GET /api/video/videos/{id}/strip", s.videoFile("strip"))
	mux.HandleFunc("GET /api/video/videos/{id}/levels", s.videoFile("levels"))
	mux.HandleFunc("GET /api/video/videos/{id}/edit", s.videoEdit)
	mux.HandleFunc("PUT /api/video/videos/{id}/edit", s.setVideoEdit)
	mux.HandleFunc("POST /api/video/videos/{id}/edit/goto", s.gotoVideoEdit)
	mux.HandleFunc("POST /api/video/videos/{id}/edit/do", s.doVideoEdit)
	mux.HandleFunc("GET /api/video/videos/{id}/silences", s.videoSilences)
	mux.HandleFunc("POST /api/video/videos/{id}/cut-silences", s.cutSilences)
	mux.HandleFunc("GET /api/video/videos/{id}/summary", s.videoSummary)
	mux.HandleFunc("GET /api/video/lut", s.videoLUT)
	mux.HandleFunc("GET /api/video/videos/{id}/frame", s.videoFrame)
	mux.HandleFunc("GET /api/video/exports", s.listVideoExports)
	mux.HandleFunc("POST /api/video/videos/{id}/exports", s.startVideoExport)
	mux.HandleFunc("DELETE /api/video/exports/{eid}", s.stopVideoExport)
	mux.HandleFunc("POST /api/video/exports/{eid}/undo", s.undoVideoExport)
	mux.HandleFunc("GET /api/video/videos/{id}/chat", s.videoChat)
	mux.HandleFunc("POST /api/video/videos/{id}/ask", s.askVideo)
	mux.HandleFunc("POST /api/video/videos/{id}/cancel", s.cancelVideo)
}

func (s *Server) videos(w http.ResponseWriter) *Videos {
	if s.Videos == nil {
		writeErr(w, http.StatusServiceUnavailable, errors.New("videos are not available"))
	}
	return s.Videos
}

func videoErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, video.ErrNoVideo):
		writeErr(w, http.StatusNotFound, err)
	case errors.Is(err, video.ErrNotYet), errors.Is(err, video.ErrChanged):
		writeErr(w, http.StatusConflict, err)
	case errors.Is(err, video.ErrNoFFmpeg):
		writeErr(w, http.StatusServiceUnavailable, err)
	default:
		writeErr(w, http.StatusBadRequest, err)
	}
}

func (s *Server) videoStatus(w http.ResponseWriter, r *http.Request) {
	vs := s.videos(w)
	if vs == nil {
		return
	}
	out := map[string]any{"ffmpeg": vs.Store.FF != nil, "exts": video.Exts, "sizes": video.Sizes}
	if ff := vs.Store.FF; ff != nil {
		out["version"], out["encoder"] = ff.Version, ff.Encoder()
	} else {
		out["hint"] = video.ErrNoFFmpeg.Error()
	}
	writeJSON(w, http.StatusOK, out)
}

// browseVideos lists a folder inside the allowed ones: its folders and its
// videos (?path=; none for the allowed folders themselves).
func (s *Server) browseVideos(w http.ResponseWriter, r *http.Request) {
	type entry struct {
		Name string `json:"name"`
		Path string `json:"path"`
		Size int64  `json:"size,omitempty"`
	}
	p := r.URL.Query().Get("path")
	if p == "" {
		var roots []entry
		for _, f := range s.Store.Folders() {
			roots = append(roots, entry{Name: filepath.Base(f), Path: f})
		}
		writeJSON(w, http.StatusOK, map[string]any{"path": "", "dirs": orEmpty(roots), "files": []entry{}})
		return
	}
	dir, err := s.allowedDir(p)
	if err != nil {
		folderErr(w, err)
		return
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		folderErr(w, err)
		return
	}
	var dirs, files []entry
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), ".") {
			continue
		}
		full := filepath.Join(dir, e.Name())
		switch {
		case e.IsDir():
			dirs = append(dirs, entry{Name: e.Name(), Path: full})
		case e.Type().IsRegular() && video.IsVideo(e.Name()):
			info, err := e.Info()
			if err == nil {
				files = append(files, entry{Name: e.Name(), Path: full, Size: info.Size()})
			}
		}
	}
	parent := ""
	if up := filepath.Dir(dir); up != dir {
		if _, err := s.allowedDir(up); err == nil {
			parent = up
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"path": dir, "parent": parent, "dirs": orEmpty(dirs), "files": orEmpty(files)})
}

func orEmpty[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

func (s *Server) videoFont(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "font/ttf")
	w.Header().Set("Cache-Control", "private, max-age=86400")
	w.Write(video.Font())
}

func (s *Server) listVideos(w http.ResponseWriter, r *http.Request) {
	vs := s.videos(w)
	if vs == nil {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"videos": orEmpty(vs.Store.List())})
}

func (s *Server) addVideo(w http.ResponseWriter, r *http.Request) {
	vs := s.videos(w)
	if vs == nil {
		return
	}
	var in struct {
		Path string `json:"path"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	p, err := s.allowedDir(in.Path)
	if err != nil {
		folderErr(w, err)
		return
	}
	if !video.IsVideo(p) {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("not a video Vicent opens (%s)", strings.Join(video.Exts, ", ")))
		return
	}
	v, err := vs.Store.Add(r.Context(), p)
	if err != nil {
		videoErr(w, err)
		return
	}
	s.Hub.Publish(events.Event{Type: "video", Data: v})
	writeJSON(w, http.StatusAccepted, v)
}

func (s *Server) getVideo(w http.ResponseWriter, r *http.Request) {
	vs := s.videos(w)
	if vs == nil {
		return
	}
	v, err := vs.Store.Get(r.PathValue("id"))
	if err != nil {
		videoErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (s *Server) removeVideo(w http.ResponseWriter, r *http.Request) {
	vs := s.videos(w)
	if vs == nil {
		return
	}
	id := r.PathValue("id")
	vs.mu.Lock()
	if c := vs.chats[id]; c != nil && c.run != nil {
		vs.mu.Unlock()
		writeErr(w, http.StatusConflict, errBusy)
		return
	}
	delete(vs.chats, id)
	vs.mu.Unlock()
	v, _ := vs.Store.Get(id)
	_ = s.attachStore().RemoveScope("video-" + id)
	if err := vs.Store.Remove(id); err != nil {
		videoErr(w, err)
		return
	}
	// A video the browser sent is Vicent's own copy, kept for nothing else.
	if s.uploaded(v.Path) {
		os.Remove(v.Path)
	}
	s.Hub.Publish(events.Event{Type: "video.removed", Data: map[string]string{"id": id}})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) retryVideo(w http.ResponseWriter, r *http.Request) {
	vs := s.videos(w)
	if vs == nil {
		return
	}
	v, err := vs.Store.Retry(r.PathValue("id"))
	if err != nil {
		videoErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// videoFile serves a video's proxy (with ranges, to seek), filmstrip or
// sound levels.
func (s *Server) videoFile(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		vs := s.videos(w)
		if vs == nil {
			return
		}
		v, err := vs.Store.Ready(r.PathValue("id"))
		if err != nil {
			videoErr(w, err)
			return
		}
		var p, ct string
		switch kind {
		case "proxy":
			p, ct = vs.Store.ProxyPath(v.ID), "video/mp4"
		case "strip":
			p, ct = vs.Store.StripPath(v.ID), "image/jpeg"
		default:
			p, ct = vs.Store.LevelsPath(v.ID), "application/octet-stream"
		}
		f, err := os.Open(p)
		if err != nil {
			videoErr(w, err)
			return
		}
		defer f.Close()
		st, err := f.Stat()
		if err != nil {
			videoErr(w, err)
			return
		}
		w.Header().Set("Content-Type", ct)
		w.Header().Set("Cache-Control", "private, no-cache")
		http.ServeContent(w, r, "", st.ModTime(), f)
	}
}

// videoEditView is a video's history, as the editor shows it.
type videoEditView struct {
	video.History
	Edit       video.Edit `json:"edit"`
	PresetName string     `json:"presetName,omitempty"`
	Length     float64    `json:"length"`
	Changed    bool       `json:"changed"`
}

func (s *Server) videoView(v video.Video, h video.History) videoEditView {
	out := videoEditView{History: h, Edit: h.Current(), Changed: h.Changed}
	out.Length = out.Edit.Length(v.Info.Duration)
	if p := out.Edit.Look.Preset; p != "" && s.Images != nil {
		out.PresetName = s.Images.presetName(p)
	}
	return out
}

func (s *Server) presetNamer() func(string) string {
	return func(id string) string {
		if s.Images == nil {
			return id
		}
		return s.Images.presetName(id)
	}
}

// editDone answers with the history and tells the editors.
func (s *Server) videoEditDone(w http.ResponseWriter, id string, h video.History, err error) {
	if err != nil {
		videoErr(w, err)
		return
	}
	v, _ := s.Videos.Store.Get(id)
	view := s.videoView(v, h)
	s.Hub.Publish(events.Event{Type: "video.edit", Data: map[string]any{"id": id, "edit": view}})
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) videoEdit(w http.ResponseWriter, r *http.Request) {
	vs := s.videos(w)
	if vs == nil {
		return
	}
	id := r.PathValue("id")
	v, err := vs.Store.Get(id)
	if err != nil {
		videoErr(w, err)
		return
	}
	h, err := vs.Store.Edit(id)
	if err != nil {
		videoErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.videoView(v, h))
}

// checkLook refuses a look whose preset cannot be applied.
func (s *Server) checkLook(r presets.Recipe) error {
	if r.Preset == "" {
		return nil
	}
	if s.Images == nil {
		return errors.New("the preset library is not available")
	}
	return s.Images.checkRecipe(r)
}

func (s *Server) setVideoEdit(w http.ResponseWriter, r *http.Request) {
	vs := s.videos(w)
	if vs == nil {
		return
	}
	var in struct {
		Edit  video.Edit `json:"edit"`
		Label string     `json:"label"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if err := s.checkLook(in.Edit.Look); err != nil {
		imageErr(w, err)
		return
	}
	id := r.PathValue("id")
	h, err := vs.Store.SetEdit(id, in.Edit, cleanLabel(in.Label), s.presetNamer())
	s.videoEditDone(w, id, h, err)
}

func cleanLabel(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > 80 {
		s = string(r[:79]) + "…"
	}
	return s
}

func (s *Server) gotoVideoEdit(w http.ResponseWriter, r *http.Request) {
	vs := s.videos(w)
	if vs == nil {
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
	h, err := vs.Store.Goto(id, in.Pos)
	s.videoEditDone(w, id, h, err)
}

// doVideoEdit makes a change by name (the agent's tools).
func (s *Server) doVideoEdit(w http.ResponseWriter, r *http.Request) {
	vs := s.videos(w)
	if vs == nil {
		return
	}
	var in struct {
		video.Change
		Label string `json:"label"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if in.Look != nil {
		if err := s.checkLook(*in.Look); err != nil {
			imageErr(w, err)
			return
		}
	}
	id := r.PathValue("id")
	h, err := vs.Store.Do(id, in.Change, cleanLabel(in.Label), s.presetNamer())
	s.videoEditDone(w, id, h, err)
}

// silenceParams reads ?db=&min=&pad= (or the same in a body), with the
// defaults that suit speech.
type silenceParams struct {
	DB  float64 `json:"threshold_db"`
	Min float64 `json:"min_seconds"`
	Pad float64 `json:"pad_seconds"`
}

func (p *silenceParams) clean() {
	if p.DB == 0 {
		p.DB = -40
	}
	if p.Min == 0 {
		p.Min = 0.6
	}
	if p.Pad == 0 {
		p.Pad = 0.12
	}
	p.DB = math.Max(-90, math.Min(-10, p.DB))
	p.Min = math.Max(0.1, math.Min(30, p.Min))
	p.Pad = math.Max(0, math.Min(1, p.Pad))
}

func (s *Server) findSilences(id string, p silenceParams) ([]video.Range, error) {
	levels, err := s.Videos.Store.Levels(id)
	if err != nil {
		return nil, err
	}
	p.clean()
	v, err := s.Videos.Store.Get(id)
	if err != nil {
		return nil, err
	}
	// The sound can run a little past the picture.
	var out []video.Range
	for _, r := range video.Silences(levels, p.DB, p.Min, p.Pad) {
		r.End = math.Min(r.End, v.Info.Duration)
		if r.End-r.Start >= video.MinCut {
			out = append(out, r)
		}
	}
	return orEmpty(out), nil
}

func (s *Server) videoSilences(w http.ResponseWriter, r *http.Request) {
	vs := s.videos(w)
	if vs == nil {
		return
	}
	q := r.URL.Query()
	num := func(k string) float64 {
		v, _ := strconv.ParseFloat(q.Get(k), 64)
		return v
	}
	p := silenceParams{DB: num("db"), Min: num("min"), Pad: num("pad")}
	got, err := s.findSilences(r.PathValue("id"), p)
	if err != nil {
		videoErr(w, err)
		return
	}
	p.clean()
	total := 0.0
	for _, g := range got {
		total += g.Len()
	}
	writeJSON(w, http.StatusOK, map[string]any{"silences": got, "total": total, "params": p})
}

// cutSilences cuts the quiet stretches, one step.
func (s *Server) cutSilences(w http.ResponseWriter, r *http.Request) {
	vs := s.videos(w)
	if vs == nil {
		return
	}
	var p silenceParams
	if err := readJSON(r, &p); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	id := r.PathValue("id")
	got, err := s.findSilences(id, p)
	if err != nil {
		videoErr(w, err)
		return
	}
	if len(got) == 0 {
		writeErr(w, http.StatusBadRequest, errors.New("no silence that long and that quiet"))
		return
	}
	label := fmt.Sprintf("Cut %d silences", len(got))
	if len(got) == 1 {
		label = "Cut a silence"
	}
	h, err := vs.Store.Do(id, video.Change{Cut: got}, label, s.presetNamer())
	s.videoEditDone(w, id, h, err)
}

// videoSummary is the video and its edit in words, for the agent.
func (s *Server) videoSummary(w http.ResponseWriter, r *http.Request) {
	vs := s.videos(w)
	if vs == nil {
		return
	}
	id := r.PathValue("id")
	v, err := vs.Store.Get(id)
	if err != nil {
		videoErr(w, err)
		return
	}
	h, err := vs.Store.Edit(id)
	if err != nil {
		videoErr(w, err)
		return
	}
	e := h.Current()
	in := v.Info
	var b strings.Builder
	fmt.Fprintf(&b, "Video %q: %s long, %d×%d, %.3g fps, %s.\n", v.Name, video.Clock(in.Duration), in.Width, in.Height, in.FPS, map[bool]string{true: "with sound", false: "no sound"}[in.Audio])
	if v.State != "ready" {
		fmt.Fprintf(&b, "Still being prepared (%d%%): edits wait until it is ready.\n", int(v.Progress*100))
	}
	fmt.Fprintf(&b, "Edited length: %s (times below are on the original's clock, in seconds).\n", video.Clock(e.Length(in.Duration)))
	if len(e.Cuts) == 0 {
		b.WriteString("Cuts: none.\n")
	} else {
		fmt.Fprintf(&b, "Cuts (%d):", len(e.Cuts))
		for i, c := range e.Cuts {
			if i == 200 {
				fmt.Fprintf(&b, " … and %d more", len(e.Cuts)-200)
				break
			}
			fmt.Fprintf(&b, " %.2f–%.2f", c.Start, c.End)
		}
		b.WriteString("\n")
	}
	if len(e.Captions) == 0 {
		b.WriteString("Captions: none.\n")
	} else {
		fmt.Fprintf(&b, "Captions (%d), id | start | end | position | style | text:\n", len(e.Captions))
		for i, c := range e.Captions {
			if i == 300 {
				fmt.Fprintf(&b, "… and %d more\n", len(e.Captions)-300)
				break
			}
			pos, style := "bottom", "caption"
			if c.Position != "" {
				pos = c.Position
			}
			if c.Style != "" {
				style = c.Style
			}
			fmt.Fprintf(&b, "%s | %.2f | %.2f | %s | %s | %s\n", c.ID, c.Start, c.End, pos, style, c.Text)
		}
	}
	look := "none"
	if e.Look.Preset != "" {
		look = fmt.Sprintf("preset %s (%s) at %g%%", e.Look.Preset, s.presetNamer()(e.Look.Preset), e.Look.Amount)
	}
	if adj, _ := json.Marshal(e.Look.Adjust); string(adj) != "{}" {
		look += ", adjustments " + string(adj)
	}
	fmt.Fprintf(&b, "Look: %s.\n", look)
	if e.Frame.Aspect == "" {
		b.WriteString("Frame: the original's.\n")
	} else {
		fmt.Fprintf(&b, "Frame: %s, centered at x %.2f, y %.2f of the picture.\n", e.Frame.Aspect, e.Frame.X, e.Frame.Y)
	}
	fmt.Fprintf(&b, "History: step %d of %d (%s).\n", h.Pos+1, len(h.States), h.States[h.Pos].Label)
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Write([]byte(b.String()))
}

// lookCube bakes a look into a LUT (nil for none).
func (s *Server) lookCube(r presets.Recipe) (*photo.LUT, error) {
	r = r.Clean()
	if r.Preset == "" && (r.Adjust == presets.Adjust{} || colorless(r.Adjust)) {
		return nil, nil
	}
	if s.Images == nil {
		return nil, errors.New("the preset library is not available")
	}
	return s.Images.Presets.Cube(r, presets.CubeSize)
}

func colorless(a presets.Adjust) bool {
	a.Clarity, a.Texture, a.Dehaze, a.Vignette, a.Grain = 0, 0, 0, 0, 0
	return a == presets.Adjust{}
}

// videoLUT is a look as a LUT for the editor's WebGL preview (?r= the look
// as JSON): a byte per channel, red fastest, then green, then blue.
func (s *Server) videoLUT(w http.ResponseWriter, r *http.Request) {
	var look presets.Recipe
	if err := json.Unmarshal([]byte(r.URL.Query().Get("r")), &look); err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("bad look"))
		return
	}
	lut, err := s.lookCube(look)
	if err != nil {
		imageErr(w, err)
		return
	}
	n := presets.CubeSize
	out := make([]byte, n*n*n*3)
	for i := range out {
		if lut == nil {
			// The identity.
			c, p := i%3, i/3
			v := []int{p % n, (p / n) % n, p / n / n}[c]
			out[i] = byte(math.Round(float64(v) * 255 / float64(n-1)))
			continue
		}
		out[i] = byte(math.Round(math.Max(0, math.Min(1, float64(lut.Data[i]))) * 255))
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("X-LUT-Size", strconv.Itoa(n))
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.Write(out)
}

// videoFrame is the edited picture at t seconds of the original (?t=,
// ?edge=), from the proxy: with the look and the frame (not the captions).
func (s *Server) videoFrame(w http.ResponseWriter, r *http.Request) {
	vs := s.videos(w)
	if vs == nil {
		return
	}
	id := r.PathValue("id")
	v, err := vs.Store.Ready(id)
	if err != nil {
		videoErr(w, err)
		return
	}
	t, err := strconv.ParseFloat(r.URL.Query().Get("t"), 64)
	if err != nil || t < 0 || t > v.Info.Duration {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("give a time from 0 to %.2f seconds", v.Info.Duration))
		return
	}
	h, err := vs.Store.Edit(id)
	if err != nil {
		videoErr(w, err)
		return
	}
	e := h.Current()
	img, err := vs.Store.FF.Still(r.Context(), vs.Store.ProxyPath(id), math.Min(t, v.Info.Duration-0.05))
	if err != nil {
		videoErr(w, err)
		return
	}
	lut, err := s.lookCube(e.Look)
	if err != nil {
		imageErr(w, err)
		return
	}
	if lut != nil {
		img = lut.Apply(img)
	}
	cw, ch, x, y := video.CropRect(img.Rect.Dx(), img.Rect.Dy(), e.Frame)
	img = photo.NRGBA(img.SubImage(image.Rect(x, y, x+cw, y+ch).Add(img.Rect.Min)))
	img = photo.Fit(img, edge(r, 768, 1280))
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85}); err != nil {
		videoErr(w, err)
		return
	}
	writeJPEG(w, buf.Bytes())
}

func (s *Server) listVideoExports(w http.ResponseWriter, r *http.Request) {
	vs := s.videos(w)
	if vs == nil {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"exports": vs.exportList()})
}

// exportList is the exports, the newest first.
func (vs *Videos) exportList() []VideoExport {
	vs.mu.Lock()
	defer vs.mu.Unlock()
	out := []VideoExport{}
	for i := len(vs.exports) - 1; i >= 0; i-- {
		out = append(out, *vs.exports[i])
	}
	return out
}

func (s *Server) publishExports() {
	s.Hub.Publish(events.Event{Type: "video.exports", Data: s.Videos.exportList()})
}

// startVideoExport renders a video's edit, from the original, into a new
// file in an allowed folder.
func (s *Server) startVideoExport(w http.ResponseWriter, r *http.Request) {
	vs := s.videos(w)
	if vs == nil {
		return
	}
	var in struct {
		Out   string `json:"out"`
		Short int    `json:"short"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	id := r.PathValue("id")
	v, err := vs.Store.Source(id)
	if err == nil && v.State != "ready" {
		err = video.ErrNotYet
	}
	if err != nil {
		videoErr(w, err)
		return
	}
	if !validShort(in.Short) {
		writeErr(w, http.StatusBadRequest, errors.New("bad size"))
		return
	}
	if strings.TrimSpace(in.Out) == "" {
		in.Out = filepath.Join(filepath.Dir(v.Path), "Vicent")
	}
	out, err := s.allowedDir(in.Out)
	if err != nil {
		folderErr(w, err)
		return
	}
	h, err := vs.Store.Edit(id)
	if err != nil {
		videoErr(w, err)
		return
	}
	lut, err := s.lookCube(h.Current().Look)
	if err != nil {
		imageErr(w, err)
		return
	}
	vs.mu.Lock()
	for _, x := range vs.exports {
		if x.Running {
			vs.mu.Unlock()
			writeErr(w, http.StatusConflict, errors.New("an export is running: wait for it, or stop it"))
			return
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Hour)
	x := &VideoExport{ID: presetsID(), Video: id, Name: v.Name, Out: out, Short: in.Short, Started: time.Now().UTC(), Running: true, cancel: cancel}
	vs.exports = append(vs.exports, x)
	vs.saveExports()
	view := *x
	vs.mu.Unlock()
	var cube []byte
	if lut != nil {
		cube = lut.Cube()
	}
	go s.runVideoExport(ctx, x, v, h.Current(), cube)
	writeJSON(w, http.StatusAccepted, view)
}

func validShort(n int) bool {
	for _, s := range video.Sizes {
		if s == n {
			return true
		}
	}
	return false
}

func (s *Server) runVideoExport(ctx context.Context, x *VideoExport, v video.Video, e video.Edit, cube []byte) {
	vs := s.Videos
	defer x.cancel()
	s.publishExports()
	finish := func(err error) {
		vs.mu.Lock()
		now := time.Now().UTC()
		x.Running, x.Finished = false, &now
		if err != nil {
			if ctx.Err() != nil {
				x.Stopped = true
			} else {
				x.Error = err.Error()
			}
		}
		vs.saveExports()
		vs.mu.Unlock()
		s.publishExports()
	}
	// The folder may be new; it was checked to be allowed, and is again now.
	out, err := s.allowedDir(x.Out)
	if err != nil {
		finish(err)
		return
	}
	if _, err := os.Stat(out); errors.Is(err, os.ErrNotExist) {
		vs.mu.Lock()
		x.Made = true
		vs.mu.Unlock()
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		finish(err)
		return
	}
	// The video's name, made safe as a photo's is, as an MP4.
	name := strings.TrimSuffix(presets.OutputName(v.Name), ".jpg") + " edited.mp4"
	dst, err := presets.ReserveNew(out, name)
	if err != nil {
		finish(err)
		return
	}
	// The original is read again through the allowed folders: a link may
	// point away by now.
	if _, err := s.allowedDir(v.Path); err != nil {
		os.Remove(dst)
		finish(err)
		return
	}
	last := time.Time{}
	err = vs.Store.FF.Export(ctx, v.Path, v.Info, e, dst, video.ExportOptions{Short: x.Short, Cube: cube}, func(p float64) {
		if time.Since(last) < 300*time.Millisecond {
			return
		}
		last = time.Now()
		vs.mu.Lock()
		x.Progress = math.Round(p*1000) / 1000
		vs.mu.Unlock()
		s.publishExports()
	})
	if err != nil {
		os.Remove(dst) // ours: reserved, never written
		finish(err)
		return
	}
	wr, err := presets.Hashed(dst)
	if err != nil {
		finish(err)
		return
	}
	vs.mu.Lock()
	x.File, x.Progress = &wr, 1
	vs.mu.Unlock()
	finish(nil)
}

func (vs *Videos) export(id string) *VideoExport {
	for _, x := range vs.exports {
		if x.ID == id {
			return x
		}
	}
	return nil
}

func (s *Server) stopVideoExport(w http.ResponseWriter, r *http.Request) {
	vs := s.videos(w)
	if vs == nil {
		return
	}
	vs.mu.Lock()
	x := vs.export(r.PathValue("eid"))
	if x != nil && x.cancel != nil && x.Running {
		x.cancel()
	}
	vs.mu.Unlock()
	if x == nil {
		writeErr(w, http.StatusNotFound, errors.New("no such export"))
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// undoVideoExport takes back the file an export wrote, when nobody changed
// it since; then its folder, when the export made it and it is empty.
func (s *Server) undoVideoExport(w http.ResponseWriter, r *http.Request) {
	vs := s.videos(w)
	if vs == nil {
		return
	}
	vs.mu.Lock()
	x := vs.export(r.PathValue("eid"))
	switch {
	case x == nil:
		vs.mu.Unlock()
		writeErr(w, http.StatusNotFound, errors.New("no such export"))
		return
	case x.Running:
		vs.mu.Unlock()
		writeErr(w, http.StatusConflict, errors.New("stop the export first"))
		return
	case x.Undone != nil || x.File == nil:
		vs.mu.Unlock()
		writeErr(w, http.StatusConflict, errors.New("there is nothing to take back"))
		return
	}
	file := *x.File
	vs.mu.Unlock()
	removed := 0
	if _, err := s.allowedDir(file.Path); err == nil {
		removed, _ = presets.TakeBack([]presets.Written{file})
	}
	if ents, err := os.ReadDir(x.Out); err == nil && len(ents) == 0 && x.Made {
		os.Remove(x.Out)
	}
	vs.mu.Lock()
	now := time.Now().UTC()
	x.Undone, x.Kept = &now, removed == 0
	vs.saveExports()
	view := *x
	vs.mu.Unlock()
	s.publishExports()
	writeJSON(w, http.StatusOK, map[string]any{"removed": removed, "export": view})
}

// The video's chat with the agent.

func (s *Server) videoChat(w http.ResponseWriter, r *http.Request) {
	vs := s.videos(w)
	if vs == nil {
		return
	}
	id := r.PathValue("id")
	if _, err := vs.Store.Get(id); err != nil {
		videoErr(w, err)
		return
	}
	out := map[string]any{"messages": []agent.Message{}}
	vs.mu.Lock()
	if c := vs.chats[id]; c != nil {
		out["messages"] = append([]agent.Message{}, c.chat...)
		if c.run != nil {
			out["run"] = c.run.view()
		}
	}
	vs.mu.Unlock()
	writeJSON(w, http.StatusOK, out)
}

func (vs *Videos) addMessage(id string, m agent.Message) {
	vs.mu.Lock()
	defer vs.mu.Unlock()
	c := vs.chats[id]
	if c == nil {
		c = &videoChat{}
		vs.chats[id] = c
	}
	c.chat = append(c.chat, m)
	if len(c.chat) > maxChat {
		c.chat = c.chat[len(c.chat)-maxChat:]
	}
}

func (s *Server) askVideo(w http.ResponseWriter, r *http.Request) {
	vs := s.videos(w)
	if vs == nil {
		return
	}
	id := r.PathValue("id")
	if _, err := vs.Store.Ready(id); err != nil {
		videoErr(w, err)
		return
	}
	var in struct {
		Text  string         `json:"text"`
		Files []attachedFile `json:"files"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	text := strings.TrimSpace(in.Text)
	if text == "" && len(in.Files) > 0 {
		text = "Here are some files."
	}
	files, prep, err := s.attached("video-"+id, in.Files, "", nil, s.choiceOf("").CLI, true)
	block := ""
	if err == nil && prep != nil {
		block, err = prep() // nothing goes into a project: only the block
	}
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if text == "" || len(text) > 8000 {
		writeErr(w, http.StatusBadRequest, errors.New("say what to change (at most 8000 characters)"))
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), RunTimeout)
	rn := &run{id: presetsID(), title: text, started: time.Now().UTC(), cancel: cancel}
	vs.mu.Lock()
	c := vs.chats[id]
	if c == nil {
		c = &videoChat{}
		vs.chats[id] = c
	}
	if c.run != nil {
		vs.mu.Unlock()
		cancel()
		writeErr(w, http.StatusConflict, errBusy)
		return
	}
	c.run = rn
	session := c.session
	ch := s.choiceOf("")
	if session != "" && c.cli != ch.CLI {
		// Another CLI's conversation: this one takes it over.
		var lines []string
		for _, m := range c.chat {
			if (m.Kind == "user" || m.Kind == "done" || m.Kind == "text") && m.Text != "" {
				lines = append(lines, map[bool]string{true: "Person: ", false: "Agent: "}[m.Kind == "user"]+m.Text)
			}
		}
		if len(lines) > 30 {
			lines = lines[len(lines)-30:]
		}
		text = "<handover>\nThis video's conversation was with another AI model; you take it over. What was said:\n" + strings.Join(lines, "\n") + "\nThe edit as it is now: ask video_info.\n</handover>\n\n" + text
		session = ""
	}
	vs.mu.Unlock()
	user := agent.Message{Kind: "user", Text: strings.TrimSpace(in.Text), Files: files, At: time.Now().UTC()}
	vs.addMessage(id, user)
	s.Hub.Publish(events.Event{Type: "video.message", Data: map[string]any{"id": id, "message": user}})
	s.Hub.Publish(events.Event{Type: "video.run", Data: map[string]any{"id": id, "state": "running", "run": rn.view()}})
	go s.runVideoAgent(ctx, id, rn, block+text, session, ch)
	writeJSON(w, http.StatusAccepted, rn.view())
}

func (s *Server) runVideoAgent(ctx context.Context, id string, rn *run, prompt, session string, ch agent.Choice) {
	vs := s.Videos
	defer rn.cancel()
	name := s.modelName(ch)
	emit := func(m agent.Message) {
		if m.Kind == "text" || m.Kind == "done" {
			m.Model = name
		}
		vs.addMessage(id, m)
		s.Hub.Publish(events.Event{Type: "video.message", Data: map[string]any{"id": id, "message": m}})
	}
	// The agent works in the video's own folder in Vicent's data: nothing
	// of the person's is there.
	dir := filepath.Join(vs.Store.Dir, id)
	res, err := s.Runner.Run(ctx, agent.Request{CLI: ch.CLI, Model: ch.Model, Video: id, Dir: dir, Prompt: prompt, Session: session, Attach: s.attachDir("video-" + id)}, emit)
	vs.mu.Lock()
	if c := vs.chats[id]; c != nil {
		c.run = nil
		if res.Session != "" {
			c.session, c.cli = res.Session, ch.CLI
		}
	}
	vs.mu.Unlock()
	state := "done"
	switch {
	case errors.Is(err, context.Canceled):
		state = "cancelled"
	case errors.Is(err, context.DeadlineExceeded):
		state = "error"
		err = errors.New("the request took too long and was stopped")
	case errors.As(err, new(*agent.LimitError)):
		var le *agent.LimitError
		errors.As(err, &le)
		state = "limit"
		emit(s.limitMessage(le))
	case err != nil:
		state = "error"
	}
	if err != nil && state == "error" {
		emit(agent.Message{Kind: "error", Text: err.Error(), At: time.Now().UTC()})
	} else if state == "done" {
		text := strings.TrimSpace(res.Text)
		if res.Shown {
			text = ""
		}
		emit(agent.Message{Kind: "done", Text: text, At: time.Now().UTC()})
	}
	s.Hub.Publish(events.Event{Type: "video.run", Data: map[string]any{"id": id, "state": state, "run": rn.view()}})
}

func (s *Server) cancelVideo(w http.ResponseWriter, r *http.Request) {
	vs := s.videos(w)
	if vs == nil {
		return
	}
	vs.mu.Lock()
	if c := vs.chats[r.PathValue("id")]; c != nil && c.run != nil {
		c.run.cancel()
	}
	vs.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

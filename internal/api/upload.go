package api

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/saltbe-dev/vicent/internal/events"
	"github.com/saltbe-dev/vicent/internal/presets"
	"github.com/saltbe-dev/vicent/internal/video"
)

// Inside Brine Vicent runs in a container that does not see the person's
// files: a video comes in through the browser, and an export goes out
// through it.

// MaxVideoUpload is the largest video the browser may send.
var MaxVideoUpload int64 = 4 << 30

func tooBig(limit int64) error {
	if limit >= 1<<30 {
		return fmt.Errorf("the video is too big to send (at most %d GB)", limit>>30)
	}
	return fmt.Errorf("the video is too big to send (at most %d MB)", limit>>20)
}

// uploadVideo keeps the video in the request's body (named by ?name=) in
// Vicent's own folder and adds it. Stopping the request (Cancel in the UI)
// leaves nothing behind.
func (s *Server) uploadVideo(w http.ResponseWriter, r *http.Request) {
	vs := s.videos(w)
	if vs == nil {
		return
	}
	if s.Media == "" {
		writeErr(w, http.StatusNotFound, errors.New("videos are sent through the browser only when Vicent runs inside Brine: here, add the video from its folder"))
		return
	}
	if vs.Store.FF == nil {
		videoErr(w, video.ErrNoFFmpeg)
		return
	}
	name := cleanUploadName(r.URL.Query().Get("name"))
	if !video.IsVideo(name) {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("not a video Vicent opens (%s)", strings.Join(video.Exts, ", ")))
		return
	}
	if r.ContentLength > MaxVideoUpload {
		writeErr(w, http.StatusRequestEntityTooLarge, tooBig(MaxVideoUpload))
		return
	}
	dir := filepath.Join(s.Media, "videos")
	if _, err := s.allowedDir(dir); err != nil {
		folderErr(w, err)
		return
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		writeErr(w, http.StatusInternalServerError, errors.New("Vicent could not make the folder for videos"))
		return
	}
	tmp, err := os.CreateTemp(dir, ".sending-*")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, errors.New("Vicent could not keep the video: is the disk full?"))
		return
	}
	keep := false
	defer func() {
		tmp.Close()
		if !keep {
			os.Remove(tmp.Name())
		}
	}()
	n, err := io.Copy(tmp, http.MaxBytesReader(w, r.Body, MaxVideoUpload))
	if err != nil {
		var mb *http.MaxBytesError
		if errors.As(err, &mb) {
			writeErr(w, http.StatusRequestEntityTooLarge, tooBig(MaxVideoUpload))
			return
		}
		// The browser stopped sending (Cancel, or the connection dropped).
		writeErr(w, http.StatusBadRequest, errors.New("the video did not arrive whole: send it again"))
		return
	}
	if n == 0 {
		writeErr(w, http.StatusBadRequest, errors.New("the file is empty"))
		return
	}
	if err := tmp.Close(); err != nil {
		writeErr(w, http.StatusInternalServerError, errors.New("Vicent could not keep the video: is the disk full?"))
		return
	}
	final, err := moveNew(tmp.Name(), dir, name)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, errors.New("Vicent could not keep the video"))
		return
	}
	keep = true
	v, err := vs.Store.Add(r.Context(), final)
	if err != nil {
		os.Remove(final)
		videoErr(w, err)
		return
	}
	s.Hub.Publish(events.Event{Type: "video", Data: v})
	writeJSON(w, http.StatusAccepted, v)
}

// downloadBatch sends the photos a batch wrote, as one .zip, to keep on the
// person's own device. A photo changed since it was written is left out: it
// is not the batch's any more.
func (s *Server) downloadBatch(w http.ResponseWriter, r *http.Request) {
	im := s.images(w)
	if im == nil {
		return
	}
	im.mu.Lock()
	b := im.batch(r.PathValue("id"))
	var files []presets.Written
	if b != nil && !b.Running && b.Undone == nil {
		files = append(files, b.Files...)
	}
	im.mu.Unlock()
	var paths []string
	for _, f := range files {
		real, err := s.allowedDir(f.Path)
		if err != nil || !f.Unchanged() {
			continue
		}
		paths = append(paths, real)
	}
	if len(paths) == 0 {
		writeErr(w, http.StatusNotFound, errors.New("these photos are not there any more: export them again"))
		return
	}
	h := w.Header()
	h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": "Vicent photos.zip"}))
	h.Set("Content-Type", "application/zip")
	h.Set("Cache-Control", "no-store")
	zw := zip.NewWriter(w)
	defer zw.Close()
	for _, p := range paths {
		f, err := os.Open(p)
		if err != nil {
			continue
		}
		// JPEGs do not get smaller: stored as they are.
		if out, err := zw.CreateHeader(&zip.FileHeader{Name: filepath.Base(p), Method: zip.Store, Modified: time.Now()}); err == nil {
			_, err = io.Copy(out, f)
			if err != nil {
				f.Close()
				return
			}
		}
		f.Close()
	}
}

// uploaded is whether path is a video the browser sent (Vicent's own copy,
// not a file of the person's).
func (s *Server) uploaded(path string) bool {
	if s.Media == "" {
		return false
	}
	return filepath.Dir(path) == filepath.Join(s.Media, "videos")
}

// cleanUploadName is a file's own name, without any folder.
func cleanUploadName(name string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	name = filepath.Base(filepath.Clean("/" + name))
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || strings.ContainsRune(`<>:"|?*`, r) {
			return -1
		}
		return r
	}, name)
	name = strings.TrimLeft(strings.TrimSpace(name), ".")
	if len(name) > 120 {
		ext := filepath.Ext(name)
		name = name[:120-len(ext)] + ext
	}
	return name
}

// moveNew gives the file at from the name in dir, or "name (2)" and so on:
// it never replaces a file.
func moveNew(from, dir, name string) (string, error) {
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for n := 1; n < 1000; n++ {
		to := filepath.Join(dir, name)
		if n > 1 {
			to = filepath.Join(dir, fmt.Sprintf("%s (%d)%s", stem, n, ext))
		}
		// Link fails when the name is taken, so two uploads cannot take one name.
		if err := os.Link(from, to); err == nil {
			os.Remove(from)
			return to, nil
		} else if !errors.Is(err, os.ErrExist) {
			return "", err
		}
	}
	return "", errors.New("too many files with this name")
}

// downloadVideoExport sends an exported video to the browser, to keep on
// the person's own device.
func (s *Server) downloadVideoExport(w http.ResponseWriter, r *http.Request) {
	vs := s.videos(w)
	if vs == nil {
		return
	}
	vs.mu.Lock()
	x := vs.export(r.PathValue("eid"))
	var path string
	if x != nil && x.File != nil && !x.Running && x.Undone == nil {
		path = x.File.Path
	}
	vs.mu.Unlock()
	if path == "" {
		writeErr(w, http.StatusNotFound, errors.New("this export is not there any more: export the video again"))
		return
	}
	real, err := s.allowedDir(path)
	if err != nil {
		folderErr(w, err)
		return
	}
	f, err := os.Open(real)
	if err != nil {
		writeErr(w, http.StatusNotFound, errors.New("this export is not there any more: export the video again"))
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.IsDir() {
		writeErr(w, http.StatusNotFound, errors.New("this export is not there any more: export the video again"))
		return
	}
	h := w.Header()
	h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": filepath.Base(real)}))
	h.Set("Content-Type", "video/mp4")
	h.Set("Cache-Control", "no-store")
	http.ServeContent(w, r, "", st.ModTime(), f)
}

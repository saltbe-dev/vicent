package api

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	pdfapi "github.com/pdfcpu/pdfcpu/pkg/api"

	"github.com/saltbe-dev/vicent/internal/pptx"
	"github.com/saltbe-dev/vicent/internal/project"
	"github.com/saltbe-dev/vicent/internal/shot"
	"github.com/saltbe-dev/vicent/internal/video"
)

func init() {
	// pdfcpu would write its settings to the user's config folder.
	pdfapi.DisableConfigDir()
}

// MaxExport is how many frames one export renders.
const MaxExport = 40

// export renders frames to a file the browser downloads: PNG (one frame,
// or a zip), an MP4 or GIF of the frame playing (or a zip), one PDF (a page per frame, text kept as text) or a PowerPoint
// deck (a slide per frame, its text as editable text boxes; or, for
// pptx-images, each slide just the frame's picture, exact everywhere).
func (s *Server) export(w http.ResponseWriter, r *http.Request) {
	p, err := s.project(r.PathValue("id"))
	if err != nil {
		s.fail(w, err)
		return
	}
	q := r.URL.Query()
	format := q.Get("format")
	moving := format == "mp4" || format == "gif"
	if format != "png" && format != "pdf" && format != "pptx" && format != "pptx-images" && !moving {
		writeErr(w, http.StatusBadRequest, errors.New("format must be png, pdf, pptx, pptx-images, mp4 or gif"))
		return
	}
	scale := 1.0
	if q.Get("scale") == "2" && format != "gif" {
		scale = 2
	}
	seconds := 5.0
	if v := q.Get("seconds"); v != "" {
		n, err := strconv.ParseFloat(v, 64)
		if err != nil || n < 1 || n > shot.MaxRecord {
			writeErr(w, http.StatusBadRequest, fmt.Errorf("seconds must be 1 to %d", shot.MaxRecord))
			return
		}
		seconds = n
	}
	var ff *video.FFmpeg
	if moving {
		if s.Videos != nil {
			ff = s.Videos.Store.FF
		}
		if ff == nil {
			s.fail(w, video.ErrNoFFmpeg)
			return
		}
	}
	if s.Shooter == nil {
		s.fail(w, shot.ErrNoBrowser)
		return
	}
	cfg, err := project.Load(p.Dir)
	if err != nil {
		s.fail(w, err)
		return
	}
	frames, err := pickFrames(cfg, q.Get("frames"))
	if err != nil {
		s.fail(w, err)
		return
	}
	if len(frames) == 0 {
		writeErr(w, http.StatusBadRequest, errors.New("there are no frames to export"))
		return
	}
	if moving && len(frames) > MaxClips {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("too many frames for a video at once: at most %d", MaxClips))
		return
	}
	if len(frames) > MaxExport {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("too many frames at once: at most %d", MaxExport))
		return
	}
	l, err := s.open(p)
	if err != nil {
		s.fail(w, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Minute)
	defer cancel()
	if err := waitRunning(ctx, l.dev); err != nil {
		s.fail(w, err)
		return
	}
	se, err := s.Shooter.Open(ctx, l.preview.Origin())
	if err != nil {
		s.fail(w, err)
		return
	}
	defer se.Close()
	sf := func(f project.Frame) shot.Frame {
		return shot.Frame{ID: f.ID, Path: f.Path, Width: f.Width, Height: f.Height}
	}
	name := fileName(cfg.Name, frames)
	var body bytes.Buffer
	var ctype string
	switch format {
	case "png":
		if len(frames) == 1 {
			b, err := se.PNG(sf(frames[0]), scale)
			if err != nil {
				s.fail(w, err)
				return
			}
			body.Write(b)
			ctype, name = "image/png", name+".png"
			break
		}
		z := zip.NewWriter(&body)
		for i, f := range frames {
			b, err := se.PNG(sf(f), scale)
			if err != nil {
				s.fail(w, fmt.Errorf("frame %s: %w", f.ID, err))
				return
			}
			fw, err := z.CreateHeader(&zip.FileHeader{Name: fmt.Sprintf("%02d-%s.png", i+1, f.ID), Method: zip.Store, Modified: time.Now()})
			if err == nil {
				_, err = fw.Write(b)
			}
			if err != nil {
				s.fail(w, err)
				return
			}
		}
		if err := z.Close(); err != nil {
			s.fail(w, err)
			return
		}
		ctype, name = "application/zip", name+"-png.zip"
	case "pdf":
		var pages []io.ReadSeeker
		for _, f := range frames {
			b, err := se.PDF(sf(f))
			if err != nil {
				s.fail(w, fmt.Errorf("frame %s: %w", f.ID, err))
				return
			}
			pages = append(pages, bytes.NewReader(b))
		}
		if len(pages) == 1 {
			io.Copy(&body, pages[0])
		} else if err := pdfapi.MergeRaw(ctx, pages, &body, false, nil); err != nil {
			s.fail(w, fmt.Errorf("joining the pages: %w", err))
			return
		}
		ctype, name = "application/pdf", name+".pdf"
	case "mp4", "gif":
		clips := make([][]byte, 0, len(frames))
		for _, f := range frames {
			b, err := s.clip(ctx, se, ff, sf(f), scale, seconds, format == "gif")
			if err != nil {
				s.fail(w, fmt.Errorf("frame %s: %w", f.ID, err))
				return
			}
			clips = append(clips, b)
		}
		ctype = "video/mp4"
		if format == "gif" {
			ctype = "image/gif"
		}
		if len(clips) == 1 {
			body.Write(clips[0])
			name += "." + format
			break
		}
		z := zip.NewWriter(&body)
		for i, f := range frames {
			fw, err := z.CreateHeader(&zip.FileHeader{Name: fmt.Sprintf("%02d-%s.%s", i+1, f.ID, format), Method: zip.Store, Modified: time.Now()})
			if err == nil {
				_, err = fw.Write(clips[i])
			}
			if err != nil {
				s.fail(w, err)
				return
			}
		}
		if err := z.Close(); err != nil {
			s.fail(w, err)
			return
		}
		ctype, name = "application/zip", name+"-"+format+".zip"
	case "pptx-images":
		// Exact slides: each the frame's picture, nothing to edit.
		var slides []pptx.Slide
		for _, f := range frames {
			pic, err := se.PNG(sf(f), 2)
			if err != nil {
				s.fail(w, fmt.Errorf("frame %s: %w", f.ID, err))
				return
			}
			slides = append(slides, pptx.Slide{PNG: pic, Width: f.Width, Height: f.Height})
		}
		if err := pptx.Write(&body, cfg.Name, slides, time.Now()); err != nil {
			s.fail(w, err)
			return
		}
		ctype, name = "application/vnd.openxmlformats-officedocument.presentationml.presentation", name+"-slides.pptx"
	case "pptx":
		var slides []pptx.Slide
		for _, f := range frames {
			pic, texts, err := se.Slide(sf(f), 2)
			if err != nil {
				s.fail(w, fmt.Errorf("frame %s: %w", f.ID, err))
				return
			}
			sl := pptx.Slide{PNG: pic, Width: f.Width, Height: f.Height}
			for _, t := range texts {
				line := pptx.Text{X: t.X, Y: t.Y, W: t.W, H: t.H, Baseline: t.Baseline, Align: t.Align}
				for _, r := range t.Runs {
					line.Runs = append(line.Runs, pptx.Run{Text: r.Text, Size: r.Size, Color: r.Color, Alpha: r.Alpha, Bold: r.Bold, Italic: r.Italic,
						Underline: r.Underline, Strike: r.Strike, Font: r.Font, Width: r.Width, Safe: r.Safe})
				}
				sl.Texts = append(sl.Texts, line)
			}
			slides = append(slides, sl)
		}
		if err := pptx.Write(&body, cfg.Name, slides, time.Now()); err != nil {
			s.fail(w, err)
			return
		}
		ctype, name = "application/vnd.openxmlformats-officedocument.presentationml.presentation", name+".pptx"
	}
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Content-Length", fmt.Sprint(body.Len()))
	w.Header().Set("Cache-Control", "no-store")
	w.Write(body.Bytes())
}

// MaxClips is how many frames one video export records.
const MaxClips = 8

// clip records a frame for seconds and returns the MP4 or GIF: 30
// pictures a second for a video, 15 for a GIF (lighter, and enough for
// one), in a folder of its own that is removed after.
func (s *Server) clip(ctx context.Context, se *shot.Session, ff *video.FFmpeg, f shot.Frame, scale, seconds float64, gif bool) ([]byte, error) {
	tmp := filepath.Join(s.Data, "tmp")
	if err := os.MkdirAll(tmp, 0o700); err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp(tmp, "clip-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	fps := 30
	if gif {
		fps = 15
	}
	if _, err := se.Record(f, scale, seconds, fps, dir, nil); err != nil {
		return nil, err
	}
	out := filepath.Join(dir, "clip.mp4")
	if gif {
		out = filepath.Join(dir, "clip.gif")
	}
	w, h := int(float64(f.Width)*scale), int(float64(f.Height)*scale)
	if err := ff.Clip(ctx, dir, fps, w, h, gif, out); err != nil {
		return nil, err
	}
	return os.ReadFile(out)
}

// pickFrames is the frames a list of ids names (all when empty), in the
// list's order.
func pickFrames(cfg *project.Config, list string) ([]project.Frame, error) {
	list = strings.TrimSpace(list)
	if list == "" {
		return cfg.Frames, nil
	}
	var out []project.Frame
	for _, id := range strings.Split(list, ",") {
		i := cfg.Find(strings.TrimSpace(id))
		if i < 0 {
			return nil, project.ErrNoFrame
		}
		out = append(out, cfg.Frames[i])
	}
	return out, nil
}

var notName = regexp.MustCompile(`[^A-Za-z0-9]+`)

// fileName is a plain ASCII name for the download.
func fileName(project string, frames []project.Frame) string {
	n := strings.Trim(notName.ReplaceAllString(project, "-"), "-")
	if n == "" {
		n = "vicent"
	}
	if len(frames) == 1 {
		n += "-" + frames[0].ID
	}
	return strings.ToLower(n)
}

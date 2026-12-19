package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/saltbe-dev/vicent/internal/devserver"
	"github.com/saltbe-dev/vicent/internal/project"
	"github.com/saltbe-dev/vicent/internal/shot"
)

// MaxShots is how many frames one call renders.
const MaxShots = 12

type shotView struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	PNG    []byte `json:"png"` // base64 in JSON
}

// shots renders frames of a project (?frames=a,b; all by default) from its
// own preview, at their sizes. Only frames on the canvas can be named, and
// only the project's preview is opened.
func (s *Server) shots(w http.ResponseWriter, r *http.Request) {
	p, err := s.project(r.PathValue("id"))
	if err != nil {
		s.fail(w, err)
		return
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
	var frames []project.Frame
	if q := strings.TrimSpace(r.URL.Query().Get("frames")); q != "" {
		for _, id := range strings.Split(q, ",") {
			i := cfg.Find(strings.TrimSpace(id))
			if i < 0 {
				s.fail(w, project.ErrNoFrame)
				return
			}
			frames = append(frames, cfg.Frames[i])
		}
	} else {
		frames = cfg.Frames
	}
	if len(frames) == 0 {
		writeJSON(w, http.StatusOK, map[string]any{"shots": []shotView{}})
		return
	}
	if len(frames) > MaxShots {
		s.fail(w, errors.New("too many frames at once: name at most 12"))
		return
	}
	l, err := s.open(p)
	if err != nil {
		s.fail(w, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Minute)
	defer cancel()
	if err := waitRunning(ctx, l.dev); err != nil {
		s.fail(w, err)
		return
	}
	list := make([]shot.Frame, len(frames))
	for i, f := range frames {
		list[i] = shot.Frame{ID: f.ID, Path: f.Path, Width: f.Width, Height: f.Height}
	}
	got, err := s.Shooter.Shoot(ctx, l.preview.Origin(), list)
	if err != nil {
		s.fail(w, err)
		return
	}
	out := make([]shotView, len(got))
	for i, g := range got {
		f := frames[i]
		out[i] = shotView{ID: f.ID, Name: f.Name, Width: f.Width, Height: f.Height, PNG: g.PNG}
	}
	writeJSON(w, http.StatusOK, map[string]any{"shots": out})
}

// waitRunning waits for the dev server to answer.
func waitRunning(ctx context.Context, d *devserver.Server) error {
	for {
		st := d.Status()
		switch st.State {
		case devserver.StateRunning:
			return nil
		case devserver.StateFailed:
			return errors.New("the project's dev server failed: " + st.Error)
		}
		select {
		case <-ctx.Done():
			return errors.New("the project's dev server did not start in time")
		case <-time.After(200 * time.Millisecond):
		}
	}
}

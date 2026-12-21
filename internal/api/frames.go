package api

import (
	"context"
	"errors"
	"github.com/saltbe-dev/vicent/internal/webapp"
	"net/http"
	"sync"

	"github.com/saltbe-dev/vicent/internal/events"
	"github.com/saltbe-dev/vicent/internal/gitx"
	"github.com/saltbe-dev/vicent/internal/project"
	"github.com/saltbe-dev/vicent/internal/state"
)

var errBusy = errors.New("the agent is working on this project: wait for it, or stop it")

// gitLocks: one git operation (or frame change) at a time per project.
var gitLocks sync.Map

func lockProject(id string) func() {
	m, _ := gitLocks.LoadOrStore(id, &sync.Mutex{})
	mu := m.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

// gitOK refuses git in a project whose .git changed behind Vicent's back.
func gitOK(p state.Project) error {
	if p.Guard == "" {
		return nil
	}
	return gitx.Guard(p.Guard).Check(p.Repo())
}

// commit records a change made outside an agent run.
func (s *Server) commit(ctx context.Context, p state.Project, subject string) (string, error) {
	if err := gitOK(p); err != nil {
		return "", err
	}
	c, err := gitx.Commit(ctx, p.Repo(), subject, "")
	if err == nil && c != "" {
		s.Hub.Publish(events.Event{Type: "history", Project: p.ID})
	}
	return c, err
}

// running reports whether an agent run is on for the project.
func (s *Server) running(id string) bool {
	l := s.liveOf(id)
	if l == nil {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.run != nil
}

func (s *Server) listFrames(w http.ResponseWriter, r *http.Request) {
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
	writeJSON(w, http.StatusOK, map[string]any{"frames": cfg.Frames, "presets": project.Presets})
}

type frameInput struct {
	ID     *string `json:"id"`
	Name   *string `json:"name"`
	Preset *string `json:"preset"`
	Width  *int    `json:"width"`
	Height *int    `json:"height"`
	Path   *string `json:"path"`
	X      *int    `json:"x"`
	Y      *int    `json:"y"`
}

func (in frameInput) apply(f *project.Frame) error {
	if in.Name != nil {
		f.Name = *in.Name
	}
	if in.Preset != nil && *in.Preset != "" {
		pr, ok := project.PresetByID(*in.Preset)
		if !ok {
			return errors.New("unknown preset " + *in.Preset)
		}
		f.Width, f.Height = pr.Width, pr.Height
	}
	if in.Width != nil {
		f.Width = *in.Width
	}
	if in.Height != nil {
		f.Height = *in.Height
	}
	if in.Path != nil {
		f.Path = *in.Path
	}
	if in.X != nil {
		f.X = *in.X
	}
	if in.Y != nil {
		f.Y = *in.Y
	}
	return nil
}

// byAgent: a change the agent makes in its run, recorded with the run's
// own commit. Any other is committed at once, and waits for a run to end.
func byAgent(r *http.Request) bool { return r.URL.Query().Get("by") == "agent" }

// frameChange loads vicent.json, applies change, saves and commits.
func (s *Server) frameChange(w http.ResponseWriter, r *http.Request, subject func(cfg *project.Config) (string, error)) {
	p, err := s.project(r.PathValue("id"))
	if err != nil {
		s.fail(w, err)
		return
	}
	agentRun := byAgent(r)
	if !agentRun && s.running(p.ID) {
		s.fail(w, errBusy)
		return
	}
	unlock := lockProject(p.ID)
	defer unlock()
	cfg, err := project.Load(p.Dir)
	if err != nil {
		s.fail(w, err)
		return
	}
	msg, err := subject(cfg)
	if err != nil {
		s.fail(w, err)
		return
	}
	if !agentRun {
		if _, err := s.commit(r.Context(), p, msg); err != nil {
			s.fail(w, err)
			return
		}
	}
	s.publishFrames(p.ID, p.Dir)
	writeJSON(w, http.StatusOK, map[string]any{"frames": cfg.Frames})
}

func (s *Server) addFrame(w http.ResponseWriter, r *http.Request) {
	var in frameInput
	if err := readJSON(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	s.frameChange(w, r, func(cfg *project.Config) (string, error) {
		var f project.Frame
		if in.ID != nil {
			f.ID = *in.ID
		}
		pr, _ := project.PresetByID("phone")
		f.Width, f.Height = pr.Width, pr.Height
		if err := in.apply(&f); err != nil {
			return "", err
		}
		if f.Name == "" {
			f.Name = f.ID
		}
		dir := s.mustDir(r)
		if _, err := project.AddFrame(dir, cfg, f); err != nil {
			return "", err
		}
		return "Add frame “" + f.Name + "”", nil
	})
}

func (s *Server) mustDir(r *http.Request) string {
	p, _ := s.Store.Project(r.PathValue("id"))
	return p.Dir
}

func (s *Server) updateFrame(w http.ResponseWriter, r *http.Request) {
	var in frameInput
	if err := readJSON(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	s.frameChange(w, r, func(cfg *project.Config) (string, error) {
		i := cfg.Find(r.PathValue("fid"))
		if i < 0 {
			return "", project.ErrNoFrame
		}
		f := cfg.Frames[i]
		if err := in.apply(&f); err != nil {
			return "", err
		}
		if err := project.ValidateFrame(f); err != nil {
			return "", err
		}
		msg := "Change frame “" + f.Name + "”"
		if in.X != nil || in.Y != nil {
			if in.Name == nil && in.Width == nil && in.Height == nil && in.Path == nil && in.Preset == nil {
				msg = "Move frame “" + f.Name + "”"
			}
		}
		cfg.Frames[i] = f
		return msg, project.Save(s.mustDir(r), cfg)
	})
}

func (s *Server) removeFrame(w http.ResponseWriter, r *http.Request) {
	s.frameChange(w, r, func(cfg *project.Config) (string, error) {
		i := cfg.Find(r.PathValue("fid"))
		if i < 0 {
			return "", project.ErrNoFrame
		}
		name := cfg.Frames[i].Name
		cfg.Frames = append(cfg.Frames[:i], cfg.Frames[i+1:]...)
		return "Remove frame “" + name + "”", project.Save(s.mustDir(r), cfg)
	})
}

// appRoutes: GET /api/projects/{id}/routes, the pages the app's code
// names, for "+ Frame" in an app that came from a session.
func (s *Server) appRoutes(w http.ResponseWriter, r *http.Request) {
	p, err := s.project(r.PathValue("id"))
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"routes": webapp.Routes(p.Dir)})
}

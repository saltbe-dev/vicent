package api

import (
	"errors"
	"net/http"

	"github.com/saltbe-dev/vicent/internal/events"
	"github.com/saltbe-dev/vicent/internal/project"
	"github.com/saltbe-dev/vicent/internal/tokens"
)

func (s *Server) listTokens(w http.ResponseWriter, r *http.Request) {
	p, err := s.project(r.PathValue("id"))
	if err != nil {
		s.fail(w, err)
		return
	}
	list, err := tokens.Load(p.Dir)
	if err != nil {
		s.fail(w, err)
		return
	}
	if list == nil {
		list = []tokens.Token{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"tokens": list})
}

// setToken changes one token's value: a direct edit, without the agent,
// committed as its own change (by the agent: part of its run's commit).
func (s *Server) setToken(w http.ResponseWriter, r *http.Request) {
	p, err := s.project(r.PathValue("id"))
	if err != nil {
		s.fail(w, err)
		return
	}
	var in struct {
		Path  string `json:"path"`
		Value string `json:"value"`
	}
	if err := readJSON(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	agentRun := byAgent(r)
	if !agentRun && s.running(p.ID) {
		s.fail(w, errBusy)
		return
	}
	if !agentRun {
		if err := gitOK(p); err != nil {
			s.fail(w, err)
			return
		}
	}
	unlock := lockProject(p.ID)
	defer unlock()
	t, err := tokens.Set(p.Dir, in.Path, in.Value)
	if errors.Is(err, tokens.ErrNoToken) {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if !agentRun {
		if _, err := s.commit(r.Context(), p, "Set token "+t.Path+" to "+t.Value); err != nil {
			s.fail(w, err)
			return
		}
	}
	s.publishTokens(p.ID, p.Dir)
	writeJSON(w, http.StatusOK, t)
}

func (s *Server) publishTokens(id, dir string) {
	list, err := tokens.Load(dir)
	if err != nil {
		s.Hub.Publish(events.Event{Type: "config-error", Project: id, Data: err.Error()})
		return
	}
	if list == nil {
		list = []tokens.Token{}
	}
	s.Hub.Publish(events.Event{Type: "tokens", Project: id, Data: list})
}

// listComponents lists the project's shared components and the frames
// that use each.
func (s *Server) listComponents(w http.ResponseWriter, r *http.Request) {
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
	list, err := project.Components(p.Dir, cfg)
	if err != nil {
		s.fail(w, err)
		return
	}
	if list == nil {
		list = []project.Component{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"components": list})
}

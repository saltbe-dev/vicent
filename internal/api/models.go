package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/saltbe-dev/vicent/internal/agent"
	"github.com/saltbe-dev/vicent/internal/events"
	"github.com/saltbe-dev/vicent/internal/gitx"
	"github.com/saltbe-dev/vicent/internal/project"
	"github.com/saltbe-dev/vicent/internal/state"
)

// Which AI works: the CLIs Vicent can start (agent/clis.go), the one the
// person chose for each project (and the last one they chose, for new
// projects, photos and videos), and what happens when one reaches the
// limit of its plan: the chat says so and offers to go on with another
// connected one, which takes the conversation over. Never by itself.

func (s *Server) clis() *agent.CLIs {
	s.CLIs.SetEmbedded(s.Embed != nil)
	return s.CLIs
}

func toAgent(c *state.Choice) agent.Choice {
	if c == nil || c.CLI == "" {
		return agent.Default
	}
	return agent.Choice{CLI: c.CLI, Model: c.Model}
}

// choiceOf is the project's choice ("" for photos and videos: the last).
func (s *Server) choiceOf(id string) agent.Choice {
	if id != "" {
		if p, err := s.Store.Project(id); err == nil && p.Model != nil {
			return toAgent(p.Model)
		}
	}
	return toAgent(s.Store.LastModel())
}

// modelName is a choice as the person reads it.
func (s *Server) modelName(c agent.Choice) string { return agent.ModelName(c, s.clis().List()) }

// cheap is the model of the same CLI that the small runs use.
func (s *Server) cheap(c agent.Choice) agent.Choice { return agent.Cheap(c, s.clis().List()) }

// getModels: GET /api/models?project=ID → the CLIs and the choice.
func (s *Server) getModels(w http.ResponseWriter, r *http.Request) {
	ch := s.choiceOf(r.URL.Query().Get("project"))
	writeJSON(w, http.StatusOK, map[string]any{
		"clis":     s.clis().List(),
		"choice":   ch,
		"name":     s.modelName(ch),
		"embedded": s.Embed != nil,
	})
}

// setModel: PUT /api/models {project?, cli, model}. It counts from the next
// request.
func (s *Server) setModel(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Project string `json:"project"`
		CLI     string `json:"cli"`
		Model   string `json:"model"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	ch := agent.Choice{CLI: agent.CLIID(in.CLI), Model: in.Model}
	if !s.clis().Valid(ch) {
		writeErr(w, http.StatusBadRequest, errors.New("that model is not one Vicent knows"))
		return
	}
	if in.Project != "" {
		if _, err := s.Store.Project(in.Project); err != nil {
			s.fail(w, err)
			return
		}
	}
	if err := s.Store.SetModel(in.Project, state.Choice{CLI: ch.CLI, Model: ch.Model}); err != nil {
		s.fail(w, err)
		return
	}
	s.Hub.Publish(events.Event{Type: "models", Project: in.Project})
	s.sheetsNow()
	writeJSON(w, http.StatusOK, map[string]any{"choice": ch, "name": s.modelName(ch)})
}

// bridgeCLIs: PUT /api/brine/clis {clis:[{id, name, connected, limited,
// resets_at, models:[{id, name, cheap}]}]}, from Brine at start and on
// every change.
func (s *Server) bridgeCLIs(w http.ResponseWriter, r *http.Request) {
	var in struct {
		CLIs []agent.CLI `json:"clis"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if len(in.CLIs) > 16 {
		writeErr(w, http.StatusBadRequest, errors.New("too many CLIs"))
		return
	}
	for _, c := range in.CLIs {
		if len(c.Models) > 40 {
			writeErr(w, http.StatusBadRequest, errors.New("too many models"))
			return
		}
	}
	s.clis().SetBrine(in.CLIs)
	s.Hub.Publish(events.Event{Type: "models"})
	s.sheetsNow()
	writeJSON(w, http.StatusOK, map[string]any{"clis": s.clis().List()})
}

// limitData is what the page gets with a "limit" message's run event.
func limitData(le *agent.LimitError) map[string]any {
	out := map[string]any{"cli": le.Choice.CLI, "model": le.Choice.Model}
	if !le.Resets.IsZero() {
		out["resets"] = le.Resets
	}
	return out
}

// limitMessage is the chat's message for a limit.
func (s *Server) limitMessage(le *agent.LimitError) agent.Message {
	m := agent.Message{Kind: "limit", Model: s.modelName(le.Choice), At: time.Now().UTC()}
	m.Text = s.modelName(le.Choice) + " reached the limit of its plan."
	if !le.Resets.IsZero() {
		t := le.Resets
		m.Resets = &t
	}
	s.clis().Limited(le.Choice.CLI, le.Resets)
	return m
}

// handover is what a model that takes a conversation over is told first:
// what was said, and where the project is now.
func handover(chat []agent.Message, p state.Project) string {
	var b strings.Builder
	b.WriteString("<handover>\nThis project's conversation was with another AI model, which stopped at the limit of its plan. You take it over. What was said, most recent last:\n")
	var lines []string
	for _, m := range chat {
		who := ""
		switch m.Kind {
		case "user":
			who = "Person"
		case "text", "done":
			who = "Agent"
		case "tool":
			who = "Agent did"
		}
		if who == "" || strings.TrimSpace(m.Text) == "" {
			continue
		}
		t := strings.TrimSpace(m.Text)
		if len(t) > 600 {
			t = t[:600] + "…"
		}
		lines = append(lines, who+": "+t)
	}
	// The end of it, at most about 6000 characters.
	n, from := 0, len(lines)
	for from > 0 && n+len(lines[from-1]) < 6000 {
		from--
		n += len(lines[from])
	}
	b.WriteString(strings.Join(lines[from:], "\n"))
	b.WriteString("\n\nWhere the project is now:\n")
	if cfg, err := project.Load(p.Dir); err == nil {
		for _, f := range cfg.Frames {
			fmt.Fprintf(&b, "- frame %q (%s), %d×%d\n", f.Name, f.ID, f.Width, f.Height)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if log, err := gitx.Log(ctx, p.Repo(), 5); err == nil {
		for _, e := range log {
			fmt.Fprintf(&b, "- change: %s\n", e.Subject)
		}
	}
	b.WriteString("The files may hold part of the work of the request below, done before the stop: look before redoing it.\n</handover>\n\nFinish this request:\n")
	return b.String()
}

// limited is the request a limit stopped, kept to go on with another model.
type limited struct {
	prompt, title, shown string
	figma                bool
}

// continueWith: POST /api/projects/{id}/continue {cli, model}: the request
// the limit stopped, finished by another model, which takes the
// conversation over.
func (s *Server) continueWith(w http.ResponseWriter, r *http.Request) {
	p, err := s.project(r.PathValue("id"))
	if err != nil {
		s.fail(w, err)
		return
	}
	var in struct {
		CLI   string `json:"cli"`
		Model string `json:"model"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	ch := agent.Choice{CLI: agent.CLIID(in.CLI), Model: in.Model}
	cli, ok := s.clis().Get(ch.CLI)
	if !ok || !s.clis().Valid(ch) || !cli.Connected || cli.Limited {
		writeErr(w, http.StatusBadRequest, errors.New("that model cannot take over now"))
		return
	}
	l, err := s.open(p)
	if err != nil {
		s.fail(w, err)
		return
	}
	l.mu.Lock()
	pend := l.limited
	l.mu.Unlock()
	if pend == nil {
		writeErr(w, http.StatusConflict, errors.New("there is no stopped request to go on with"))
		return
	}
	if err := s.Store.SetModel(p.ID, state.Choice{CLI: ch.CLI, Model: ch.Model}); err != nil {
		s.fail(w, err)
		return
	}
	s.Hub.Publish(events.Event{Type: "models", Project: p.ID})
	shown := "Continue with " + s.modelName(ch)
	s.start(w, p, pend.prompt, pend.title, shown, pend.figma)
}

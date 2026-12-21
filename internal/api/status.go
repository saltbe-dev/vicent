package api

import (
	"net/http"

	"github.com/saltbe-dev/vicent/internal/agent"
	"github.com/saltbe-dev/vicent/internal/shot"
)

// Need is something Vicent needs and does not have, in a person's words:
// what is missing, what stops working without it, and what to do.
type Need struct {
	ID   string `json:"id"` // "claude", "claude-sign-in", "ffmpeg", "browser"
	What string `json:"what"`
	Do   string `json:"do"`
}

// Needs lists what is missing where Vicent runs.
func (s *Server) Needs() []Need {
	out := []Need{}
	embedded := s.Embed != nil
	say := func(id, what, inBrine, alone string) {
		do := alone
		if embedded {
			do = inBrine
		}
		out = append(out, Need{ID: id, What: what, Do: do})
	}
	if s.Runner != nil {
		switch s.Runner.ClaudeState() {
		case agent.ClaudeMissing:
			say("claude", "Claude is not installed, so the agent cannot make changes.",
				"Install Vicent again from Brine.",
				"Install Claude Code and sign in, then start Vicent again.")
		case agent.ClaudeSignedOut:
			say("claude-sign-in", "Claude is not signed in, so the agent cannot make changes.",
				"Sign in to Claude in Brine, under Accounts.",
				"Run `claude` in a terminal and sign in.")
		}
	}
	if s.Videos == nil || s.Videos.Store.FF == nil {
		say("ffmpeg", "The video tool (ffmpeg) is missing, so videos cannot be added or exported.",
			"Install Vicent again from Brine.",
			"Install ffmpeg, then start Vicent again.")
	}
	if s.Shooter == nil || (s.Shooter.Browser == "" && shot.Find() == "") {
		say("browser", "No browser was found to take pictures of your frames, so designs cannot be exported as images, PDF or slides.",
			"Install Vicent again from Brine.",
			"Install Google Chrome or Chromium, then start Vicent again.")
	}
	return out
}

// status says how Vicent runs and what it lacks.
func (s *Server) status(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{"embedded": s.Embed != nil, "needs": s.Needs()}
	if s.Embed != nil {
		out["maxVideo"] = MaxVideoUpload
	}
	writeJSON(w, http.StatusOK, out)
}

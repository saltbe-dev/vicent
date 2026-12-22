package api

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/saltbe-dev/vicent/internal/agent"
	"github.com/saltbe-dev/vicent/internal/project"
	"github.com/saltbe-dev/vicent/internal/quick"
	"github.com/saltbe-dev/vicent/internal/tokens"
)

// quickOp is a small change asked for with a click on a selected element.
type quickOp struct {
	// Kind is "text" (new words), "color" (a color token) or "space" (a
	// step of padding or gap).
	Kind string `json:"kind"`
	Text string `json:"text,omitempty"`
	// On is "text" or "background" for a color, "padding" or "gap" for space.
	On    string `json:"on,omitempty"`
	Token string `json:"token,omitempty"` // color.primary
	Step  int    `json:"step,omitempty"`  // +1 or -1
}

type quickInput struct {
	Frame string      `json:"frame"`
	Pick  *agent.Pick `json:"pick"`
	Op    quickOp     `json:"op"`
}

// quickEdit makes a small change to the selected element. Where the source
// makes it certain what to write, Vicent writes it itself, at once, as its
// own step in the history ("how": "direct"); where it does not, the same
// change goes to the agent as a request ("how": "agent").
func (s *Server) quickEdit(w http.ResponseWriter, r *http.Request) {
	p, err := s.project(r.PathValue("id"))
	if err != nil {
		s.fail(w, err)
		return
	}
	var in quickInput
	if err := readJSON(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	if in.Pick == nil || in.Pick.Kind != "select" || len(in.Pick.More) > 0 {
		writeErr(w, http.StatusBadRequest, errors.New("select one element"))
		return
	}
	pk := *in.Pick
	if err := pk.Clean(); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	cfg, err := project.Load(p.Dir)
	if err != nil {
		s.fail(w, err)
		return
	}
	i := cfg.Find(in.Frame)
	if i < 0 {
		s.fail(w, project.ErrNoFrame)
		return
	}
	f := cfg.Frames[i]
	if s.running(p.ID) {
		s.fail(w, errBusy)
		return
	}
	if err := gitOK(p); err != nil {
		s.fail(w, err)
		return
	}

	var place *quick.Place
	if pl, ok := quick.ParsePlace(pk.El.Source(), pk.El.Tag); ok {
		place = &pl
	}
	// What the change is called, what to ask the agent when it cannot be
	// made here, and how to make it here.
	var title, request string
	var direct func() (string, error)
	classes := func(change func([]string) ([]string, error)) func() (string, error) {
		return func() (string, error) {
			if place == nil {
				return "", quick.ErrNotDirect
			}
			return quick.Classes(p.Repo(), *place, change)
		}
	}
	switch op := in.Op; op.Kind {
	case "text":
		to := strings.Join(strings.Fields(op.Text), " ")
		if to == "" || len(to) > 300 {
			writeErr(w, http.StatusBadRequest, errors.New("write the new text (at most 300 characters)"))
			return
		}
		from := pk.El.Words
		if from == "" {
			from = pk.El.Text
		}
		title = quick.Describe(from, to)
		request = fmt.Sprintf("Change its text to exactly: %q", to)
		direct = func() (string, error) {
			if pk.El.Words == "" {
				return "", quick.ErrNotDirect
			}
			return quick.Text(p.Repo(), place, pk.El.Words, to)
		}
	case "color":
		list, err := tokens.Load(p.Dir)
		if err != nil {
			s.fail(w, err)
			return
		}
		var names []string
		name := ""
		for _, t := range list {
			if n, ok := strings.CutPrefix(t.Var, "--color-"); ok {
				names = append(names, n)
				if t.Path == op.Token {
					name = n
				}
			}
		}
		if name == "" || op.On != "text" && op.On != "background" {
			writeErr(w, http.StatusBadRequest, errors.New("choose a color token"))
			return
		}
		class := map[string]string{"text": "text-", "background": "bg-"}[op.On] + name
		title = fmt.Sprintf("%s: %s color %s", pk.El.Name(), op.On, name)
		request = fmt.Sprintf("Set its %s color to the design token %s (the class %s). Use the token, not its value.", op.On, op.Token, class)
		direct = classes(func(c []string) ([]string, error) { return quick.SetColor(c, op.On, name, names) })
	case "space":
		if op.On != "padding" && op.On != "gap" || op.Step != 1 && op.Step != -1 {
			writeErr(w, http.StatusBadRequest, errors.New("choose more or less padding or gap"))
			return
		}
		more := map[int]string{1: "more", -1: "less"}[op.Step]
		title = fmt.Sprintf("%s: %s %s", pk.El.Name(), more, op.On)
		request = fmt.Sprintf("Give it a little %s %s: one step on the spacing scale.", more, op.On)
		direct = classes(func(c []string) ([]string, error) { return quick.StepSpace(c, op.On, op.Step, pk.El.Style[op.On]) })
	default:
		writeErr(w, http.StatusBadRequest, errors.New("unknown change"))
		return
	}
	title += " (" + f.Name + ")"

	unlock := lockProject(p.ID)
	_, err = direct()
	if err == nil {
		_, err = s.commit(r.Context(), p, title)
	}
	unlock()
	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, map[string]any{"how": "direct", "title": title})
	case errors.Is(err, quick.ErrNoChange):
		writeErr(w, http.StatusConflict, errors.New(map[string]string{
			"space": "There is no " + in.Op.On + " left to change.",
			"color": "It already has that color.",
		}[in.Op.Kind]))
	case errors.Is(err, quick.ErrNotDirect):
		// Not written plainly in one place: the agent finds where.
		prompt := agent.PickPrompt(pk, agent.FrameInfo{ID: f.ID, Name: f.Name, Width: f.Width, Height: f.Height}, request)
		s.start(w, p, s.inLanguage(p, prompt, "", r), title, title, false, map[string]any{"how": "agent"})
	default:
		s.fail(w, err)
	}
}

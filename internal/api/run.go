package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/saltbe-dev/vicent/internal/agent"
	"github.com/saltbe-dev/vicent/internal/events"
	"github.com/saltbe-dev/vicent/internal/gitx"
	"github.com/saltbe-dev/vicent/internal/project"
	"github.com/saltbe-dev/vicent/internal/state"
)

// run is an agent's run in progress.
type run struct {
	id      string
	title   string
	started time.Time
	cancel  context.CancelFunc
	// prep, when set, makes ready what was attached, in the run (its block
	// goes before the prompt).
	prep func() (string, error)
}

type runView struct {
	ID      string    `json:"id"`
	Title   string    `json:"title"`
	Started time.Time `json:"started"`
}

func (r *run) view() runView { return runView{ID: r.id, Title: r.title, Started: r.started} }

// RunTimeout bounds one request.
var RunTimeout = 20 * time.Minute

type askInput struct {
	Text  string      `json:"text"`
	Frame string      `json:"frame,omitempty"`
	Pick  *agent.Pick `json:"pick,omitempty"`
	// Files attached to the message (POST /api/attach/{project} first).
	Files []attachedFile `json:"files,omitempty"`
}

// ask starts the agent on a request: a pick in a frame and a note, or a
// message in the chat.
func (s *Server) ask(w http.ResponseWriter, r *http.Request) {
	p, err := s.project(r.PathValue("id"))
	if err != nil {
		s.fail(w, err)
		return
	}
	var in askInput
	if err := readJSON(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	if strings.TrimSpace(in.Text) == "" && len(in.Files) > 0 {
		in.Text = "Here are some files."
	}
	prompt, title, err := buildRequest(p, in)
	if err != nil {
		s.fail(w, err)
		return
	}
	prompt = s.inLanguage(p, prompt, in.Text, r)
	files, prep, err := s.attached(p.ID, in.Files, p.Dir, &p, s.choiceOf(p.ID).CLI, false)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	rn, err := s.begin(p, prompt, title, displayText(in, title), false, withFiles{files, prep})
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, rn.view())
}

// start runs the agent on a request in the background, one at a time per
// project, and answers with the run.
func (s *Server) start(w http.ResponseWriter, p state.Project, prompt, title, shown string, figma bool, extra ...map[string]any) {
	rn, err := s.begin(p, prompt, title, shown, figma)
	if err != nil {
		s.fail(w, err)
		return
	}
	if len(extra) > 0 {
		out := map[string]any{"run": rn.view()}
		for k, v := range extra[0] {
			out[k] = v
		}
		writeJSON(w, http.StatusAccepted, out)
		return
	}
	writeJSON(w, http.StatusAccepted, rn.view())
}

// begin starts the agent on a request, unless it is already working on
// the project.
// withFiles are the files attached to a request, and what puts them where
// they go when its run starts.
type withFiles struct {
	files []agent.File
	prep  func() (string, error)
}

func (s *Server) begin(p state.Project, prompt, title, shown string, figma bool, att ...withFiles) (*run, error) {
	var files []agent.File
	if len(att) > 0 {
		files = att[0].files
	}
	if err := gitOK(p); err != nil {
		return nil, err
	}
	l, err := s.open(p)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), RunTimeout)
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	rn := &run{id: hex.EncodeToString(b), title: title, started: time.Now().UTC(), cancel: cancel}
	if len(att) > 0 {
		rn.prep = att[0].prep
	}
	l.mu.Lock()
	if l.run != nil {
		l.mu.Unlock()
		cancel()
		return nil, errBusy
	}
	l.run = rn
	l.last = &lastRun{ID: rn.id, State: "running"}
	l.mu.Unlock()
	// What the person asks for comes before what Vicent does by itself.
	if s.stopRepair(l) {
		s.publishScreens(p)
	}
	user := agent.Message{Kind: "user", Text: shown, Files: files, At: time.Now().UTC()}
	l.addMessage(user)
	s.Hub.Publish(events.Event{Type: "message", Project: p.ID, Data: user})
	s.Hub.Publish(events.Event{Type: "run", Project: p.ID, Data: map[string]any{"state": "running", "run": rn.view()}})
	go s.execute(ctx, l, p, rn, prompt, figma)
	return rn, nil
}

// lastRun is how a project's latest request went, for who asked it from
// outside the page (Brine's agent).
type lastRun struct {
	ID    string `json:"id"`
	State string `json:"state"` // running, done, cancelled, error
	// Reply is what the agent said at the end, or what went wrong.
	Reply string `json:"reply"`
	// ResetsAt is, for a run a plan's limit stopped ("limit"), when the
	// model comes back: Unix milliseconds, 0 when unknown.
	ResetsAt int64 `json:"resets_at"`
}

// importFigma builds a new frame from a frame in a Figma file, through
// the person's own Figma MCP server in their Claude Code.
func (s *Server) importFigma(w http.ResponseWriter, r *http.Request) {
	p, err := s.project(r.PathValue("id"))
	if err != nil {
		s.fail(w, err)
		return
	}
	var in struct {
		URL  string `json:"url"`
		Name string `json:"name"`
	}
	if err := readJSON(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	link, err := agent.ParseFigmaLink(in.URL)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	name := strings.Join(strings.Fields(in.Name), " ")
	if name == "" || len(name) > 80 || strings.ContainsAny(name, "\"<>") {
		writeErr(w, http.StatusBadRequest, errors.New("give the frame a name (at most 80 characters, no quotes)"))
		return
	}
	cfg, err := project.Load(p.Dir)
	if err != nil {
		s.fail(w, err)
		return
	}
	id := freeID(cfg, name)
	title := "Import “" + name + "” from Figma"
	s.start(w, p, s.inLanguage(p, agent.FigmaPrompt(link, id, name), "", r), title, title+"\n"+link.URL, true)
}

var notID = regexp.MustCompile(`[^a-z0-9]+`)

// freeID is a frame id made from a name, not yet taken.
func freeID(cfg *project.Config, name string) string {
	base := strings.Trim(notID.ReplaceAllString(strings.ToLower(name), "-"), "-")
	if len(base) > 36 {
		base = strings.Trim(base[:36], "-")
	}
	if base == "" {
		base = "frame"
	}
	id := base
	for n := 2; cfg.Find(id) >= 0; n++ {
		id = fmt.Sprintf("%s-%d", base, n)
	}
	return id
}

func displayText(in askInput, title string) string {
	if in.Pick == nil {
		return strings.TrimSpace(in.Text)
	}
	return title
}

// inLanguage puts first in a prompt the line that asks the agent to answer
// in the person's language: the one words (their own) are in, else the
// one of their last request, else their browser's (Accept-Language).
// Without it the agent answers in the language of the code or its brief.
func (s *Server) inLanguage(p state.Project, prompt, words string, r *http.Request) string {
	lang, sure := agent.Language(words)
	if sure {
		s.langs.Store(p.ID, lang)
	} else if last, ok := s.langs.Load(p.ID); ok {
		lang = last.(string)
	} else if r != nil {
		if al := agent.AcceptLanguage(r.Header.Get("Accept-Language")); al != "" {
			lang = al
		}
	}
	line := agent.LanguageLine(lang)
	if line == "" {
		return prompt
	}
	return line + "\n\n" + prompt
}

// buildRequest turns the input into the agent's prompt and the change's
// title (the commit's subject).
func buildRequest(p state.Project, in askInput) (string, string, error) {
	text := strings.TrimSpace(in.Text)
	if len(text) > 8000 {
		return "", "", errors.New("the request is too long (at most 8000 characters)")
	}
	if in.Pick == nil {
		if text == "" {
			return "", "", errors.New("say what to change")
		}
		return text, text, nil
	}
	pk := *in.Pick
	if err := pk.Clean(); err != nil {
		return "", "", err
	}
	cfg, err := project.Load(p.Dir)
	if err != nil {
		return "", "", err
	}
	i := cfg.Find(in.Frame)
	if i < 0 {
		return "", "", project.ErrNoFrame
	}
	f := cfg.Frames[i]
	if pk.Kind == "select" && text == "" {
		return "", "", errors.New("say what should change")
	}
	title := pk.El.Name() + ": " + text
	if pk.Kind == "move" {
		title = "Move " + pk.El.Name() + " " + pk.Where + " " + pk.Target.Name()
		if text != "" {
			title += ": " + text
		}
	} else if n := len(pk.More); n > 0 {
		title = fmt.Sprintf("%d elements: %s", n+1, text)
	}
	title += " (" + f.Name + ")"
	return agent.PickPrompt(pk, agent.FrameInfo{ID: f.ID, Name: f.Name, Width: f.Width, Height: f.Height}, text), title, nil
}

func (s *Server) execute(ctx context.Context, l *live, p state.Project, rn *run, prompt string, figma bool) {
	defer rn.cancel()
	emit := func(m agent.Message) {
		l.addMessage(m)
		s.Hub.Publish(events.Event{Type: "message", Project: p.ID, Data: m})
	}
	reply := ""
	end := func(state string, commit string, err error) {
		l.mu.Lock()
		l.run = nil
		if l.last != nil && l.last.ID == rn.id {
			l.last.State, l.last.Reply = state, reply
			if err != nil {
				l.last.Reply = err.Error()
			}
		}
		l.mu.Unlock()
		data := map[string]any{"state": state, "run": rn.view()}
		if commit != "" {
			data["commit"] = commit
		}
		if err != nil {
			data["error"] = err.Error()
			emit(agent.Message{Kind: "error", Text: err.Error(), At: time.Now().UTC()})
		}
		s.Hub.Publish(events.Event{Type: "run", Project: p.ID, Data: data})
		s.Hub.Publish(events.Event{Type: "history", Project: p.ID})
		// The code changed: what was known about the screens may not hold.
		if st := l.dev.Status(); st.State == "running" {
			go s.probe(p, l, st.Port)
		}
	}
	// Vicent's own install writes a lockfile, which it takes back after:
	// not a change made outside Vicent, and never sent to a session.
	waitInstalled(ctx, l)
	unlock := lockProject(p.ID)
	// Changes made outside Vicent (an editor) become their own step first,
	// so this request's undo undoes only this request.
	if dirty, err := gitx.Dirty(ctx, p.Repo()); err == nil && dirty {
		if _, err := gitx.Commit(ctx, p.Repo(), "Changes made outside Vicent", ""); err != nil {
			unlock()
			end("error", "", err)
			return
		}
	}
	if rn.prep != nil {
		block, err := rn.prep()
		if err != nil {
			unlock()
			end("error", "", err)
			return
		}
		prompt = block + prompt
	}
	unlock()
	cur, _ := s.Store.Project(p.ID)
	ch := s.choiceOf(p.ID)
	name := s.modelName(ch)
	said := func(m agent.Message) {
		if m.Kind == "text" || m.Kind == "done" {
			m.Model = name
		}
		emit(m)
	}
	asked := prompt
	session, of := cur.Session, cur.SessionCLI
	if of == "" {
		of = agent.Claude
	}
	if session != "" && of != ch.CLI {
		// Another CLI's conversation: this one takes it over.
		l.mu.Lock()
		chat := append([]agent.Message{}, l.chat...)
		l.mu.Unlock()
		if len(chat) > 0 {
			chat = chat[:len(chat)-1] // this request itself
		}
		prompt, session = handover(chat, cur)+prompt, ""
	}
	l.mu.Lock()
	l.limited = nil
	l.mu.Unlock()
	prompt = s.refsContext(cur) + prompt
	res, err := s.Runner.Run(ctx, agent.Request{CLI: ch.CLI, Model: ch.Model, ProjectID: p.ID, Dir: p.Repo(), Prompt: prompt, Session: session, Figma: figma, Screen: screenNamer(p.Dir), Guest: guestOf(cur), Attach: s.attachDir(p.ID)}, said)
	if res.Session != "" {
		_ = s.Store.SetSession(p.ID, res.Session, ch.CLI)
	}
	var le *agent.LimitError
	if errors.As(err, &le) {
		l.mu.Lock()
		l.limited = &limited{prompt: asked, title: rn.title, shown: rn.title, figma: figma}
		l.mu.Unlock()
	}
	unlock = lockProject(p.ID)
	defer unlock()
	// The fingerprint Vicent itself may have renewed meanwhile (an install).
	if now, err := s.Store.Project(p.ID); err == nil {
		p.Guard = now.Guard
	}
	// Whatever happened, what the agent wrote is kept as one step (an
	// interrupted request can be undone like any other), unless .git
	// changed: then git does not run at all.
	if gerr := gitOK(p); gerr != nil {
		end("error", "", gerr)
		return
	}
	title := rn.title
	if err != nil {
		title += " (stopped)"
	}
	commit, cerr := gitx.Commit(context.Background(), p.Repo(), title, "Request:\n"+prompt)
	switch {
	case errors.Is(err, context.Canceled):
		end("cancelled", commit, nil)
	case errors.Is(err, context.DeadlineExceeded):
		end("error", commit, errors.New("the request took too long and was stopped"))
	case le != nil:
		m := s.limitMessage(le)
		emit(m)
		reply = m.Text
		if !le.Resets.IsZero() {
			l.mu.Lock()
			if l.last != nil && l.last.ID == rn.id {
				l.last.ResetsAt = le.Resets.UnixMilli()
			}
			l.mu.Unlock()
		}
		end("limit", commit, nil)
	case err != nil:
		end("error", commit, err)
	case cerr != nil:
		end("error", "", cerr)
	default:
		text := strings.TrimSpace(res.Text)
		if res.Shown {
			text = ""
		}
		if commit == "" {
			text = strings.TrimSpace(text + "\n\n(No files changed.)")
		}
		said(agent.Message{Kind: "done", Text: text, At: time.Now().UTC()})
		end("done", commit, nil)
	}
}

// screenNamer names the screen a file of the project is the page of: the
// frame whose page it is, else the file's own name for a page not yet on
// the canvas. Files that are not pages have no name ("").
func screenNamer(dir string) func(rel string) string {
	return func(rel string) string {
		cfg, err := project.Load(dir)
		if err != nil || cfg.FramesDir == "" {
			return ""
		}
		rest, ok := strings.CutPrefix(path.Clean(rel), path.Clean(filepath.ToSlash(cfg.FramesDir))+"/")
		if !ok || strings.Contains(rest, "/") {
			return ""
		}
		id := strings.TrimSuffix(rest, path.Ext(rest))
		for _, f := range cfg.Frames {
			if f.ID == id || path.Base(f.Path) == id {
				return f.Name
			}
		}
		words := strings.Fields(strings.NewReplacer("-", " ", "_", " ").Replace(id))
		if len(words) == 0 {
			return ""
		}
		words[0] = strings.ToUpper(words[0][:1]) + words[0][1:]
		return strings.Join(words, " ")
	}
}

func (s *Server) cancel(w http.ResponseWriter, r *http.Request) {
	l := s.liveOf(r.PathValue("id"))
	if l != nil {
		l.mu.Lock()
		if l.run != nil {
			l.run.cancel()
		}
		l.mu.Unlock()
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) getChat(w http.ResponseWriter, r *http.Request) {
	if _, err := s.project(r.PathValue("id")); err != nil {
		s.fail(w, err)
		return
	}
	out := map[string]any{"messages": []agent.Message{}}
	if l := s.liveOf(r.PathValue("id")); l != nil {
		l.mu.Lock()
		out["messages"] = append([]agent.Message{}, l.chat...)
		if l.run != nil {
			out["run"] = l.run.view()
		}
		l.mu.Unlock()
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) history(w http.ResponseWriter, r *http.Request) {
	p, err := s.project(r.PathValue("id"))
	if err != nil {
		s.fail(w, err)
		return
	}
	if err := gitOK(p); err != nil {
		s.fail(w, err)
		return
	}
	list, err := gitx.Log(r.Context(), p.Repo(), 100)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"history": list})
}

// undo reverts one change with a new commit.
func (s *Server) undo(w http.ResponseWriter, r *http.Request) {
	p, err := s.project(r.PathValue("id"))
	if err != nil {
		s.fail(w, err)
		return
	}
	var in struct {
		Commit string `json:"commit"`
	}
	if err := readJSON(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	if s.running(p.ID) {
		s.fail(w, errBusy)
		return
	}
	if err := gitOK(p); err != nil {
		s.fail(w, err)
		return
	}
	unlock := lockProject(p.ID)
	defer unlock()
	c, err := gitx.Revert(r.Context(), p.Repo(), in.Commit)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.Hub.Publish(events.Event{Type: "history", Project: p.ID})
	s.publishFrames(p.ID, p.Dir)
	writeJSON(w, http.StatusOK, map[string]string{"commit": c})
}

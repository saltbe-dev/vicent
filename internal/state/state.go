// Package state keeps the allowed folders and the projects in one JSON file.
package state

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Project is a design project: a folder with a vicent.json.
type Project struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Dir     string    `json:"dir"`
	Created time.Time `json:"created"`
	// Session is the agent's conversation, resumed on the next request,
	// and SessionCLI the CLI it is a conversation of ("": Claude Code).
	Session    string `json:"session,omitempty"`
	SessionCLI string `json:"session_cli,omitempty"`
	// Model is the CLI and model the person chose for this project (nil:
	// the last one they chose anywhere).
	Model *Choice `json:"model,omitempty"`
	// Brand is the brand sheet used in this project's requests ("" none).
	Brand string `json:"brand,omitempty"`
	// Guard is the fingerprint of the project's .git (config, hooks) Vicent
	// last saw; git does not run there while it differs.
	Guard string `json:"guard,omitempty"`
	// Root is the git repository the project is in, when that is not Dir
	// itself: an app in a folder of a larger repository. Empty: Dir.
	Root string `json:"root,omitempty"`
	// Brine is set for a project that is the copy of a Brine session's app.
	Brine *Brine `json:"brine,omitempty"`
}

// Brine is where a project came from: a session of Brine, and what of it
// Vicent holds (docs/brine-embed.md, "The bridge"). It is kept here, never
// in the project's files.
type Brine struct {
	// Link is Brine's own name for the session and the app's folder.
	Link string `json:"link"`
	// Session is the session's name, as the person reads it.
	Session string `json:"session"`
	// Base is the commit the session and Vicent last agreed on: what came
	// from the session, or what the person accepted there.
	Base string `json:"base"`
	// App is the app's folder in the repository ("" is its top).
	App string `json:"app,omitempty"`
	// Missing are the names of files the app expects that did not come
	// (.env.local): names only.
	Missing []string `json:"missing,omitempty"`
	// Returned is when the person last accepted Vicent's changes there.
	Returned time.Time `json:"returned,omitzero"`
	// Accepted are the acceptances since the copy last came, oldest first:
	// what was accepted and what the base was before, so that one undone
	// in the session can be undone here.
	Accepted []Accepted `json:"accepted,omitempty"`
}

// Accepted is one acceptance of Vicent's changes in the session.
type Accepted struct {
	Head   string `json:"head"`
	Before string `json:"before"`
}

// Repo is the folder git runs in for the project.
func (p Project) Repo() string {
	if p.Root != "" {
		return p.Root
	}
	return p.Dir
}

type data struct {
	Folders  []string  `json:"folders"`
	Projects []Project `json:"projects"`
	Trash    []Trashed `json:"trash,omitempty"`
	// LastModel is the last CLI and model chosen: new projects, photos
	// and videos start with it.
	LastModel *Choice `json:"last_model,omitempty"`
}

// Choice is a CLI ("claude", "codex", "gemini", "agy") and a model of it
// ("" is the CLI's own default).
type Choice struct {
	CLI   string `json:"cli"`
	Model string `json:"model"`
}

// Trashed is a project the person deleted: out of the list, and for 30
// days still there to bring back.
type Trashed struct {
	Project Project   `json:"project"`
	Deleted time.Time `json:"deleted"`
	// Dir is where its files wait now; "" when they stayed where they were
	// (a project in the person's own folder, removed only from the list).
	Dir string `json:"dir,omitempty"`
	// From is where they were, to go back to.
	From string `json:"from,omitempty"`
	Size int64  `json:"size"`
}

// Store is the state file. Safe for concurrent use.
type Store struct {
	path string
	mu   sync.Mutex
	d    data
}

// ErrNoProject is an unknown project id.
var ErrNoProject = errors.New("no such project")

// Open reads the file, or starts empty when it does not exist.
func Open(path string) (*Store, error) {
	s := &Store{path: path}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &s.d); err != nil {
		return nil, err
	}
	return s, nil
}

// Reload reads the file again (another process may have changed it).
func (s *Store) Reload() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var d data
	if err := json.Unmarshal(b, &d); err != nil {
		return err
	}
	s.d = d
	return nil
}

func (s *Store) save() error {
	b, err := json.MarshalIndent(s.d, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

// Folders lists the allowed folders.
func (s *Store) Folders() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.d.Folders...)
}

// AllowFolder adds a folder (already resolved by the caller).
func (s *Store) AllowFolder(dir string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, f := range s.d.Folders {
		if f == dir {
			return nil
		}
	}
	s.d.Folders = append(s.d.Folders, dir)
	return s.save()
}

// RemoveFolder takes a folder off the list. Projects inside it stay listed
// but cannot be opened until it is allowed again.
func (s *Store) RemoveFolder(dir string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.d.Folders[:0]
	for _, f := range s.d.Folders {
		if f != dir {
			out = append(out, f)
		}
	}
	s.d.Folders = out
	return s.save()
}

// Projects lists the projects.
func (s *Store) Projects() []Project {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Project(nil), s.d.Projects...)
}

// Project returns one project.
func (s *Store) Project(id string) (Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range s.d.Projects {
		if p.ID == id {
			return p, nil
		}
	}
	return Project{}, ErrNoProject
}

// AddProject records a project and returns it with its new id. A folder
// already recorded returns the existing project.
func (s *Store) AddProject(name, dir string) (Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range s.d.Projects {
		if p.Dir == dir {
			return p, nil
		}
	}
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	p := Project{ID: hex.EncodeToString(b), Name: name, Dir: dir, Created: time.Now().UTC()}
	s.d.Projects = append(s.d.Projects, p)
	return p, s.save()
}

// AddLinked records the copy of a Brine session's app: its folder, the
// repository around it and the link.
func (s *Store) AddLinked(name, dir, root string, b Brine) (Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := make([]byte, 6)
	_, _ = rand.Read(id)
	p := Project{ID: hex.EncodeToString(id), Name: name, Dir: dir, Created: time.Now().UTC(), Brine: &b}
	if root != dir {
		p.Root = root
	}
	s.d.Projects = append(s.d.Projects, p)
	return p, s.save()
}

// ByLink finds the project that is the copy of a session's app.
func (s *Store) ByLink(link string) (Project, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range s.d.Projects {
		if p.Brine != nil && p.Brine.Link == link {
			return p, true
		}
	}
	return Project{}, false
}

// SetBrine changes what a project holds of its session.
func (s *Store) SetBrine(id string, change func(*Brine)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.d.Projects {
		if s.d.Projects[i].ID == id && s.d.Projects[i].Brine != nil {
			b := *s.d.Projects[i].Brine
			b.Missing = append([]string(nil), b.Missing...)
			change(&b)
			s.d.Projects[i].Brine = &b
			return s.save()
		}
	}
	return ErrNoProject
}

// SetSession remembers the agent's conversation of a project, and the CLI
// it is a conversation of.
func (s *Store) SetSession(id, session, cli string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.d.Projects {
		if s.d.Projects[i].ID == id {
			s.d.Projects[i].Session = session
			s.d.Projects[i].SessionCLI = cli
			return s.save()
		}
	}
	return ErrNoProject
}

// SetModel remembers the choice of a project (id "" for none) and as the
// last choice.
func (s *Store) SetModel(id string, c Choice) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.d.LastModel = &c
	for i := range s.d.Projects {
		if s.d.Projects[i].ID == id {
			s.d.Projects[i].Model = &c
		}
	}
	return s.save()
}

// SetBrand sets the brand sheet of a project ("" none).
func (s *Store) SetBrand(id, brand string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.d.Projects {
		if s.d.Projects[i].ID == id {
			s.d.Projects[i].Brand = brand
			return s.save()
		}
	}
	return ErrNoProject
}

// LastModel is the last choice made, or nil.
func (s *Store) LastModel() *Choice {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.d.LastModel == nil {
		return nil
	}
	c := *s.d.LastModel
	return &c
}

// RemoveProject forgets a project. Its folder is not touched.
func (s *Store) RemoveProject(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, p := range s.d.Projects {
		if p.ID == id {
			s.d.Projects = append(s.d.Projects[:i], s.d.Projects[i+1:]...)
			return s.save()
		}
	}
	return ErrNoProject
}

// SetGuard remembers a project's .git fingerprint.
func (s *Store) SetGuard(id, guard string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.d.Projects {
		if s.d.Projects[i].ID == id {
			s.d.Projects[i].Guard = guard
			return s.save()
		}
	}
	return ErrNoProject
}

// RenameProject gives a project another name.
func (s *Store) RenameProject(id, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.d.Projects {
		if s.d.Projects[i].ID == id {
			s.d.Projects[i].Name = name
			return s.save()
		}
	}
	return ErrNoProject
}

// TrashProject takes a project out of the list into the trash.
func (s *Store) TrashProject(id string, t Trashed) (Trashed, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, p := range s.d.Projects {
		if p.ID == id {
			t.Project = p
			s.d.Projects = append(s.d.Projects[:i], s.d.Projects[i+1:]...)
			s.d.Trash = append(s.d.Trash, t)
			return t, s.save()
		}
	}
	return t, ErrNoProject
}

// Trash is what was deleted, the newest first.
func (s *Store) Trash() []Trashed {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Trashed, 0, len(s.d.Trash))
	for i := len(s.d.Trash) - 1; i >= 0; i-- {
		out = append(out, s.d.Trash[i])
	}
	return out
}

// Trashed is one deleted project.
func (s *Store) Trashed(id string) (Trashed, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, t := range s.d.Trash {
		if t.Project.ID == id {
			return t, nil
		}
	}
	return Trashed{}, ErrNoProject
}

// Restore puts a deleted project back in the list. A copy of a session
// whose session has another copy now comes back without its link.
func (s *Store) Restore(id, from, to string) (Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, t := range s.d.Trash {
		if t.Project.ID != id {
			continue
		}
		p := t.Project
		if from != to { // it comes back to another place
			move := func(d string) string {
				if rel, err := filepath.Rel(from, d); err == nil && !strings.HasPrefix(rel, "..") {
					return filepath.Join(to, rel)
				}
				return d
			}
			p.Dir = move(p.Dir)
			if p.Root != "" {
				p.Root = move(p.Root)
			}
		}
		if p.Brine != nil {
			for _, o := range s.d.Projects {
				if o.Brine != nil && o.Brine.Link == p.Brine.Link {
					p.Brine = nil
				}
			}
		}
		s.d.Trash = append(s.d.Trash[:i], s.d.Trash[i+1:]...)
		s.d.Projects = append(s.d.Projects, p)
		return p, s.save()
	}
	return Project{}, ErrNoProject
}

// Forget takes a deleted project out of the trash, for good.
func (s *Store) Forget(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, t := range s.d.Trash {
		if t.Project.ID == id {
			s.d.Trash = append(s.d.Trash[:i], s.d.Trash[i+1:]...)
			return s.save()
		}
	}
	return ErrNoProject
}

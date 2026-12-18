// Package state keeps the allowed folders and the projects in one JSON file.
package state

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Project is a design project: a folder with a vicent.json.
type Project struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Dir     string    `json:"dir"`
	Created time.Time `json:"created"`
	// Session is the agent's conversation, resumed on the next request.
	Session string `json:"session,omitempty"`
	// Guard is the fingerprint of the project's .git (config, hooks) Vicent
	// last saw; git does not run there while it differs.
	Guard string `json:"guard,omitempty"`
}

type data struct {
	Folders  []string  `json:"folders"`
	Projects []Project `json:"projects"`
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

// SetSession remembers the agent's conversation of a project.
func (s *Store) SetSession(id, session string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.d.Projects {
		if s.d.Projects[i].ID == id {
			s.d.Projects[i].Session = session
			return s.save()
		}
	}
	return ErrNoProject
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

package video

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"sync"
	"time"
)

// Errors.
var (
	ErrNoVideo = errors.New("no such video")
	ErrChanged = errors.New("the video changed or moved since it was added: add it again")
	ErrNotYet  = errors.New("the video is still being prepared")
)

// Video is a video Vicent edits. Vicent keeps where it is, not a copy: the
// original is read, never written. Its proxy, filmstrip, sound levels and
// edits are Vicent's own, in Dir/<id>.
type Video struct {
	ID    string    `json:"id"`
	Name  string    `json:"name"`
	Path  string    `json:"path"`
	Key   string    `json:"key"` // the file's size and time when added
	Info  Info      `json:"info"`
	Added time.Time `json:"added"`
	// State is "preparing", "ready" or "failed".
	State    string  `json:"state"`
	Progress float64 `json:"progress"`
	Error    string  `json:"error,omitempty"`
	Strip    Strip   `json:"strip"`
	// Proxy is the proxy's size.
	ProxyW int `json:"proxyW"`
	ProxyH int `json:"proxyH"`
}

// Store is the videos.
type Store struct {
	Dir string
	FF  *FFmpeg // nil: no ffmpeg on this computer
	// Changed is told of each change to a video (its state, its progress).
	Changed func(Video)

	mu     sync.Mutex
	videos map[string]*Video
	queue  chan string
	editMu sync.Mutex
	ctx    context.Context
	stop   context.CancelFunc
}

// Open reads the videos in dir and goes on preparing any left half done.
func Open(dir string, ff *FFmpeg) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s := &Store{Dir: dir, FF: ff, videos: map[string]*Video{}, queue: make(chan string, 1024)}
	s.ctx, s.stop = context.WithCancel(context.Background())
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		if !e.IsDir() || !captionID(e.Name()) {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name(), "video.json"))
		if err != nil {
			continue
		}
		var v Video
		if json.Unmarshal(b, &v) != nil || v.ID != e.Name() {
			continue
		}
		s.videos[v.ID] = &v
		if v.State == "preparing" {
			s.queue <- v.ID
		}
	}
	go s.work()
	return s, nil
}

// Close stops the preparing.
func (s *Store) Close() { s.stop() }

func (s *Store) dir(id string) string { return filepath.Join(s.Dir, id) }

// ProxyPath, StripPath and LevelsPath are a video's files.
func (s *Store) ProxyPath(id string) string  { return filepath.Join(s.dir(id), "proxy.mp4") }
func (s *Store) StripPath(id string) string  { return filepath.Join(s.dir(id), "strip.jpg") }
func (s *Store) LevelsPath(id string) string { return filepath.Join(s.dir(id), "levels.bin") }

func (s *Store) save(v *Video) error {
	b, _ := json.MarshalIndent(v, "", "  ")
	tmp := filepath.Join(s.dir(v.ID), "video.json.tmp")
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(s.dir(v.ID), "video.json"))
}

func (s *Store) changed(v Video) {
	if s.Changed != nil {
		s.Changed(v)
	}
}

// List is the videos, the newest first.
func (s *Store) List() []Video {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Video, 0, len(s.videos))
	for _, v := range s.videos {
		out = append(out, *v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Added.After(out[j].Added) })
	return out
}

// Get is a video.
func (s *Store) Get(id string) (Video, error) {
	if !captionID(id) {
		return Video{}, ErrNoVideo
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.videos[id]
	if !ok {
		return Video{}, ErrNoVideo
	}
	return *v, nil
}

// Ready is a video ready to edit.
func (s *Store) Ready(id string) (Video, error) {
	v, err := s.Get(id)
	if err == nil && v.State != "ready" {
		err = ErrNotYet
	}
	return v, err
}

// Source is the original's path, when it is still the file that was added.
func (s *Store) Source(id string) (Video, error) {
	v, err := s.Get(id)
	if err != nil {
		return v, err
	}
	if k, err := fileKey(v.Path); err != nil || k != v.Key {
		return v, ErrChanged
	}
	return v, nil
}

// Add adds the video at path (checked by the caller: a file in an allowed
// folder) and starts preparing it. A video already added, unchanged, is
// the same one.
func (s *Store) Add(ctx context.Context, path string) (Video, error) {
	if s.FF == nil {
		return Video{}, ErrNoFFmpeg
	}
	key, err := fileKey(path)
	if err != nil {
		return Video{}, errors.New("no such file")
	}
	s.mu.Lock()
	for _, v := range s.videos {
		if v.Path == path && v.Key == key && v.State != "failed" {
			s.mu.Unlock()
			return *v, nil
		}
	}
	s.mu.Unlock()
	in, err := s.FF.Probe(ctx, path)
	if err != nil {
		return Video{}, err
	}
	pw, ph := proxySize(in.Width, in.Height)
	v := &Video{ID: NewID(), Name: filepath.Base(path), Path: path, Key: key, Info: in, Added: time.Now().UTC(), State: "preparing", ProxyW: pw, ProxyH: ph}
	if err := os.MkdirAll(s.dir(v.ID), 0o700); err != nil {
		return Video{}, err
	}
	if err := s.save(v); err != nil {
		return Video{}, err
	}
	s.mu.Lock()
	s.videos[v.ID] = v
	s.mu.Unlock()
	s.queue <- v.ID
	return *v, nil
}

// Remove forgets a video: Vicent's files for it go, the original stays.
func (s *Store) Remove(id string) error {
	if _, err := s.Get(id); err != nil {
		return err
	}
	s.mu.Lock()
	delete(s.videos, id)
	s.mu.Unlock()
	return os.RemoveAll(s.dir(id))
}

// update changes a video under the lock, saves it and tells.
// Rename gives a video another name (Vicent's copy only).
func (s *Store) Rename(id, name string) (Video, error) {
	if _, err := s.Get(id); err != nil {
		return Video{}, err
	}
	s.update(id, func(v *Video) { v.Name = name })
	return s.Get(id)
}

func (s *Store) update(id string, f func(v *Video)) {
	s.mu.Lock()
	v, ok := s.videos[id]
	if !ok {
		s.mu.Unlock()
		return
	}
	f(v)
	cp := *v
	s.mu.Unlock()
	_ = s.save(&cp)
	s.changed(cp)
}

// work prepares the videos one at a time: one encode already uses every
// core.
func (s *Store) work() {
	for {
		select {
		case <-s.ctx.Done():
			return
		case id := <-s.queue:
			s.prepare(id)
		}
	}
}

func (s *Store) prepare(id string) {
	v, err := s.Get(id)
	if err != nil || v.State != "preparing" {
		return
	}
	fail := func(err error) {
		s.update(id, func(v *Video) { v.State, v.Error = "failed", err.Error() })
	}
	if s.FF == nil {
		fail(ErrNoFFmpeg)
		return
	}
	if _, err := s.Source(id); err != nil {
		fail(err)
		return
	}
	last := time.Time{}
	err = s.FF.Proxy(s.ctx, v.Path, s.ProxyPath(id), v.Info, func(p float64) {
		if time.Since(last) < 250*time.Millisecond {
			return
		}
		last = time.Now()
		s.update(id, func(v *Video) { v.Progress = math.Round(p*0.9*1000) / 1000 })
	})
	if s.ctx.Err() != nil {
		return // stopping: prepared again next time
	}
	if err != nil {
		fail(err)
		return
	}
	strip, err := s.FF.MakeStrip(s.ctx, s.ProxyPath(id), s.StripPath(id), v.Info)
	if err != nil {
		fail(err)
		return
	}
	s.update(id, func(v *Video) { v.Progress = 0.95 })
	levels := []byte{}
	if v.Info.Audio {
		if levels, err = s.FF.Levels(s.ctx, s.ProxyPath(id)); err != nil {
			fail(err)
			return
		}
	}
	if err := os.WriteFile(s.LevelsPath(id), levels, 0o600); err != nil {
		fail(err)
		return
	}
	s.update(id, func(v *Video) { v.State, v.Progress, v.Strip, v.Error = "ready", 1, strip, "" })
}

// Retry prepares a failed video again (its file may be back).
func (s *Store) Retry(id string) (Video, error) {
	v, err := s.Source(id)
	if err != nil {
		return v, err
	}
	if v.State != "failed" {
		return v, nil
	}
	s.update(id, func(v *Video) { v.State, v.Error, v.Progress = "preparing", "", 0 })
	s.queue <- id
	return s.Get(id)
}

// Levels are a video's sound levels (a byte per 10 ms; none without sound).
func (s *Store) Levels(id string) ([]byte, error) {
	if _, err := s.Ready(id); err != nil {
		return nil, err
	}
	return os.ReadFile(s.LevelsPath(id))
}

// Edit is a video's edits.
func (s *Store) Edit(id string) (History, error) {
	s.editMu.Lock()
	defer s.editMu.Unlock()
	return s.readEdit(id)
}

func (s *Store) readEdit(id string) (History, error) {
	if _, err := s.Get(id); err != nil {
		return History{}, err
	}
	b, err := os.ReadFile(filepath.Join(s.dir(id), "edit.json"))
	if errors.Is(err, os.ErrNotExist) {
		return newHistory(), nil
	}
	if err != nil {
		return History{}, err
	}
	var h History
	if err := json.Unmarshal(b, &h); err != nil || len(h.States) == 0 {
		return newHistory(), nil
	}
	h.Pos = max(0, min(h.Pos, len(h.States)-1))
	for i := range h.States {
		e := &h.States[i].Edit
		if e.Cuts == nil {
			e.Cuts = []Range{}
		}
		if e.Captions == nil {
			e.Captions = []Caption{}
		}
	}
	return h, nil
}

// change changes a video's history under the lock and saves it.
func (s *Store) change(id string, f func(h *History, v Video) error) (History, error) {
	s.editMu.Lock()
	defer s.editMu.Unlock()
	v, err := s.Get(id)
	if err != nil {
		return History{}, err
	}
	h, err := s.readEdit(id)
	if err != nil {
		return h, err
	}
	if err := f(&h, v); err != nil {
		return h, err
	}
	b, _ := json.Marshal(h)
	tmp := filepath.Join(s.dir(id), "edit.json.tmp")
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return h, err
	}
	return h, os.Rename(tmp, filepath.Join(s.dir(id), "edit.json"))
}

// SetEdit makes e the video's edit, a step in its history. label says what
// changed ("" to have it said from the difference).
func (s *Store) SetEdit(id string, e Edit, label string, name func(string) string) (History, error) {
	return s.change(id, func(h *History, v Video) error {
		clean, err := e.Clean(v.Info.Duration)
		if err != nil {
			return err
		}
		if label == "" {
			label = Label(h.Current(), clean, name)
		}
		h.Changed = h.push(clean, label)
		return nil
	})
}

// Do makes a change to the video's current edit, a step in its history.
func (s *Store) Do(id string, c Change, label string, name func(string) string) (History, error) {
	return s.change(id, func(h *History, v Video) error {
		clean, err := h.Current().Apply(c).Clean(v.Info.Duration)
		if err != nil {
			return err
		}
		if label == "" {
			label = Label(h.Current(), clean, name)
		}
		h.Changed = h.push(clean, label)
		return nil
	})
}

// Goto moves along the history: back is undo, forward redo.
func (s *Store) Goto(id string, pos int) (History, error) {
	return s.change(id, func(h *History, _ Video) error {
		if pos < 0 || pos >= len(h.States) {
			return errors.New("no such step")
		}
		h.Changed = h.Pos != pos
		h.Pos = pos
		return nil
	})
}

// Has reports whether a caption id is in the current edit.
func (h History) Has(caption string) bool {
	return slices.ContainsFunc(h.Current().Captions, func(c Caption) bool { return c.ID == caption })
}

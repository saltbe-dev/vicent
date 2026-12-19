// Package devserver runs a design project's dev server (Vite in Vicent's
// template) on this computer, on a port of its own, installing the
// project's packages first when they are missing.
package devserver

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"time"
)

// States.
const (
	StateStopped    = "stopped"
	StateInstalling = "installing"
	StateStarting   = "starting"
	StateRunning    = "running"
	StateFailed     = "failed"
)

// Status is what the UI shows about a dev server.
type Status struct {
	State string   `json:"state"`
	Port  int      `json:"port,omitempty"`
	Error string   `json:"error,omitempty"`
	Log   []string `json:"log,omitempty"`
}

// Server is one project's dev server.
type Server struct {
	Dir     string
	Command []string
	// Port is fixed by the project, or 0 to pick a free one.
	Port int
	// OnChange is called after every change of state.
	OnChange func(Status)
	// OnInstalled is called after the packages were installed, before the
	// server starts.
	OnInstalled func()

	mu     sync.Mutex
	status Status
	log    []string
	cancel context.CancelFunc
	done   chan struct{}
}

const maxLog = 200

// Install installs a project's packages when node_modules is missing.
var Install = []string{"npm", "install", "--no-audit", "--no-fund"}

// StartTimeout is how long the server may take to answer.
var StartTimeout = 2 * time.Minute

// Status returns the current state and the last lines of output.
func (s *Server) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.status
	if st.State == "" {
		st.State = StateStopped
	}
	st.Log = append([]string(nil), s.log...)
	return st
}

func (s *Server) set(st Status) {
	s.mu.Lock()
	s.status = st
	s.mu.Unlock()
	if s.OnChange != nil {
		s.OnChange(s.Status())
	}
}

func (s *Server) line(l string) {
	s.mu.Lock()
	s.log = append(s.log, l)
	if len(s.log) > maxLog {
		s.log = s.log[len(s.log)-maxLog:]
	}
	s.mu.Unlock()
}

// Start starts the server in the background, unless it is running or
// starting. It returns at once; Status and OnChange tell the rest.
func (s *Server) Start() {
	s.mu.Lock()
	if s.cancel != nil {
		s.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.done = make(chan struct{})
	s.log = nil
	s.mu.Unlock()
	go s.run(ctx)
}

// Stop ends the server and waits for it.
func (s *Server) Stop() {
	s.mu.Lock()
	cancel, done := s.cancel, s.done
	s.mu.Unlock()
	if cancel == nil {
		return
	}
	cancel()
	<-done
}

func (s *Server) run(ctx context.Context) {
	defer func() {
		s.mu.Lock()
		s.cancel = nil
		close(s.done)
		s.mu.Unlock()
	}()
	if _, err := os.Stat(filepath.Join(s.Dir, "package.json")); err == nil {
		if _, err := os.Stat(filepath.Join(s.Dir, "node_modules")); errors.Is(err, os.ErrNotExist) {
			s.set(Status{State: StateInstalling})
			if err := s.exec(ctx, Install, nil, nil); err != nil {
				s.fail(ctx, "installing the project's packages failed: "+err.Error())
				return
			}
			if s.OnInstalled != nil {
				s.OnInstalled()
			}
		}
	}
	port := s.Port
	if port == 0 {
		p, err := FreePort()
		if err != nil {
			s.fail(ctx, err.Error())
			return
		}
		port = p
	}
	s.set(Status{State: StateStarting, Port: port})
	ready := make(chan struct{})
	go func() {
		if waitPort(ctx, port, StartTimeout) {
			close(ready)
		}
	}()
	exited := make(chan error, 1)
	go func() {
		exited <- s.exec(ctx, s.Command, []string{"PORT=" + strconv.Itoa(port), "BROWSER=none"}, nil)
	}()
	select {
	case <-ready:
		s.set(Status{State: StateRunning, Port: port})
	case err := <-exited:
		s.fail(ctx, fmt.Sprintf("the dev server stopped before answering: %v", err))
		return
	case <-time.After(StartTimeout):
		s.fail(ctx, fmt.Sprintf("the dev server did not answer on port %d", port))
		return
	case <-ctx.Done():
		<-exited
		s.set(Status{State: StateStopped})
		return
	}
	err := <-exited
	if ctx.Err() != nil {
		s.set(Status{State: StateStopped})
		return
	}
	s.fail(ctx, fmt.Sprintf("the dev server stopped: %v", err))
}

func (s *Server) fail(ctx context.Context, msg string) {
	if ctx.Err() != nil {
		s.set(Status{State: StateStopped})
		return
	}
	s.line(msg)
	s.set(Status{State: StateFailed, Error: msg})
}

// exec runs argv in the project, its output into the log, and stops the
// whole process group when ctx ends.
func (s *Server) exec(ctx context.Context, argv, env []string, _ io.Reader) error {
	bin, err := exec.LookPath(argv[0])
	if err != nil {
		return err
	}
	cmd := exec.Command(bin, argv[1:]...)
	cmd.Dir = s.Dir
	cmd.Env = append(os.Environ(), env...)
	setGroup(cmd)
	pr, pw := io.Pipe()
	cmd.Stdout, cmd.Stderr = pw, pw
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() {
		sc := bufio.NewScanner(pr)
		sc.Buffer(make([]byte, 64<<10), 1<<20)
		for sc.Scan() {
			s.line(stripANSI(sc.Text()))
		}
	}()
	waited := make(chan error, 1)
	go func() { waited <- cmd.Wait(); pw.Close() }()
	select {
	case err := <-waited:
		return err
	case <-ctx.Done():
		killGroup(cmd)
		select {
		case <-waited:
		case <-time.After(5 * time.Second):
			_ = cmd.Process.Kill()
			<-waited
		}
		return ctx.Err()
	}
}

// FreePort asks the system for a free port on 127.0.0.1.
func FreePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

func waitPort(ctx context.Context, port int, max time.Duration) bool {
	end := time.Now().Add(max)
	for time.Now().Before(end) {
		c, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), 500*time.Millisecond)
		if err == nil {
			c.Close()
			return true
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(200 * time.Millisecond):
		}
	}
	return false
}

func stripANSI(s string) string {
	out := make([]rune, 0, len(s))
	esc := false
	for _, r := range s {
		if r == 0x1b {
			esc = true
			continue
		}
		if esc {
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
				esc = false
			}
			continue
		}
		out = append(out, r)
	}
	return string(out)
}

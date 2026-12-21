// Package devserver runs a design project's dev server (Vite in Vicent's
// template) on this computer, on a port of its own, installing the
// project's packages first when they are missing.
package devserver

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/saltbe-dev/vicent/internal/clienv"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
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
	// server starts. It runs on a goroutine of its own and the start waits
	// for it only until Stop: it may take a lock held by whoever calls Stop
	// (the project's), and Stop never waits for it. ctx ends at Stop.
	OnInstalled func(ctx context.Context)
	// Installs replace Install for an app Vicent did not make: the commands
	// of its own package manager, tried in order until one works.
	Installs [][]string
	// InstallDir is where the packages are installed, when it is not Dir (a
	// workspace's top).
	InstallDir string
	// Stamp makes the server remember what it installed from, and install
	// again when the app's package files changed since.
	Stamp bool
	// Env is added to the dev server's environment. In Command and Env,
	// "{port}" is replaced with the port.
	Env []string
	// Secret is more environment for the dev server alone (KEY=VALUE): the
	// app's settings, lent by the person for as long as the app is open.
	// It is held in memory only, and its values are struck out of every
	// line the server writes before the line is kept.
	Secret []string
	// Prepare runs after the packages are there and before the server
	// starts.
	Prepare func() error

	mu     sync.Mutex
	status Status
	log    []string
	cancel context.CancelFunc
	done   chan struct{}
	// said is a port the server's own output named as where it listens.
	said int
	// again: the next start installs whether or not it looks needed.
	again bool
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

// SetSecret replaces Secret, for the next start.
func (s *Server) SetSecret(env []string) {
	s.mu.Lock()
	s.Secret = append([]string(nil), env...)
	s.mu.Unlock()
}

// Restart stops the server, if it runs, and starts it again.
func (s *Server) Restart() {
	s.Stop()
	s.Start()
}

// Reinstall installs the app's packages again, whatever is there, and
// starts the server.
func (s *Server) Reinstall() {
	s.Stop()
	dir := s.InstallDir
	if dir == "" {
		dir = s.Dir
	}
	s.mu.Lock()
	s.again = true
	s.mu.Unlock()
	_ = os.Remove(filepath.Join(dir, "node_modules", stampFile))
	s.Start()
}

// struck is a line without the values of Secret in it.
func (s *Server) struck(l string) string {
	for _, e := range s.Secret {
		if _, v, ok := strings.Cut(e, "="); ok && len(v) >= 4 {
			l = strings.ReplaceAll(l, v, "•••")
		}
	}
	return l
}

func (s *Server) line(l string) {
	s.mu.Lock()
	l = s.struck(l)
	s.log = append(s.log, l)
	if m := saidRe.FindStringSubmatch(l); m != nil {
		s.said, _ = strconv.Atoi(m[1])
	}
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
	if !s.install(ctx) {
		return
	}
	if s.Prepare != nil {
		if err := s.Prepare(); err != nil {
			s.fail(ctx, err.Error())
			return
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
	s.mu.Lock()
	s.said = 0
	s.mu.Unlock()
	s.set(Status{State: StateStarting, Port: port})
	ready := make(chan int, 1)
	go func() {
		if p := s.waitPort(ctx, port, StartTimeout); p != 0 {
			ready <- p
		}
	}()
	exited := make(chan error, 1)
	go func() {
		at := strings.NewReplacer("{port}", strconv.Itoa(port))
		argv := make([]string, len(s.Command))
		for i, a := range s.Command {
			argv[i] = at.Replace(a)
		}
		env := []string{"PORT=" + strconv.Itoa(port), "BROWSER=none"}
		// The app's settings first: what Vicent sets (the port) wins.
		s.mu.Lock()
		env = append(append([]string{}, s.Secret...), env...)
		s.mu.Unlock()
		for _, e := range s.Env {
			env = append(env, at.Replace(e))
		}
		exited <- s.execIn(ctx, s.Dir, argv, env)
	}()
	select {
	case port = <-ready:
		s.set(Status{State: StateRunning, Port: port})
	case err := <-exited:
		s.fail(ctx, fmt.Sprintf("the dev server stopped before answering: %v%s", err, s.tail()))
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

// saidRe finds the address a dev server prints when it is up.
var saidRe = regexp.MustCompile(`https?://(?:localhost|127\.0\.0\.1|\[::1\]|0\.0\.0\.0):(\d{2,5})\b`)

// tail is the last lines the server wrote, for a message about its end.
func (s *Server) tail() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	l := s.log
	if len(l) > 6 {
		l = l[len(l)-6:]
	}
	if len(l) == 0 {
		return ""
	}
	return "\n" + strings.Join(l, "\n")
}

// stampFile says what the packages were installed from.
const stampFile = ".vicent-install"

// packageFiles are what decides which packages an app has.
var packageFiles = []string{"package.json", "package-lock.json", "npm-shrinkwrap.json", "pnpm-lock.yaml", "pnpm-workspace.yaml", "yarn.lock", "bun.lock", "bun.lockb"}

func (s *Server) stamp(dir string) string {
	h := sha256.New()
	for _, d := range []string{dir, s.Dir} {
		for _, f := range packageFiles {
			if b, err := os.ReadFile(filepath.Join(d, f)); err == nil {
				fmt.Fprintf(h, "%s\x00%d\x00", f, len(b))
				h.Write(b)
			}
		}
		if d == s.Dir {
			break
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

// install installs the app's packages when they are missing, or (Stamp)
// when its package files changed since Vicent installed them. It reports
// whether the server can go on.
func (s *Server) install(ctx context.Context) bool {
	dir := s.InstallDir
	if dir == "" {
		dir = s.Dir
	}
	if _, err := os.Stat(filepath.Join(dir, "package.json")); err != nil {
		return true
	}
	mark := filepath.Join(dir, "node_modules", stampFile)
	want := ""
	_, err := os.Stat(filepath.Join(dir, "node_modules"))
	need := errors.Is(err, os.ErrNotExist)
	if s.Stamp {
		want = s.stamp(dir)
		if b, err := os.ReadFile(mark); err != nil || string(b) != want {
			need = true
		}
	}
	s.mu.Lock()
	need, s.again = need || s.again, false
	s.mu.Unlock()
	if !need {
		return true
	}
	s.set(Status{State: StateInstalling})
	cmds := s.Installs
	if len(cmds) == 0 {
		cmds = [][]string{Install}
	}
	var last error
	for _, c := range cmds {
		if _, err := exec.LookPath(c[0]); err != nil {
			s.fail(ctx, c[0]+" is not installed where Vicent runs, so this app's packages cannot be installed")
			return false
		}
		s.line("$ " + strings.Join(c, " "))
		if last = s.execIn(ctx, dir, c, []string{"CI=1"}); last == nil || ctx.Err() != nil {
			break
		}
	}
	if last != nil {
		s.fail(ctx, "installing the project's packages failed: "+last.Error()+s.tail())
		return false
	}
	if s.Stamp {
		_ = os.MkdirAll(filepath.Dir(mark), 0o755)
		_ = os.WriteFile(mark, []byte(want), 0o644)
	}
	if s.OnInstalled != nil {
		done := make(chan struct{})
		go func() {
			defer close(done)
			s.OnInstalled(ctx)
		}()
		select {
		case <-done:
		case <-ctx.Done():
			return false
		}
	}
	return true
}

// execIn runs argv in dir, its output into the log, and stops the whole
// process group when ctx ends.
func (s *Server) execIn(ctx context.Context, dir string, argv, env []string) error {
	bin, err := exec.LookPath(argv[0])
	if err != nil {
		return err
	}
	cmd := exec.Command(bin, argv[1:]...)
	cmd.Dir = dir
	// The app gets the allowed plain variables and what it was lent (env),
	// never the rest of Vicent's environment.
	cmd.Env = append(clienv.Base(), env...)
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

// waitPort waits for the server to answer on port, or on the port its own
// output said it took instead (a script Vicent could not give the port
// to). It returns the port that answers, or 0.
func (s *Server) waitPort(ctx context.Context, port int, max time.Duration) int {
	end := time.Now().Add(max)
	for time.Now().Before(end) {
		s.mu.Lock()
		said := s.said
		s.mu.Unlock()
		for _, p := range []int{port, said} {
			if p == 0 || p > 65535 {
				continue
			}
			for _, host := range []string{"127.0.0.1", "::1"} {
				c, err := net.DialTimeout("tcp", net.JoinHostPort(host, strconv.Itoa(p)), 500*time.Millisecond)
				if err == nil {
					c.Close()
					return p
				}
			}
			if p == said && said == port {
				break
			}
		}
		select {
		case <-ctx.Done():
			return 0
		case <-time.After(200 * time.Millisecond):
		}
	}
	return 0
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

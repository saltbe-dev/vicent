// Package gitx records every change in a design project as a git commit,
// so each one can be undone on its own.
//
// The agent writes in the project folder, and git reads configuration and
// hooks from there. So git always runs with hooks off and without fsmonitor,
// and Guard notices when anything in .git that can make git run a program
// (config, hooks, info) changed during an agent's run; then Vicent stops
// running git in that project until a person looks.
package gitx

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/saltbe-dev/vicent/internal/clienv"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Prefix starts the subject of every commit Vicent makes.
const Prefix = "vicent: "

// ErrTampered is a project whose .git changed while the agent ran.
var ErrTampered = errors.New("the project's .git folder (config, hooks or info) changed during the agent's run; Vicent will not run git there until you check it")

// ErrConflict is an undo that later changes depend on.
var ErrConflict = errors.New("later changes touch the same lines: undo those first")

// emptyHooks is a folder with no hooks in it.
var emptyHooks = func() string {
	d := filepath.Join(os.TempDir(), "vicent-no-hooks")
	_ = os.MkdirAll(d, 0o700)
	return d
}()

func git(ctx context.Context, dir string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	base := []string{
		"-c", "core.hooksPath=" + emptyHooks,
		"-c", "core.fsmonitor=false",
		"-c", "commit.gpgsign=false",
		"-c", "core.quotePath=false",
	}
	for try := 0; ; try++ {
		cmd := exec.CommandContext(ctx, "git", append(base, args...)...)
		cmd.Dir = dir
		// Reading (status) takes no lock, so it never makes a write fail.
		cmd.Env = append(clienv.Base(), "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0", "LC_ALL=C", "GIT_OPTIONAL_LOCKS=0")
		var out, errb bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &errb
		err := cmd.Run()
		if err == nil {
			return out.String(), nil
		}
		// Another git (an editor's) holds the index for a moment: wait.
		if strings.Contains(errb.String(), "index.lock") && try < 20 && ctx.Err() == nil {
			time.Sleep(100 * time.Millisecond)
			continue
		}
		return out.String(), fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(errb.String()))
	}
}

// identity is used when the person has no git identity of their own.
func identity(ctx context.Context, dir string) []string {
	if out, err := git(ctx, dir, "config", "user.email"); err == nil && strings.TrimSpace(out) != "" {
		return nil
	}
	return []string{"-c", "user.name=Vicent", "-c", "user.email=vicent@localhost"}
}

// IsRepo reports whether dir is the top of a git repository.
func IsRepo(dir string) bool {
	st, err := os.Stat(filepath.Join(dir, ".git"))
	return err == nil && st.IsDir()
}

// Init makes dir a repository with everything in it committed.
func Init(ctx context.Context, dir, msg string) (string, error) {
	if !IsRepo(dir) {
		if _, err := git(ctx, dir, "init", "-q", "-b", "main"); err != nil {
			return "", err
		}
	}
	return Commit(ctx, dir, msg, "")
}

// Commit stages everything and commits it. It returns the commit, or ""
// when there was nothing to commit.
func Commit(ctx context.Context, dir, subject, body string) (string, error) {
	if _, err := git(ctx, dir, "add", "-A"); err != nil {
		return "", err
	}
	if out, err := git(ctx, dir, "status", "--porcelain"); err != nil {
		return "", err
	} else if strings.TrimSpace(out) == "" {
		return "", nil
	}
	msg := Prefix + oneLine(subject, 72)
	if body = strings.TrimSpace(body); body != "" {
		msg += "\n\n" + body
	}
	args := append(identity(ctx, dir), "commit", "-q", "--no-verify", "-F", "-")
	cmd := exec.CommandContext(ctx, "git", append([]string{"-c", "core.hooksPath=" + emptyHooks, "-c", "core.fsmonitor=false", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Dir = dir
	cmd.Env = append(clienv.Base(), "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0")
	cmd.Stdin = strings.NewReader(msg)
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("git commit: %w: %s", err, strings.TrimSpace(string(out)))
	}
	h, err := git(ctx, dir, "rev-parse", "HEAD")
	return strings.TrimSpace(h), err
}

// Changed lists the paths with changes not committed, untracked files
// included (slash-separated, relative to dir).
func Changed(ctx context.Context, dir string) ([]string, error) {
	out, err := git(ctx, dir, "status", "--porcelain", "-z", "--untracked-files=all")
	if err != nil {
		return nil, err
	}
	var paths []string
	fields := strings.Split(out, "\x00")
	for i := 0; i < len(fields); i++ {
		f := fields[i]
		if len(f) < 4 {
			continue
		}
		paths = append(paths, f[3:])
		if f[0] == 'R' || f[0] == 'C' {
			i++ // the old name of a rename follows
		}
	}
	return paths, nil
}

// Amend adds paths to the last commit, keeping its message.
func Amend(ctx context.Context, dir string, paths ...string) error {
	if _, err := git(ctx, dir, append([]string{"add", "--"}, paths...)...); err != nil {
		return err
	}
	_, err := git(ctx, dir, append(identity(ctx, dir), "commit", "-q", "--no-verify", "--amend", "--no-edit")...)
	return err
}

// Dirty reports whether the working tree has changes not committed.
func Dirty(ctx context.Context, dir string) (bool, error) {
	out, err := git(ctx, dir, "status", "--porcelain")
	return strings.TrimSpace(out) != "", err
}

// Entry is one change in the history.
type Entry struct {
	Commit  string    `json:"commit"`
	Subject string    `json:"subject"`
	When    time.Time `json:"when"`
	// Vicent: made by Vicent (an agent's request, an undo, a direct edit).
	Vicent bool `json:"vicent"`
	// Undone: a later commit reverted this one.
	Undone bool `json:"undone"`
	// Revert: this commit undoes Of.
	Of string `json:"of,omitempty"`
}

// Log lists the latest n commits, newest first.
func Log(ctx context.Context, dir string, n int) ([]Entry, error) {
	out, err := git(ctx, dir, "log", fmt.Sprintf("-n%d", n), "--format=%H%x1f%ct%x1f%s%x1f%b%x1e")
	if err != nil {
		if strings.Contains(err.Error(), "does not have any commits") {
			return []Entry{}, nil
		}
		return nil, err
	}
	var list []Entry
	undone := map[string]bool{}
	for _, rec := range strings.Split(out, "\x1e") {
		rec = strings.TrimSpace(rec)
		if rec == "" {
			continue
		}
		f := strings.SplitN(rec, "\x1f", 4)
		if len(f) < 3 {
			continue
		}
		var sec int64
		fmt.Sscan(f[1], &sec)
		e := Entry{Commit: f[0], Subject: f[2], When: time.Unix(sec, 0).UTC(), Vicent: strings.HasPrefix(f[2], Prefix)}
		if len(f) == 4 {
			if i := strings.Index(f[3], "This reverts commit "); i >= 0 {
				rest := f[3][i+len("This reverts commit "):]
				if len(rest) >= 40 {
					e.Of = rest[:40]
				}
			}
		}
		list = append(list, e)
	}
	// Newest first: a revert seen marks what it reverted, unless it was
	// itself reverted (redo) before.
	for _, e := range list {
		if e.Of != "" && !undone[e.Commit] {
			undone[e.Of] = true
		}
	}
	for i := range list {
		list[i].Undone = undone[list[i].Commit]
	}
	if list == nil {
		list = []Entry{}
	}
	return list, nil
}

// Revert undoes one commit with a new commit; nothing is ever lost, and
// undoing the undo brings the change back.
func Revert(ctx context.Context, dir, commit string) (string, error) {
	if len(commit) != 40 || strings.Trim(commit, "0123456789abcdef") != "" {
		return "", errors.New("not a commit id")
	}
	if dirty, err := Dirty(ctx, dir); err != nil {
		return "", err
	} else if dirty {
		return "", errors.New("there are changes not saved in a commit yet; wait for the agent to finish")
	}
	subject, err := git(ctx, dir, "log", "-n1", "--format=%s", commit)
	if err != nil {
		return "", err
	}
	subject = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(subject), Prefix))
	args := append(identity(ctx, dir), "revert", "--no-edit", "--no-commit", commit)
	if _, err := git(ctx, dir, args...); err != nil {
		_, _ = git(ctx, dir, "revert", "--abort")
		_, _ = git(ctx, dir, "reset", "-q", "--hard", "HEAD")
		if strings.Contains(err.Error(), "conflict") || strings.Contains(err.Error(), "could not revert") {
			return "", ErrConflict
		}
		return "", err
	}
	word := "Undo"
	if strings.HasPrefix(subject, "Undo ") {
		word = "Redo"
		subject = strings.TrimPrefix(subject, "Undo ")
	}
	return Commit(ctx, dir, word+" "+quote(subject), "This reverts commit "+commit+".")
}

func quote(s string) string {
	if strings.HasPrefix(s, "“") {
		return s
	}
	return "“" + s + "”"
}

func oneLine(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > max {
		return string(r[:max-1]) + "…"
	}
	if s == "" {
		return "change"
	}
	return s
}

// Guard is a fingerprint of what in .git can run programs.
type Guard string

// Snapshot takes the fingerprint of dir's .git.
func Snapshot(dir string) (Guard, error) {
	h := sha256.New()
	g := filepath.Join(dir, ".git")
	for _, sub := range []string{"config", "hooks", "info", "commondir", "objects/info/alternates"} {
		root := filepath.Join(g, sub)
		err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			if err != nil {
				return err
			}
			info, err := os.Lstat(p)
			if err != nil {
				return err
			}
			fmt.Fprintf(h, "%s\x00%o\x00", strings.TrimPrefix(p, g), info.Mode())
			if info.Mode().IsRegular() {
				b, err := os.ReadFile(p)
				if err != nil {
					return err
				}
				h.Write(b)
			} else if info.Mode()&os.ModeSymlink != 0 {
				t, _ := os.Readlink(p)
				h.Write([]byte(t))
			}
			h.Write([]byte{0})
			return nil
		})
		if err != nil {
			return "", err
		}
	}
	return Guard(hex.EncodeToString(h.Sum(nil))), nil
}

// Check compares dir's .git with the fingerprint taken before.
func (g Guard) Check(dir string) error {
	now, err := Snapshot(dir)
	if err != nil {
		return err
	}
	if now != g {
		return ErrTampered
	}
	return nil
}

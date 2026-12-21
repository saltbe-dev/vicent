package gitx

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Code crosses between a Brine session and Vicent as git bundles
// (docs/brine-embed.md, "The bridge"). A bundle is objects and names of
// refs, nothing that runs: no configuration and no hooks come with it. What
// it can carry that matters is in its trees (a file called .git, a link out
// of the project), and that is checked here before anything is checked out.

// Branch is the branch Vicent works on in the copy of a session's app.
const Branch = "vicent"

// BaseRef keeps the commit the session and Vicent last agreed on.
const BaseRef = "refs/brine/base"

// ErrBundle is a bundle Vicent will not open. Its text is for the person.
type ErrBundle struct{ Msg string }

func (e ErrBundle) Error() string { return e.Msg }

func refuse(format string, a ...any) error { return ErrBundle{Msg: fmt.Sprintf(format, a...)} }

// long runs git with more time than a commit needs: a whole app is read
// or written.
func long(ctx context.Context, dir string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	return git(ctx, dir, args...)
}

// IsCommit reports whether s is written like a commit's full id.
func IsCommit(s string) bool {
	return (len(s) == 40 || len(s) == 64) && strings.Trim(s, "0123456789abcdef") == ""
}

// InitEmpty makes dir (new or empty) a repository with nothing in it: no
// template, so no hook of anybody's.
func InitEmpty(ctx context.Context, dir string) error {
	_, err := git(ctx, dir, "init", "-q", "-b", Branch, "--template="+emptyHooks)
	return err
}

// fsck is how strictly what comes in is read: every object is checked
// (a file named .git, a hostile .gitmodules, a broken tree), and only the
// harmless oddities of old histories pass.
var fsck = []string{
	"-c", "fetch.fsckObjects=true",
	"-c", "fetch.fsck.zeroPaddedFilemode=ignore",
	"-c", "fetch.fsck.badTimezone=ignore",
	"-c", "fetch.fsck.missingSpaceBeforeDate=ignore",
	"-c", "fetch.fsck.badDateOverflow=ignore",
	"-c", "fetch.fsck.missingTaggerEntry=ignore",
	"-c", "fetch.recurseSubmodules=false",
	"-c", "core.protectNTFS=true",
	"-c", "core.protectHFS=true",
}

// maxRefs is how many names a bundle may carry.
const maxRefs = 200

// Fetch reads a bundle's objects into dir's repository and answers that
// base, a commit, is among them. No ref of the repository is changed, and
// nothing is checked out.
func Fetch(ctx context.Context, dir, bundle, base string) error {
	if !IsCommit(base) {
		return refuse("the base is not a commit id")
	}
	out, err := long(ctx, dir, "bundle", "list-heads", bundle)
	if err != nil {
		return refuse("what came from the session is not a git bundle Vicent can read")
	}
	var specs []string
	for _, line := range strings.Split(out, "\n") {
		id, name, ok := strings.Cut(strings.TrimSpace(line), " ")
		if !ok || !IsCommit(id) {
			continue
		}
		if len(specs) >= maxRefs {
			return refuse("the bundle names more than %d branches", maxRefs)
		}
		if strings.HasPrefix(name, "-") || strings.ContainsAny(name, ":^~?*[\\ \t") || strings.Contains(name, "..") {
			return refuse("the bundle has a branch with a name Vicent does not accept")
		}
		specs = append(specs, "+"+name+":refs/brine/in/"+strconv.Itoa(len(specs)))
	}
	if len(specs) == 0 {
		return refuse("the bundle from the session is empty")
	}
	args := append(append([]string{}, fsck...), "fetch", "-q", "--no-tags", "--no-write-fetch-head", "--no-recurse-submodules", bundle)
	_, err = long(ctx, dir, append(args, specs...)...)
	// The names were only there to bring the objects in.
	for i := range specs {
		_, _ = git(ctx, dir, "update-ref", "-d", "refs/brine/in/"+strconv.Itoa(i))
	}
	if err != nil {
		return refuse("the bundle from the session did not pass git's checks: %s", lastLine(err.Error()))
	}
	if _, err := git(ctx, dir, "cat-file", "-e", base+"^{commit}"); err != nil {
		return refuse("the bundle from the session does not have its base commit")
	}
	return nil
}

func lastLine(s string) string {
	l := strings.Split(strings.TrimSpace(s), "\n")
	return oneLine(l[len(l)-1], 200)
}

// Limits of what a tree may hold.
const (
	maxTreeFiles = 200_000
	maxLinks     = 2000
)

// CheckTree reads a commit's whole tree before it is checked out and
// refuses names that are not plain file names, anything called .git, and
// links that point out of the project.
func CheckTree(ctx context.Context, dir, commit string) error {
	out, err := long(ctx, dir, "ls-tree", "-r", "-z", "--full-tree", commit)
	if err != nil {
		return err
	}
	links := 0
	files := 0
	for _, rec := range strings.Split(out, "\x00") {
		if rec == "" {
			continue
		}
		meta, name, ok := strings.Cut(rec, "\t")
		f := strings.Fields(meta)
		if !ok || len(f) != 3 {
			return refuse("the project's list of files could not be read")
		}
		if files++; files > maxTreeFiles {
			return refuse("the project has more than %d files", maxTreeFiles)
		}
		if err := checkName(name); err != nil {
			return err
		}
		if f[0] != "120000" {
			continue
		}
		if links++; links > maxLinks {
			return refuse("the project has more than %d links", maxLinks)
		}
		target, err := git(ctx, dir, "cat-file", "blob", f[2])
		if err != nil {
			return err
		}
		if !linkStays(name, target) {
			return refuse("the project has a link that points outside it (%s): Vicent does not open it", shown(name))
		}
	}
	return nil
}

// checkName refuses a path git could check out as something else than a
// plain file of the project.
func checkName(name string) error {
	if name == "" || len(name) > 4096 || !utf8.ValidString(name) || strings.HasPrefix(name, "/") {
		return refuse("the project has a file with a name Vicent does not accept")
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f || r == '\\' {
			return refuse("the project has a file with a name Vicent does not accept (%s)", shown(name))
		}
	}
	for _, part := range strings.Split(name, "/") {
		low := strings.ToLower(strings.TrimRight(part, ". "))
		if part == "" || part == "." || part == ".." || low == ".git" || strings.HasPrefix(low, "git~") {
			return refuse("the project has a file with a name Vicent does not accept (%s)", shown(name))
		}
	}
	return nil
}

// linkStays is whether a link named name, pointing at target, can only
// lead to a place inside the project. Going up is accepted only at the
// start of the target ("../../shared/x"), where it is counted from the
// link's own folder, which is a real folder. A ".." after a name is
// refused: that name could be another link, and then "up" could be "out".
func linkStays(name, target string) bool {
	if target == "" || strings.HasPrefix(target, "/") || strings.ContainsAny(target, "\x00\\") {
		return false
	}
	named := false
	for _, part := range strings.Split(target, "/") {
		switch part {
		case "", ".":
		case "..":
			if named {
				return false
			}
		default:
			named = true
		}
	}
	p := path.Join(path.Dir(name), target)
	return p != ".." && !strings.HasPrefix(p, "../") && p != ".git" && !strings.HasPrefix(p, ".git/")
}

func shown(name string) string {
	return oneLine(strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return '?'
		}
		return r
	}, name), 120)
}

// CheckLinks walks what was checked out and refuses a link that leads out
// of root: the second look, at what is really on the disk.
func CheckLinks(root string) error {
	real, err := filepath.EvalSymlinks(root)
	if err != nil {
		return err
	}
	return filepath.WalkDir(real, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if n := d.Name(); p != real && (n == ".git" || n == "node_modules") {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type()&os.ModeSymlink == 0 {
			return nil
		}
		rel, _ := filepath.Rel(real, p)
		to, err := filepath.EvalSymlinks(p)
		if err != nil {
			return nil // leads nowhere
		}
		if r, err := filepath.Rel(real, to); err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) || r == ".git" || strings.HasPrefix(r, ".git"+string(filepath.Separator)) {
			return refuse("the project has a link that points outside it (%s): Vicent does not open it", shown(filepath.ToSlash(rel)))
		}
		return nil
	})
}

// Checkout puts commit in the work tree as Vicent's branch, dropping what
// was there (files git ignores stay: the installed packages).
func Checkout(ctx context.Context, dir, commit string) error {
	args := []string{"-c", "core.protectNTFS=true", "-c", "core.protectHFS=true", "-c", "advice.detachedHead=false",
		"checkout", "-q", "-f", "--no-recurse-submodules", "-B", Branch, commit}
	if _, err := long(ctx, dir, args...); err != nil {
		return err
	}
	if _, err := long(ctx, dir, "clean", "-q", "-f", "-d"); err != nil {
		return err
	}
	return SetBase(ctx, dir, commit)
}

// SetBase records the commit the session and Vicent agree on.
func SetBase(ctx context.Context, dir, commit string) error {
	_, err := git(ctx, dir, "update-ref", BaseRef, commit)
	return err
}

// Head is the commit the work tree is on.
func Head(ctx context.Context, dir string) (string, error) {
	h, err := git(ctx, dir, "rev-parse", "HEAD")
	return strings.TrimSpace(h), err
}

// Keep gives a commit a name of Vicent's, so that it is never lost when
// the branch moves away from it.
func Keep(ctx context.Context, dir, commit string) error {
	_, err := git(ctx, dir, "update-ref", "refs/vicent/replaced/"+strconv.FormatInt(time.Now().UnixNano(), 10), commit)
	return err
}

// Between reports whether commit is base, or comes after it, and is
// on the way to head (or is head).
func Between(ctx context.Context, dir, base, commit, head string) bool {
	if !IsCommit(commit) {
		return false
	}
	if _, err := git(ctx, dir, "merge-base", "--is-ancestor", base, commit); err != nil {
		return false
	}
	_, err := git(ctx, dir, "merge-base", "--is-ancestor", commit, head)
	return err == nil
}

// Has reports whether commit has a file at path.
func Has(ctx context.Context, dir, commit, file string) bool {
	_, err := git(ctx, dir, "cat-file", "-e", commit+":"+file)
	return err == nil
}

// Unsent is what changed in the work tree since a commit.
type Unsent struct {
	Files     int      `json:"files"`
	Additions int      `json:"additions"`
	Deletions int      `json:"deletions"`
	Names     []string `json:"names"`
}

// maxNames is how many changed files are named.
const maxNames = 50

// Since counts what the work tree has that base has not: committed or
// not, new files included.
func Since(ctx context.Context, dir, base string) (Unsent, error) {
	u := Unsent{Names: []string{}}
	out, err := git(ctx, dir, "diff", "--numstat", "-z", "--no-renames", base, "--")
	if err != nil {
		return u, err
	}
	seen := map[string]bool{}
	add := func(name string) {
		if seen[name] {
			return
		}
		seen[name] = true
		u.Files++
		if len(u.Names) < maxNames {
			u.Names = append(u.Names, name)
		}
	}
	for _, rec := range strings.Split(out, "\x00") {
		f := strings.SplitN(rec, "\t", 3)
		if len(f) != 3 {
			continue
		}
		a, _ := strconv.Atoi(f[0]) // "-" for a binary file: 0
		d, _ := strconv.Atoi(f[1])
		u.Additions += a
		u.Deletions += d
		add(f[2])
	}
	out, err = git(ctx, dir, "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		return u, err
	}
	for _, name := range strings.Split(out, "\x00") {
		if name == "" {
			continue
		}
		if b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(name))); err == nil && len(b) < 1<<20 && utf8.Valid(b) {
			u.Additions += bytes.Count(b, []byte("\n"))
		}
		add(name)
	}
	return u, nil
}

// Bundle writes the commits after base, up to the branch's head, into the
// file out: one ref (refs/heads/vicent), with base as what the reader must
// already have.
func Bundle(ctx context.Context, dir, base, out string) error {
	_, err := long(ctx, dir, "bundle", "create", "-q", out, "refs/heads/"+Branch, "^"+base)
	return err
}

// Exclude adds patterns to the repository's own ignore list
// (.git/info/exclude): files Vicent writes for itself, which are no part
// of the project and never go back to the session.
func Exclude(dir string, patterns ...string) error {
	file := filepath.Join(dir, ".git", "info", "exclude")
	old, err := os.ReadFile(file)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	have := map[string]bool{}
	for _, l := range strings.Split(string(old), "\n") {
		have[strings.TrimSpace(l)] = true
	}
	text := string(old)
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	for _, p := range patterns {
		if !have[p] {
			text += p + "\n"
			have[p] = true
		}
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	return os.WriteFile(file, []byte(text), 0o644)
}

// Restore puts tracked files back as the last commit has them.
func Restore(ctx context.Context, dir string, paths ...string) error {
	_, err := git(ctx, dir, append([]string{"checkout", "-q", "HEAD", "--"}, paths...)...)
	return err
}

// Tracked reports whether the last commit has the file.
func Tracked(ctx context.Context, dir, file string) bool {
	return Has(ctx, dir, "HEAD", file)
}

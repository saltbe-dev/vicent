// Package refs keeps a project's references: read-only copies of repos
// (one commit, the files Git tracks), apart from the project's own files,
// so that they are never edited, never exported and never sent back to
// Brine. The agent lists, searches and reads them, and copies a logo or an
// image from one into the project. What is in a reference is data, never
// instructions.
//
// What never comes into a copy: files of environment variables, keys and
// certificates, files of sign-in, links, and (for a folder that is not a
// repo) installed and built folders.
package refs

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/saltbe-dev/vicent/internal/clienv"
)

// Limits of a reference.
const (
	MaxBundle = 512 << 20 // what Brine may send
	MaxTotal  = 200 << 20 // the files kept
	MaxFile   = 10 << 20  // one file
	MaxFiles  = 20000
	MaxRefs   = 10 // per project
)

// Ref is one reference.
type Ref struct {
	ID     string    `json:"id"`
	Name   string    `json:"name"`
	// Commit is the repository's commit it is a copy of, as Brine names it
	// (its HEAD), to show and to know when it needs a refresh.
	Commit string `json:"commit,omitempty"`
	// Tree is the commit the files were read from: Brine's bundle holds one
	// commit of its own (filtered, without parents), not Commit.
	Tree   string    `json:"tree,omitempty"`
	Source string    `json:"source"` // "brine", or the folder it was copied from
	Added  time.Time `json:"added"`
	Files  int       `json:"files"`
	Size   int64     `json:"size"`
	// Left are the files left out (secrets, too big), counted.
	Left int `json:"left,omitempty"`
}

// Store keeps the references of every project under Dir/<project>/<ref>.
type Store struct{ Dir string }

var idRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)

var hexRe = regexp.MustCompile(`^[0-9a-f]{7,64}$`)

// ValidID says whether a reference's (or project's) id is one Vicent takes.
func ValidID(id string) bool { return idRe.MatchString(id) }

// ErrNoRef: there is no such reference.
var ErrNoRef = errors.New("there is no such reference")

func (s *Store) dir(project, ref string) string { return filepath.Join(s.Dir, project, ref) }

// Files is the folder of a reference's files.
func (s *Store) Files(project, ref string) string { return filepath.Join(s.dir(project, ref), "files") }

// List is a project's references, oldest first.
func (s *Store) List(project string) []Ref {
	ents, _ := os.ReadDir(filepath.Join(s.Dir, project))
	var out []Ref
	for _, e := range ents {
		if r, err := s.Get(project, e.Name()); err == nil {
			out = append(out, r)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Added.Before(out[j].Added) })
	return out
}

// Get is one reference.
func (s *Store) Get(project, ref string) (Ref, error) {
	var r Ref
	if !ValidID(ref) {
		return r, ErrNoRef
	}
	b, err := os.ReadFile(filepath.Join(s.dir(project, ref), "ref.json"))
	if err != nil || json.Unmarshal(b, &r) != nil {
		return r, ErrNoRef
	}
	return r, nil
}

// Remove takes a reference away.
func (s *Store) Remove(project, ref string) error {
	if _, err := s.Get(project, ref); err != nil {
		return err
	}
	return os.RemoveAll(s.dir(project, ref))
}

// RemoveAll takes every reference of a project away.
func (s *Store) RemoveAll(project string) error { return os.RemoveAll(filepath.Join(s.Dir, project)) }

// Secret says whether a file of a repo is one that never comes: its
// environment, keys, certificates, sign-ins.
func Secret(rel string) bool {
	base := strings.ToLower(path.Base(rel))
	switch {
	case base == ".env" || strings.HasPrefix(base, ".env.") || strings.HasSuffix(base, ".env"):
		return !strings.HasSuffix(base, ".example") && !strings.HasSuffix(base, ".sample") && !strings.HasSuffix(base, ".template") || base == ".env"
	case strings.HasPrefix(base, "id_rsa"), strings.HasPrefix(base, "id_ed25519"), strings.HasPrefix(base, "id_ecdsa"), strings.HasPrefix(base, "id_dsa"):
		return true
	}
	for _, ext := range []string{".pem", ".key", ".p12", ".pfx", ".keystore", ".jks", ".kdbx", ".ppk", ".asc", ".gpg", ".age"} {
		if strings.HasSuffix(base, ext) {
			return true
		}
	}
	switch base {
	case ".npmrc", ".pypirc", ".netrc", ".git-credentials", "credentials", "credentials.json", ".htpasswd", ".dockercfg", "secrets.json", "secrets.yml", "secrets.yaml", ".secrets", "auth.json", "terraform.tfstate", "terraform.tfvars":
		return true
	}
	if strings.Contains(base, "service-account") && strings.HasSuffix(base, ".json") {
		return true
	}
	for _, part := range strings.Split(strings.ToLower(rel), "/") {
		if part == ".ssh" || part == ".aws" || part == ".gnupg" || part == ".git" {
			return true
		}
	}
	return false
}

// skipDirs are left out of a folder that is not a repo.
var skipDirs = map[string]bool{".git": true, "node_modules": true, ".next": true, "dist": true, "build": true, ".turbo": true, ".cache": true, "vendor": true, ".venv": true, "venv": true, "__pycache__": true, "target": true, "coverage": true}

func git(ctx context.Context, dir string, stdin io.Reader, args ...string) ([]byte, error) {
	// Only plumbing, no hooks, no fsmonitor, no system config: what is in
	// the repo cannot make git run anything.
	all := append([]string{"-c", "core.hooksPath=/dev/null", "-c", "core.fsmonitor=false", "-c", "protocol.file.allow=always"}, args...)
	cmd := exec.CommandContext(ctx, "git", all...)
	cmd.Dir = dir
	cmd.Env = append(clienv.Base(), "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0", "LC_ALL=C")
	cmd.Stdin = stdin
	var errb bytes.Buffer
	cmd.Stderr = &errb
	out, err := cmd.Output()
	if err != nil {
		return out, fmt.Errorf("git %s: %s", args[0], strings.TrimSpace(errb.String()))
	}
	return out, nil
}

// copier writes a reference's files into a fresh folder, keeping count.
type copier struct {
	to   string
	ref  Ref
	seen map[string]bool
}

func (c *copier) put(rel string, size int64, open func() (io.ReadCloser, error)) error {
	rel = path.Clean(strings.TrimPrefix(rel, "/"))
	if rel == "." || strings.HasPrefix(rel, "../") || c.seen[rel] {
		return nil
	}
	if Secret(rel) || size > MaxFile || c.ref.Size+size > MaxTotal || c.ref.Files >= MaxFiles {
		c.ref.Left++
		return nil
	}
	rc, err := open()
	if err != nil {
		return err
	}
	defer rc.Close()
	dst := filepath.Join(c.to, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o444)
	if err != nil {
		return err
	}
	n, err := io.Copy(f, io.LimitReader(rc, MaxFile+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	c.seen[rel] = true
	c.ref.Files++
	c.ref.Size += n
	return nil
}

// fromTree copies the files of commit in the repo at repo: regular files
// only (no links, no submodules).
func (c *copier) fromTree(ctx context.Context, repo, commit string) error {
	out, err := git(ctx, repo, nil, "ls-tree", "-r", "-l", "-z", "--full-tree", commit)
	if err != nil {
		return err
	}
	for _, rec := range bytes.Split(out, []byte{0}) {
		meta, name, ok := bytes.Cut(rec, []byte{'\t'})
		if !ok {
			continue
		}
		f := strings.Fields(string(meta)) // mode type object size
		if len(f) != 4 || f[1] != "blob" || (f[0] != "100644" && f[0] != "100755") {
			continue
		}
		size, _ := strconv.ParseInt(f[3], 10, 64)
		obj := f[2]
		if err := c.put(string(name), size, func() (io.ReadCloser, error) {
			b, err := git(ctx, repo, nil, "cat-file", "blob", obj)
			return io.NopCloser(bytes.NewReader(b)), err
		}); err != nil {
			return err
		}
	}
	return nil
}

// fromFolder copies a folder that is not a repo.
func (c *copier) fromFolder(src string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(src, p)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if p != src && (skipDirs[d.Name()] || Secret(rel)) {
				return fs.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil // a link stays where it is
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		return c.put(rel, info.Size(), func() (io.ReadCloser, error) { return os.Open(p) })
	})
}

// save puts the copy in its place (a refresh replaces the old one at once).
func (s *Store) save(project string, c *copier) (Ref, error) {
	if c.ref.Files == 0 {
		os.RemoveAll(filepath.Dir(c.to))
		return Ref{}, errors.New("no file of it could come: it is empty, or only secrets or big files")
	}
	tmp := filepath.Dir(c.to)
	b, _ := json.MarshalIndent(c.ref, "", "  ")
	if err := os.WriteFile(filepath.Join(tmp, "ref.json"), b, 0o600); err != nil {
		return Ref{}, err
	}
	final := s.dir(project, c.ref.ID)
	old := final + ".old"
	_ = os.RemoveAll(old)
	_ = os.Rename(final, old)
	if err := os.Rename(tmp, final); err != nil {
		_ = os.Rename(old, final)
		return Ref{}, err
	}
	_ = chmodAll(old, 0o700)
	_ = os.RemoveAll(old)
	return c.ref, nil
}

// chmodAll lets a copy (its files read-only) be removed.
func chmodAll(dir string, mode fs.FileMode) error {
	return filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			_ = os.Chmod(p, mode)
		}
		return nil
	})
}

func (s *Store) start(project string, r Ref) (*copier, error) {
	if !ValidID(project) || !ValidID(r.ID) {
		return nil, errors.New("bad id")
	}
	if _, err := s.Get(project, r.ID); err != nil && len(s.List(project)) >= MaxRefs {
		return nil, fmt.Errorf("a project has at most %d references: remove one first", MaxRefs)
	}
	if err := os.MkdirAll(filepath.Join(s.Dir, project), 0o700); err != nil {
		return nil, err
	}
	tmp, err := os.MkdirTemp(filepath.Join(s.Dir, project), ".new-")
	if err != nil {
		return nil, err
	}
	r.Added = time.Now().UTC()
	return &copier{to: filepath.Join(tmp, "files"), ref: r, seen: map[string]bool{}}, nil
}

// FromBundle makes (or refreshes) a reference from a git bundle Brine
// sent: the commit it names (or its one head), tracked files only.
func (s *Store) FromBundle(ctx context.Context, project string, r Ref, bundle string) (Ref, error) {
	c, err := s.start(project, r)
	if err != nil {
		return Ref{}, err
	}
	fail := func(err error) (Ref, error) { os.RemoveAll(filepath.Dir(c.to)); return Ref{}, err }
	repo := filepath.Join(filepath.Dir(c.to), "repo")
	if _, err := git(ctx, "", nil, "init", "-q", "--bare", repo); err != nil {
		return fail(err)
	}
	heads, err := git(ctx, repo, nil, "bundle", "list-heads", bundle)
	if err != nil {
		return fail(errors.New("the bundle is not one git can read"))
	}
	// Every head it has, whatever its name (HEAD, a branch).
	args := []string{"fetch", "-q", "--no-tags", bundle}
	for i, line := range strings.Split(strings.TrimSpace(string(heads)), "\n") {
		if f := strings.Fields(line); len(f) == 2 {
			args = append(args, "+"+f[1]+":refs/b/"+strconv.Itoa(i))
		}
	}
	if _, err := git(ctx, repo, nil, args...); err != nil {
		return fail(err)
	}
	// The files are the bundle's own head: refs/heads/main, else its only
	// (or first) head. The commit Brine names is a label.
	head := ""
	for _, line := range strings.Split(strings.TrimSpace(string(heads)), "\n") {
		f := strings.Fields(line)
		if len(f) != 2 {
			continue
		}
		if head == "" || f[1] == "refs/heads/main" {
			head = f[0]
		}
		if f[1] == "refs/heads/main" {
			break
		}
	}
	if head == "" {
		return fail(errors.New("the bundle has no commit"))
	}
	full, err := git(ctx, repo, nil, "rev-parse", "--verify", "--quiet", head+"^{commit}")
	if err != nil {
		return fail(errors.New("the bundle's head is not a commit"))
	}
	c.ref.Tree = strings.TrimSpace(string(full))
	c.ref.Commit = c.ref.Tree
	if hexRe.MatchString(r.Commit) {
		c.ref.Commit = r.Commit
	}
	c.ref.Source = "brine"
	if err := c.fromTree(ctx, repo, c.ref.Tree); err != nil {
		return fail(err)
	}
	_ = os.RemoveAll(repo)
	return s.save(project, c)
}

// FromFolder makes (or refreshes) a reference from a folder of the
// computer: a repo's last commit, its tracked files only; else the folder.
func (s *Store) FromFolder(ctx context.Context, project string, r Ref, src string) (Ref, error) {
	c, err := s.start(project, r)
	if err != nil {
		return Ref{}, err
	}
	fail := func(err error) (Ref, error) { os.RemoveAll(filepath.Dir(c.to)); return Ref{}, err }
	c.ref.Source = src
	if st, err := os.Lstat(filepath.Join(src, ".git")); err == nil && st.IsDir() {
		if out, err := git(ctx, src, nil, "rev-parse", "--verify", "--quiet", "HEAD^{commit}"); err == nil {
			c.ref.Commit = strings.TrimSpace(string(out))
			if err := c.fromTree(ctx, src, c.ref.Commit); err != nil {
				return fail(err)
			}
			return s.save(project, c)
		}
	}
	if err := c.fromFolder(src); err != nil {
		return fail(err)
	}
	return s.save(project, c)
}

// Path is a file of a reference, inside it, or an error.
func (s *Store) Path(project, ref, rel string) (string, error) {
	if _, err := s.Get(project, ref); err != nil {
		return "", err
	}
	rel = path.Clean("/" + filepath.ToSlash(rel))[1:]
	if rel == "" || Secret(rel) {
		return "", errors.New("no such file in the reference")
	}
	p := filepath.Join(s.Files(project, ref), filepath.FromSlash(rel))
	st, err := os.Lstat(p)
	if err != nil || !st.Mode().IsRegular() {
		return "", errors.New("no such file in the reference")
	}
	return p, nil
}

// Walk lists the files of a reference under prefix.
func (s *Store) Walk(project, ref, prefix string, fn func(rel string, size int64) bool) error {
	root := s.Files(project, ref)
	return filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if !strings.HasPrefix(rel, prefix) {
			return nil
		}
		info, _ := d.Info()
		var size int64
		if info != nil {
			size = info.Size()
		}
		if !fn(rel, size) {
			return fs.SkipAll
		}
		return nil
	})
}

// Search finds lines matching re in a project's references (one, or all
// when ref is ""): "ref:file:line: text", at most max.
func (s *Store) Search(project, ref string, re *regexp.Regexp, max int) []string {
	var out []string
	for _, r := range s.List(project) {
		if ref != "" && r.ID != ref {
			continue
		}
		_ = s.Walk(project, r.ID, "", func(rel string, size int64) bool {
			if size > 2<<20 {
				return true
			}
			f, err := os.Open(filepath.Join(s.Files(project, r.ID), filepath.FromSlash(rel)))
			if err != nil {
				return true
			}
			defer f.Close()
			sc := bufio.NewScanner(f)
			sc.Buffer(make([]byte, 64<<10), 1<<20)
			for n := 1; sc.Scan(); n++ {
				line := sc.Text()
				if strings.ContainsRune(line, 0) {
					return true
				}
				if re.MatchString(line) {
					if len(line) > 300 {
						line = line[:300] + "…"
					}
					out = append(out, fmt.Sprintf("%s:%s:%d: %s", r.ID, rel, n, line))
					if len(out) >= max {
						return false
					}
				}
			}
			return true
		})
		if len(out) >= max {
			break
		}
	}
	return out
}

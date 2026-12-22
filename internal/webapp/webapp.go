// Package webapp looks at a web app Vicent did not make (a Vite, Next.js
// or Astro app, alone or in a folder of a larger repository) and works out
// how to install its packages and start its dev server on a port Vicent
// picks, without changing any of its files.
package webapp

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// Port stands in a command for the port Vicent picks.
const Port = "{port}"

// Kinds of app.
const (
	Vite    = "vite"
	Next    = "next"
	Astro   = "astro"
	Nuxt    = "nuxt"
	CRA     = "react-scripts"
	Angular = "angular"
	// Static is a site of plain files (an index.html, no package.json),
	// served by Vite run through npx: nothing is installed or written in it.
	Static = "static"
	Other  = ""
)

// App is how one app is installed and started.
type App struct {
	// Kind is the tool that serves it ("" when Vicent does not know it).
	Kind string
	// Label is the tool's name for a person ("Next.js").
	Label string
	// Manager is the package manager its lockfile is of.
	Manager string
	// InstallDir is where the packages are installed: the folder of the
	// lockfile, the app's own or one above it (a workspace).
	InstallDir string
	// Install are the commands that install the packages, tried in order
	// until one works: first without touching the lockfile.
	Install [][]string
	// Dev starts the dev server; Port is replaced with the port.
	Dev []string
	// Env goes with Dev; Port is replaced in the values too.
	Env []string
	// Wrapped: Dev starts Vite through Vicent's own configuration file
	// (WriteViteConfig), which adds the element positions that make direct
	// edits possible.
	Wrapped bool
	// Lockfiles are the names an install may write.
	Lockfiles []string
	// Site is, for a static site, the folder of dir its index.html is in.
	Site string
}

// ErrNoApp is a folder with neither a package.json nor an index.html.
var ErrNoApp = errors.New("this folder has no web page to open: Vicent opens a site with an index.html, or a web app with a package.json (Vite, Next.js, Astro…)")

// StaticVite is the Vite that serves a static site when Vicent has none
// of its own at hand: the major version of its projects' template.
const StaticVite = "vite@8"

// StaticDirs are the folders, in the order they are looked in, where a
// static site's index.html may be: the app's own folder first.
var StaticDirs = []string{"", "public", "site", "docs", "www", "src"}

// StaticRoot is the folder of dir (relative, "" for dir itself) that holds
// a static site's index.html, when dir has no package.json and one does.
func StaticRoot(dir string) (string, bool) {
	if _, err := os.Stat(filepath.Join(dir, "package.json")); err == nil {
		return "", false
	}
	for _, d := range StaticDirs {
		if fi, err := os.Stat(filepath.Join(dir, d, "index.html")); err == nil && fi.Mode().IsRegular() {
			return d, true
		}
	}
	return "", false
}

// static is the App of a static site whose index.html is in sub of dir.
func static(dir, sub string) App {
	return App{Kind: Static, Label: labels[Static], Manager: "npm", InstallDir: dir, Site: sub, Dev: StaticDev(sub, ""), Env: []string{"BROWSER=none"}}
}

// StaticDev starts Vite on a static site whose index.html is in sub: the
// Vite at vite (its bin/vite.js) when Vicent has one, else one fetched by
// npx. Vite's cache (node_modules/.vite) is kept out of git by the caller.
func StaticDev(sub, vite string) []string {
	dev := []string{"npx", "--yes", StaticVite}
	if vite != "" {
		dev = []string{"node", vite}
	}
	if sub != "" {
		dev = append(dev, sub)
	}
	return append(dev, "--port", Port, "--strictPort", "--host", "127.0.0.1")
}

// FindVite is the newest Vite installed in one of dirs (the folders of
// Vicent's own projects), as the path of its bin/vite.js; "" when none is.
func FindVite(dirs ...string) string {
	best, bestV := "", []int(nil)
	for _, d := range dirs {
		pkg := filepath.Join(d, "node_modules", "vite")
		bin := filepath.Join(pkg, "bin", "vite.js")
		if fi, err := os.Stat(bin); err != nil || !fi.Mode().IsRegular() {
			continue
		}
		var m struct {
			Version string `json:"version"`
		}
		b, err := os.ReadFile(filepath.Join(pkg, "package.json"))
		if err != nil || json.Unmarshal(b, &m) != nil {
			continue
		}
		v := semver(m.Version)
		if v == nil {
			continue
		}
		if bestV == nil || newer(v, bestV) {
			best, bestV = bin, v
		}
	}
	return best
}

var semverRe = regexp.MustCompile(`^(\d+)\.(\d+)\.(\d+)`)

func semver(s string) []int {
	m := semverRe.FindStringSubmatch(s)
	if m == nil {
		return nil
	}
	v := make([]int, 3)
	for i := range v {
		v[i], _ = strconv.Atoi(m[i+1])
	}
	return v
}

func newer(a, b []int) bool {
	for i := range a {
		if a[i] != b[i] {
			return a[i] > b[i]
		}
	}
	return false
}

// ErrNoScript is an app whose package.json has nothing to start.
var ErrNoScript = errors.New("this app's package.json has no “dev” or “start” script, so Vicent does not know how to start it")

type manifest struct {
	Scripts         map[string]string `json:"scripts"`
	Dependencies    map[string]string `json:"dependencies"`
	DevDependencies map[string]string `json:"devDependencies"`
	PackageManager  string            `json:"packageManager"`
}

func readManifest(dir string) (manifest, error) {
	var m manifest
	b, err := os.ReadFile(filepath.Join(dir, "package.json"))
	if err != nil {
		return m, err
	}
	return m, json.Unmarshal(b, &m)
}

// locks are the lockfiles, in the order they are looked for.
var locks = []struct{ file, manager string }{
	{"pnpm-lock.yaml", "pnpm"},
	{"bun.lock", "bun"},
	{"bun.lockb", "bun"},
	{"yarn.lock", "yarn"},
	{"package-lock.json", "npm"},
	{"npm-shrinkwrap.json", "npm"},
}

// AllLockfiles are the names a package manager's install may write.
var AllLockfiles = []string{"pnpm-lock.yaml", "bun.lock", "bun.lockb", "yarn.lock", "package-lock.json", "npm-shrinkwrap.json"}

var managerRe = regexp.MustCompile(`^(npm|pnpm|yarn|bun)@(\d+\.\d+\.\d+(?:-[0-9A-Za-z.]+)?)`)

// Detect reads the app in dir, a folder of the repository root (or root
// itself).
func Detect(root, dir string) (App, error) {
	m, err := readManifest(dir)
	if errors.Is(err, os.ErrNotExist) {
		if sub, ok := StaticRoot(dir); ok {
			return static(dir, sub), nil
		}
		return App{}, ErrNoApp
	}
	if err != nil {
		return App{}, errors.New("this app's package.json could not be read: " + err.Error())
	}
	a := App{InstallDir: dir, Manager: "npm", Lockfiles: AllLockfiles}
	version := ""
	found := false
	// The lockfile says who installs, and where: here or in a folder above.
	for d := dir; ; d = filepath.Dir(d) {
		for _, l := range locks {
			if _, err := os.Stat(filepath.Join(d, l.file)); err == nil {
				a.Manager, a.InstallDir, found = l.manager, d, true
				break
			}
		}
		if found || d == root || filepath.Dir(d) == d {
			break
		}
	}
	// Without a lockfile, the top of a workspace is still where to install.
	if !found && dir != root {
		if _, err := os.Stat(filepath.Join(root, "package.json")); err == nil {
			a.InstallDir = root
		}
		if _, err := os.Stat(filepath.Join(root, "pnpm-workspace.yaml")); err == nil {
			a.Manager = "pnpm"
		}
	}
	for _, d := range []string{a.InstallDir, dir} {
		if pm, err := readManifest(d); err == nil {
			if mm := managerRe.FindStringSubmatch(pm.PackageManager); mm != nil {
				if !found {
					a.Manager = mm[1]
				}
				if mm[1] == a.Manager {
					version = mm[2]
				}
				break
			}
		}
	}
	lock := found
	run := runner(a.Manager, version)
	switch a.Manager {
	case "pnpm":
		if lock {
			a.Install = append(a.Install, with(run, "install", "--frozen-lockfile"))
		}
		a.Install = append(a.Install, with(run, "install", "--no-frozen-lockfile"))
	case "yarn":
		if strings.HasPrefix(version, "1.") || version == "" {
			if lock {
				a.Install = append(a.Install, with(run, "install", "--frozen-lockfile", "--non-interactive"))
			}
			a.Install = append(a.Install, with(run, "install", "--non-interactive"))
		} else {
			a.Install = append(a.Install, with(run, "install", "--immutable"), with(run, "install"))
		}
	case "bun":
		if lock {
			a.Install = append(a.Install, with(run, "install", "--frozen-lockfile"))
		}
		a.Install = append(a.Install, with(run, "install"))
	default:
		if lock {
			a.Install = append(a.Install, with(run, "ci", "--no-audit", "--no-fund"))
		}
		a.Install = append(a.Install, with(run, "install", "--no-audit", "--no-fund"))
	}

	script, text := "", ""
	for _, name := range []string{"dev", "start", "serve", "develop"} {
		if t := strings.TrimSpace(m.Scripts[name]); t != "" {
			script, text = name, t
			break
		}
	}
	if script == "" {
		return a, ErrNoScript
	}
	has := func(dep string) bool {
		_, d := m.Dependencies[dep]
		_, dd := m.DevDependencies[dep]
		return d || dd
	}
	a.Kind = kindOf(text, has)
	a.Label = labels[a.Kind]
	// Flags reach the script through the package manager; npm wants "--"
	// before them, the others pass them on as they are.
	base := with(run, "run", script)
	if a.Manager == "npm" {
		base = append(base, "--")
	}
	local := "127.0.0.1"
	a.Env = []string{"PORT=" + Port, "HOST=" + local, "BROWSER=none"}
	plain := simple(text)
	switch {
	case a.Kind == Vite && plain && !hasFlag(text, "--config", "-c"):
		a.Dev = append(base, "--config", ViteConfig)
		a.Wrapped = true
	case a.Kind == Vite && plain:
		a.Dev = append(base, "--port", Port, "--strictPort", "--host", local)
	case a.Kind == Next && plain:
		a.Dev = append(base, "-p", Port, "-H", local)
	case (a.Kind == Astro || a.Kind == Nuxt || a.Kind == Angular) && plain:
		a.Dev = append(base, "--port", Port, "--host", local)
	default:
		// Not one command Vicent can add to: it gets the port as PORT, and
		// the address it prints is where Vicent looks for it.
		a.Dev = with(run, "run", script)
	}
	return a, nil
}

var labels = map[string]string{Vite: "Vite", Next: "Next.js", Astro: "Astro", Nuxt: "Nuxt", CRA: "Create React App", Angular: "Angular", Static: "Static site"}

var envRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=\S*$`)

// words are a script's own words, without the variables set before them
// and without a "cross-env" in front.
func words(script string) []string {
	f := strings.Fields(script)
	for len(f) > 0 && (envRe.MatchString(f[0]) || f[0] == "cross-env" || f[0] == "dotenv" || f[0] == "--") {
		f = f[1:]
	}
	return f
}

// simple is a script that is one command, so flags added at its end are
// flags of that command.
func simple(script string) bool {
	return !strings.ContainsAny(script, "&|;<>`$()\"'")
}

func hasFlag(script string, flags ...string) bool {
	for _, w := range strings.Fields(script) {
		for _, f := range flags {
			if w == f || strings.HasPrefix(w, f+"=") {
				return true
			}
		}
	}
	return false
}

// kindOf is the tool a script starts, by its first word, else by what the
// app depends on when the script is one command of some other name.
func kindOf(script string, has func(string) bool) string {
	w := words(script)
	if len(w) == 0 {
		return Other
	}
	second := ""
	if len(w) > 1 {
		second = w[1]
	}
	switch filepath.Base(w[0]) {
	case "vite":
		if second == "build" || second == "preview" {
			return Other
		}
		return Vite
	case "next":
		if second == "dev" {
			return Next
		}
		return Other
	case "astro":
		if second == "dev" || second == "start" {
			return Astro
		}
		return Other
	case "nuxt", "nuxi":
		if second == "dev" {
			return Nuxt
		}
		return Other
	case "react-scripts", "craco", "react-app-rewired":
		return CRA
	case "ng":
		if second == "serve" {
			return Angular
		}
		return Other
	case "remix":
		if second == "vite:dev" {
			return Vite
		}
	case "react-router":
		if second == "dev" {
			return Vite
		}
	}
	return Other
}

func with(run []string, more ...string) []string {
	return append(append([]string{}, run...), more...)
}

// look finds a program; a test replaces it.
var look = exec.LookPath

// runner is the package manager's command: its own when it is installed
// where Vicent runs, else fetched by npm for this one use (npx), so an app
// that uses pnpm, yarn or bun still opens where only npm is.
func runner(manager, version string) []string {
	if manager == "npm" {
		return []string{"npm"}
	}
	if _, err := look(manager); err == nil {
		return []string{manager}
	}
	pkg := manager
	switch {
	case manager == "yarn" && version != "" && !strings.HasPrefix(version, "1."):
		pkg = "@yarnpkg/cli-dist@" + version
	case manager == "yarn":
		pkg = "yarn@1"
	case version != "":
		pkg = manager + "@" + version
	}
	return []string{"npx", "--yes", pkg}
}

// Missing says, for a person, that the program a command needs is not
// installed where Vicent runs ("" when it is).
func Missing(cmd []string) string {
	if len(cmd) == 0 {
		return ""
	}
	if _, err := look(cmd[0]); err == nil {
		return ""
	}
	switch cmd[0] {
	case "npm", "npx":
		return "Node.js (with npm) is not installed where Vicent runs, so this app's packages cannot be installed."
	}
	return cmd[0] + " is not installed where Vicent runs, and this app needs it."
}

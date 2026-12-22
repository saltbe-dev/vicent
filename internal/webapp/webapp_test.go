package webapp

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func put(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for f, text := range files {
		p := filepath.Join(dir, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// only: the programs that are installed, for a test.
func only(t *testing.T, have ...string) {
	old := look
	look = func(name string) (string, error) {
		for _, h := range have {
			if h == name {
				return "/bin/" + name, nil
			}
		}
		return "", errors.New("not found")
	}
	t.Cleanup(func() { look = old })
}

func TestDetect(t *testing.T) {
	only(t, "npm", "npx", "pnpm")
	for name, c := range map[string]struct {
		files   map[string]string
		app     string // the app's folder
		kind    string
		dev     string
		install string
		at      string // where it installs
		wrapped bool
	}{
		"vite with npm": {
			files: map[string]string{"package.json": `{"scripts":{"dev":"vite"}}`, "package-lock.json": "{}"},
			kind:  Vite, dev: "npm run dev -- --config node_modules/.vicent/vite.config.mjs", install: "npm ci --no-audit --no-fund", wrapped: true,
		},
		"vite with its own config flag": {
			files: map[string]string{"package.json": `{"scripts":{"dev":"vite --config vite.dev.ts"}}`},
			kind:  Vite, dev: "npm run dev -- --port {port} --strictPort --host 127.0.0.1", install: "npm install --no-audit --no-fund",
		},
		"next with pnpm": {
			files: map[string]string{"package.json": `{"scripts":{"dev":"next dev --turbopack"}}`, "pnpm-lock.yaml": ""},
			kind:  Next, dev: "pnpm run dev -p {port} -H 127.0.0.1", install: "pnpm install --frozen-lockfile",
		},
		"astro with yarn, fetched by npm": {
			files: map[string]string{"package.json": `{"scripts":{"dev":"astro dev"}}`, "yarn.lock": ""},
			kind:  Astro, dev: "npx --yes yarn@1 run dev --port {port} --host 127.0.0.1", install: "npx --yes yarn@1 install --frozen-lockfile --non-interactive",
		},
		"bun at the version the app names": {
			files: map[string]string{"package.json": `{"packageManager":"bun@1.2.3","scripts":{"dev":"vite"}}`, "bun.lock": ""},
			kind:  Vite, dev: "npx --yes bun@1.2.3 run dev --config node_modules/.vicent/vite.config.mjs", install: "npx --yes bun@1.2.3 install --frozen-lockfile", wrapped: true,
		},
		"an app in a pnpm workspace": {
			files: map[string]string{"package.json": `{}`, "pnpm-lock.yaml": "", "pnpm-workspace.yaml": "", "apps/web/package.json": `{"scripts":{"dev":"vite"}}`},
			app:   "apps/web", at: ".", kind: Vite, dev: "pnpm run dev --config node_modules/.vicent/vite.config.mjs", install: "pnpm install --frozen-lockfile", wrapped: true,
		},
		"two commands in one script": {
			files: map[string]string{"package.json": `{"scripts":{"dev":"node api.js & vite"}}`},
			kind:  Other, dev: "npm run dev", install: "npm install --no-audit --no-fund",
		},
		"variables before the command": {
			files: map[string]string{"package.json": `{"scripts":{"dev":"NODE_ENV=development next dev"}}`},
			kind:  Next, dev: "npm run dev -- -p {port} -H 127.0.0.1", install: "npm install --no-audit --no-fund",
		},
		"only a start script": {
			files: map[string]string{"package.json": `{"scripts":{"start":"react-scripts start"}}`},
			kind:  CRA, dev: "npm run start", install: "npm install --no-audit --no-fund",
		},
	} {
		root := t.TempDir()
		put(t, root, c.files)
		dir := filepath.Join(root, filepath.FromSlash(c.app))
		a, err := Detect(root, dir)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		at := dir
		if c.at != "" {
			at = filepath.Join(root, c.at)
		}
		if a.Kind != c.kind || strings.Join(a.Dev, " ") != c.dev || strings.Join(a.Install[0], " ") != c.install || a.InstallDir != at || a.Wrapped != c.wrapped {
			t.Errorf("%s:\n kind %q\n dev %q\n install %q\n at %q wrapped %v", name, a.Kind, strings.Join(a.Dev, " "), strings.Join(a.Install[0], " "), a.InstallDir, a.Wrapped)
		}
		if len(a.Install) < 2 && strings.Contains(c.install, "frozen") {
			t.Errorf("%s: no second way to install", name)
		}
	}
	root := t.TempDir()
	if _, err := Detect(root, root); !errors.Is(err, ErrNoApp) {
		t.Errorf("no package.json: %v", err)
	}
	put(t, root, map[string]string{"package.json": `{"scripts":{"build":"vite build"}}`})
	if _, err := Detect(root, root); !errors.Is(err, ErrNoScript) {
		t.Errorf("nothing to start: %v", err)
	}
}

func TestDetectStatic(t *testing.T) {
	for name, c := range map[string]struct {
		files map[string]string
		dev   string
	}{
		"at the top":   {map[string]string{"index.html": "<h1>Hi</h1>", "assets/site.css": "h1{}"}, "npx --yes " + StaticVite + " --port {port} --strictPort --host 127.0.0.1"},
		"in public":    {map[string]string{"public/index.html": "<h1>Hi</h1>", "README.md": "x"}, "npx --yes " + StaticVite + " public --port {port} --strictPort --host 127.0.0.1"},
		"in docs only": {map[string]string{"docs/index.html": "<h1>Hi</h1>"}, "npx --yes " + StaticVite + " docs --port {port} --strictPort --host 127.0.0.1"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			for f, text := range c.files {
				p := filepath.Join(dir, filepath.FromSlash(f))
				_ = os.MkdirAll(filepath.Dir(p), 0o755)
				if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			a, err := Detect(dir, dir)
			if err != nil || a.Kind != Static || a.Label != "Static site" || len(a.Install) != 0 {
				t.Fatalf("%+v %v", a, err)
			}
			if got := strings.Join(a.Dev, " "); got != c.dev {
				t.Errorf("dev: %s", got)
			}
		})
	}
	// Nothing to open: the error says what would open.
	_, err := Detect(t.TempDir(), t.TempDir())
	if !errors.Is(err, ErrNoApp) || !strings.Contains(err.Error(), "index.html") {
		t.Errorf("an empty folder: %v", err)
	}
}

// A static site is served by the newest Vite Vicent's projects have, and
// by one fetched with npx only when none has one.
func TestStaticVite(t *testing.T) {
	put := func(dir, version string) {
		pkg := filepath.Join(dir, "node_modules", "vite")
		_ = os.MkdirAll(filepath.Join(pkg, "bin"), 0o755)
		_ = os.WriteFile(filepath.Join(pkg, "bin", "vite.js"), []byte("//"), 0o644)
		_ = os.WriteFile(filepath.Join(pkg, "package.json"), []byte(`{"version":"`+version+`"}`), 0o644)
	}
	a, b, c, none := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
	put(a, "8.4.4")
	put(b, "8.10.0")
	put(c, "not a version")
	if got := FindVite(none, a, c, b); got != filepath.Join(b, "node_modules", "vite", "bin", "vite.js") {
		t.Errorf("found %q", got)
	}
	if got := FindVite(none); got != "" {
		t.Errorf("found %q in a folder with none", got)
	}
	if got := strings.Join(StaticDev("public", "/v/bin/vite.js"), " "); got != "node /v/bin/vite.js public --port {port} --strictPort --host 127.0.0.1" {
		t.Errorf("with Vicent's own: %s", got)
	}
	if got := strings.Join(StaticDev("", ""), " "); got != "npx --yes vite@8 --port {port} --strictPort --host 127.0.0.1" {
		t.Errorf("as a last resort: %s", got)
	}
}

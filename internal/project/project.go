// Package project reads and writes a design project's vicent.json: its
// frames (screens, slides, posts), each a page of the project's own app.
package project

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// File is the name of the project file.
const File = "vicent.json"

// Frame is one page on the canvas, shown at its real size.
type Frame struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Path   string `json:"path"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	// X and Y place it on the canvas.
	X int `json:"x"`
	Y int `json:"y"`
}

// Dev is how the project's dev server starts. Vicent sets PORT for it,
// unless Port is fixed.
type Dev struct {
	Command []string `json:"command"`
	Port    int      `json:"port,omitempty"`
}

// Config is vicent.json.
type Config struct {
	Version int    `json:"version"`
	Name    string `json:"name"`
	Dev     Dev    `json:"dev"`
	// FramesDir is where a new frame's page goes (src/frames/<id>.tsx), for
	// projects made from Vicent's template. Empty: frames are only paths.
	FramesDir string  `json:"framesDir,omitempty"`
	Frames    []Frame `json:"frames"`
}

// Preset is a frame size.
type Preset struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

// Presets are the sizes offered for a new frame.
var Presets = []Preset{
	{"phone", "Phone", 390, 844},
	{"tablet", "Tablet", 834, 1194},
	{"desktop", "Desktop", 1440, 900},
	{"slide", "Slide 16:9", 1920, 1080},
	{"portrait", "Instagram post 4:5", 1080, 1350},
	{"post", "Instagram post 1:1", 1080, 1080},
	{"story", "Instagram story 9:16", 1080, 1920},
}

// PresetByID finds a preset.
func PresetByID(id string) (Preset, bool) {
	for _, p := range Presets {
		if p.ID == id {
			return p, true
		}
	}
	return Preset{}, false
}

var (
	idRe   = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)
	pathRe = regexp.MustCompile(`^/[A-Za-z0-9._~!$&'()*+,;=:@%/?#-]*$`)
)

// Errors.
var (
	ErrNoFrame = errors.New("no such frame")
	ErrExists  = errors.New("a frame with this id already exists")
)

// ValidateFrame checks one frame.
func ValidateFrame(f Frame) error {
	switch {
	case !idRe.MatchString(f.ID):
		return fmt.Errorf("frame id %q: use 1-40 lowercase letters, digits and dashes", f.ID)
	case strings.TrimSpace(f.Name) == "" || len(f.Name) > 80:
		return fmt.Errorf("frame %s: the name must have 1-80 characters", f.ID)
	case !pathRe.MatchString(f.Path) || strings.HasPrefix(f.Path, "//") || len(f.Path) > 300:
		return fmt.Errorf("frame %s: the path must start with one / (a page of the project, such as /frames/home)", f.ID)
	case f.Width < 100 || f.Width > 8000 || f.Height < 100 || f.Height > 8000:
		return fmt.Errorf("frame %s: width and height must be between 100 and 8000", f.ID)
	case abs(f.X) > 1_000_000 || abs(f.Y) > 1_000_000:
		return fmt.Errorf("frame %s: position out of range", f.ID)
	}
	return nil
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// Validate checks the whole file.
func (c *Config) Validate() error {
	if c.Version != 1 {
		return fmt.Errorf("%s: unknown version %d", File, c.Version)
	}
	if len(c.Dev.Command) == 0 {
		return fmt.Errorf("%s: dev.command is empty", File)
	}
	if c.Dev.Port < 0 || c.Dev.Port > 65535 {
		return fmt.Errorf("%s: dev.port out of range", File)
	}
	if c.FramesDir != "" && (filepath.IsAbs(c.FramesDir) || strings.Contains(filepath.ToSlash(c.FramesDir), "..")) {
		return fmt.Errorf("%s: framesDir must be a folder inside the project", File)
	}
	if len(c.Frames) > 200 {
		return fmt.Errorf("%s: at most 200 frames", File)
	}
	seen := map[string]bool{}
	for _, f := range c.Frames {
		if err := ValidateFrame(f); err != nil {
			return err
		}
		if seen[f.ID] {
			return fmt.Errorf("%s: frame id %s twice", File, f.ID)
		}
		seen[f.ID] = true
	}
	return nil
}

// Load reads dir's vicent.json.
func Load(dir string) (*Config, error) {
	b, err := os.ReadFile(filepath.Join(dir, File))
	if err != nil {
		return nil, err
	}
	var c Config
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, fmt.Errorf("%s: %w", File, err)
	}
	if c.Frames == nil {
		c.Frames = []Frame{}
	}
	return &c, c.Validate()
}

// Save writes dir's vicent.json after checking it.
func Save(dir string, c *Config) error {
	if err := c.Validate(); err != nil {
		return err
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	tmp := filepath.Join(dir, File+".tmp")
	if err := os.WriteFile(tmp, append(b, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(dir, File))
}

// Default is the vicent.json of a project Vicent did not make: one desktop
// frame at its home page.
func Default(name string) *Config {
	return &Config{
		Version: 1,
		Name:    name,
		Dev:     Dev{Command: []string{"npm", "run", "dev"}},
		Frames:  []Frame{{ID: "home", Name: "Home", Path: "/", Width: 1440, Height: 900}},
	}
}

// Find returns the index of a frame.
func (c *Config) Find(id string) int {
	for i, f := range c.Frames {
		if f.ID == id {
			return i
		}
	}
	return -1
}

// NextSpot is a free place on the canvas to the right of every frame.
func (c *Config) NextSpot() (int, int) {
	x := 0
	for _, f := range c.Frames {
		if r := f.X + f.Width + 80; r > x {
			x = r
		}
	}
	return x, 0
}

// AddFrame adds f (placed after the others when X and Y are both 0 and
// there are frames) and, for template projects, a starter page for it when
// there is none. It returns the page file it wrote, if any.
func AddFrame(dir string, c *Config, f Frame) (string, error) {
	if c.Find(f.ID) >= 0 {
		return "", ErrExists
	}
	if f.X == 0 && f.Y == 0 && len(c.Frames) > 0 {
		f.X, f.Y = c.NextSpot()
	}
	if f.Path == "" && c.FramesDir != "" {
		f.Path = "/frames/" + f.ID
	}
	if err := ValidateFrame(f); err != nil {
		return "", err
	}
	c.Frames = append(c.Frames, f)
	if err := c.Validate(); err != nil {
		c.Frames = c.Frames[:len(c.Frames)-1]
		return "", err
	}
	written := ""
	if c.FramesDir != "" && f.Path == "/frames/"+f.ID {
		rel := filepath.Join(c.FramesDir, f.ID+".tsx")
		page := filepath.Join(dir, rel)
		if _, err := os.Stat(page); errors.Is(err, os.ErrNotExist) {
			if err := os.MkdirAll(filepath.Dir(page), 0o755); err != nil {
				return "", err
			}
			if err := os.WriteFile(page, []byte(starterPage(f)), 0o644); err != nil {
				return "", err
			}
			written = filepath.ToSlash(rel)
		}
	}
	return written, Save(dir, c)
}

func starterPage(f Frame) string {
	name := componentName(f.ID)
	return `export default function ` + name + `() {
  return (
    <main className="flex min-h-screen items-center justify-center bg-[var(--color-bg)] p-8 text-[var(--color-text)]">
      <h1 className="text-3xl font-semibold">` + htmlText(f.Name) + `</h1>
    </main>
  );
}
`
}

func htmlText(s string) string {
	return strings.NewReplacer("{", "&#123;", "}", "&#125;", "<", "&lt;", ">", "&gt;").Replace(s)
}

// componentName turns "sign-in" into "SignIn".
func componentName(id string) string {
	var b strings.Builder
	up := true
	for _, r := range id {
		if r == '-' {
			up = true
			continue
		}
		if up && r >= 'a' && r <= 'z' {
			r -= 'a' - 'A'
		}
		up = false
		b.WriteRune(r)
	}
	s := b.String()
	if s == "" || (s[0] >= '0' && s[0] <= '9') {
		s = "Frame" + s
	}
	return s
}

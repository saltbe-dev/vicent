package agent

import (
	"context"
	"encoding/json"
	"github.com/saltbe-dev/vicent/internal/clienv"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// The AI CLIs Vicent can work with, each the person's own official one,
// signed in by itself: Claude Code, Codex, Gemini CLI and Antigravity.
// Inside Brine, Brine says which are connected and what models they have
// (PUT /api/brine/clis); alone, Vicent looks for them on the computer.

// IDs of the CLIs.
const (
	Claude      = "claude"
	Codex       = "codex"
	Gemini      = "gemini"
	Antigravity = "agy"
)

// Order is how they are listed.
var Order = []string{Claude, Codex, Gemini, Antigravity}

// Model is one model of a CLI. ID "" is the CLI's own default.
type Model struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Cheap marks the model the small runs use (a repair, a look).
	Cheap bool `json:"cheap,omitempty"`
}

// CLI is one CLI and what is known of it now.
type CLI struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	Connected bool       `json:"connected"`
	Limited   bool       `json:"limited,omitempty"`
	ResetsAt  *time.Time `json:"resets_at,omitempty"`
	Models    []Model    `json:"models"`
}

// Choice is a CLI and one of its models.
type Choice struct {
	CLI   string `json:"cli"`
	Model string `json:"model"`
}

// Default is the choice before the person makes one: Claude Code with
// Opus (never Fable unless they pick it).
var Default = Choice{CLI: Claude, Model: "opus"}

// aliases are other ids of the CLIs: Brine calls Antigravity
// "antigravity" (its vicent-tab contract), Vicent "agy", after its command.
var aliases = map[string]string{"antigravity": Antigravity}

// CLIID is Vicent's own id of the CLI called id ("antigravity" is "agy").
func CLIID(id string) string {
	if own, ok := aliases[id]; ok {
		return own
	}
	return id
}

// Names of the CLIs, as people know them.
var Names = map[string]string{Claude: "Claude Code", Codex: "Codex", Gemini: "Gemini CLI", Antigravity: "Antigravity"}

// known are the models offered when the CLI does not say: what each CLI
// takes for --model. Brine's list, when it sends one, comes first.
var known = map[string][]Model{
	Claude:      {{ID: "opus", Name: "Opus"}, {ID: "sonnet", Name: "Sonnet"}, {ID: "haiku", Name: "Haiku", Cheap: true}, {ID: "claude-fable-5-2", Name: "Fable"}},
	Codex:       {{ID: "", Name: "Codex's default"}},
	Gemini:      {{ID: "gemini-3.1-pro-preview", Name: "Gemini 3.1 Pro"}, {ID: "gemini-3-flash-preview", Name: "Gemini 3 Flash", Cheap: true}, {ID: "gemini-2.5-pro", Name: "Gemini 2.5 Pro"}},
	Antigravity: {{ID: "", Name: "Antigravity's default"}},
}

// ModelName is how a model is shown: "Claude Code · Opus".
func ModelName(c Choice, list []CLI) string {
	for _, cli := range list {
		if cli.ID != c.CLI {
			continue
		}
		for _, m := range cli.Models {
			if m.ID == c.Model {
				return cli.Name + " · " + m.Name
			}
		}
		if c.Model != "" {
			return cli.Name + " · " + c.Model
		}
		return cli.Name
	}
	if c.Model != "" {
		return Names[c.CLI] + " · " + c.Model
	}
	return Names[c.CLI]
}

// Cheap is the model of the same CLI the small runs use: the one marked
// cheap, else the chosen one.
func Cheap(c Choice, list []CLI) Choice {
	for _, cli := range list {
		if cli.ID == c.CLI {
			for _, m := range cli.Models {
				if m.Cheap {
					return Choice{CLI: c.CLI, Model: m.ID}
				}
			}
		}
	}
	return c
}

// CLIs keeps what is known of the CLIs.
type CLIs struct {
	mu    sync.Mutex
	brine []CLI // what Brine said, nil when it said nothing
	found []CLI // what was found on the computer
	at    time.Time
	// Bin finds a CLI's program ("" when it is not installed).
	Bin func(id string) string
	// CodexEnv is Codex's environment (Runner.CodexEnv).
	CodexEnv func() []string
	// Embedded: Brine is the one that knows.
	Embedded bool
	// limits are the limits Vicent saw itself, by CLI, until they end.
	limits map[string]time.Time
}

// SetEmbedded says whether Vicent runs inside Brine.
func (c *CLIs) SetEmbedded(on bool) {
	c.mu.Lock()
	c.Embedded = on
	c.mu.Unlock()
}

// Limited notes that a CLI reached its plan's limit, until resets (for
// half an hour when it did not say).
func (c *CLIs) Limited(id string, resets time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.limits == nil {
		c.limits = map[string]time.Time{}
	}
	if resets.IsZero() {
		resets = time.Now().Add(30 * time.Minute)
	}
	c.limits[id] = resets
}

// SetBrine keeps what Brine says.
func (c *CLIs) SetBrine(list []CLI) {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []CLI
	seen := map[string]int{}
	for _, cli := range list {
		cli.ID = CLIID(cli.ID)
		if Names[cli.ID] == "" {
			continue // a CLI Vicent cannot start
		}
		if cli.Name == "" {
			cli.Name = Names[cli.ID]
		}
		if len(cli.Models) == 0 {
			cli.Models = known[cli.ID]
		}
		// Sent under both its names: the connected one counts.
		if i, ok := seen[cli.ID]; ok {
			if cli.Connected && !out[i].Connected {
				out[i] = cli
			}
			continue
		}
		seen[cli.ID] = len(out)
		out = append(out, cli)
	}
	c.brine = out
}

// List is every CLI Vicent knows, in Order, each connected or not.
func (c *CLIs) List() []CLI {
	c.mu.Lock()
	defer c.mu.Unlock()
	src := c.brine
	if src == nil && !c.Embedded {
		if c.found == nil || time.Since(c.at) > time.Minute {
			c.found, c.at = c.look(), time.Now()
		}
		src = c.found
	}
	out := make([]CLI, 0, len(Order))
	for _, id := range Order {
		cli := CLI{ID: id, Name: Names[id], Models: known[id]}
		for _, s := range src {
			if s.ID == id {
				cli = s
			}
		}
		if until, ok := c.limits[id]; ok && time.Now().Before(until) {
			cli.Limited, cli.ResetsAt = true, &until
		}
		if cli.ResetsAt != nil && time.Now().After(*cli.ResetsAt) {
			cli.Limited, cli.ResetsAt = false, nil
		}
		out = append(out, cli)
	}
	// Claude Code is always there to choose: it is what Vicent began with,
	// and what it says when it is missing tells the person what to do.
	return out
}

// Get is one CLI.
func (c *CLIs) Get(id string) (CLI, bool) {
	for _, cli := range c.List() {
		if cli.ID == id {
			return cli, true
		}
	}
	return CLI{}, false
}

// Valid says whether a choice names a CLI Vicent knows and one of its
// models.
func (c *CLIs) Valid(ch Choice) bool {
	cli, ok := c.Get(ch.CLI)
	if !ok {
		return false
	}
	for _, m := range cli.Models {
		if m.ID == ch.Model {
			return true
		}
	}
	return false
}

// look finds the CLIs installed here, and whether they are signed in, as
// far as can be told without reading a secret.
func (c *CLIs) look() []CLI {
	var out []CLI
	for _, id := range Order {
		bin := ""
		if c.Bin != nil {
			bin = c.Bin(id)
		}
		if bin == "" {
			continue
		}
		cli := CLI{ID: id, Name: Names[id], Connected: true, Models: known[id]}
		switch id {
		case Codex:
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			st := exec.CommandContext(ctx, bin, "login", "status")
			st.Env = c.codexEnv()
			cli.Connected = st.Run() == nil
			if ms := codexModels(ctx, bin, c.codexEnv()); len(ms) > 0 {
				cli.Models = ms
			}
			cancel()
		case Gemini:
			home, _ := os.UserHomeDir()
			_, err := os.Stat(filepath.Join(home, ".gemini", "oauth_creds.json"))
			cli.Connected = err == nil || clienv.Held("GEMINI_API_KEY") != "" || clienv.Held("GOOGLE_API_KEY") != ""
		}
		out = append(out, cli)
	}
	return out
}

// codexModels is Codex's own list of models (`codex debug models`).
func codexModels(ctx context.Context, bin string, env []string) []Model {
	cmd := exec.CommandContext(ctx, bin, "debug", "models")
	cmd.Env = env
	b, err := cmd.Output()
	if err != nil {
		return nil
	}
	var cat struct {
		Models []struct {
			Slug       string `json:"slug"`
			Name       string `json:"display_name"`
			Visibility string `json:"visibility"`
			Priority   int    `json:"priority"`
		} `json:"models"`
	}
	if json.Unmarshal(b, &cat) != nil {
		return nil
	}
	sort.SliceStable(cat.Models, func(i, j int) bool { return cat.Models[i].Priority < cat.Models[j].Priority })
	out := []Model{{ID: "", Name: "Codex's default"}}
	for _, m := range cat.Models {
		if m.Visibility == "list" && m.Slug != "" && len(out) < 9 {
			out = append(out, Model{ID: m.Slug, Name: strings.TrimSpace(m.Name)})
		}
	}
	return out
}

func (c *CLIs) codexEnv() []string {
	if c.CodexEnv != nil {
		return c.CodexEnv()
	}
	return clienv.For(Codex)
}

// UnmarshalJSON reads a CLI as Brine sends it, without refusing it for a
// field of an unexpected kind: resets_at is a Unix time in milliseconds
// (0 is unknown), and an RFC 3339 time, null or nothing are taken too.
func (c *CLI) UnmarshalJSON(b []byte) error {
	var in struct {
		ID        string          `json:"id"`
		Name      string          `json:"name"`
		Connected bool            `json:"connected"`
		Limited   bool            `json:"limited"`
		ResetsAt  json.RawMessage `json:"resets_at"`
		Models    []Model         `json:"models"`
	}
	if err := json.Unmarshal(b, &in); err != nil {
		return err
	}
	*c = CLI{ID: in.ID, Name: in.Name, Connected: in.Connected, Limited: in.Limited, Models: in.Models, ResetsAt: Stamp(in.ResetsAt)}
	return nil
}

// Stamp reads a time as Brine may send it: Unix milliseconds (0 is
// unknown), an RFC 3339 string, null or nothing. nil when unknown.
func Stamp(raw json.RawMessage) *time.Time {
	var ms float64
	if json.Unmarshal(raw, &ms) == nil {
		if ms <= 0 {
			return nil
		}
		t := time.UnixMilli(int64(ms)).UTC()
		return &t
	}
	var s string
	if json.Unmarshal(raw, &s) == nil && s != "" {
		if t, err := time.Parse(time.RFC3339, s); err == nil {
			return &t
		}
	}
	return nil
}

// modelFlag is the model given to a CLI's --model: none for "default",
// Brine's id for the CLI's own choice, which no CLI takes as a name.
func modelFlag(m string) string {
	if m == "default" {
		return ""
	}
	return m
}

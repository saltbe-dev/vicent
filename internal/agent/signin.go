package agent

import (
	"github.com/saltbe-dev/vicent/internal/clienv"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// Claude's states, as far as Vicent can tell without running it.
const (
	ClaudeOK        = "ok"
	ClaudeMissing   = "missing"
	ClaudeSignedOut = "signed-out"
)

// ClaudeState says whether the CLI is there and looks signed in. It never
// reads a credential: it only looks whether one exists (on Linux Claude
// Code keeps it in a file; elsewhere it is in the system's keychain, which
// Vicent does not open, so there the answer is "ok").
func (r *Runner) ClaudeState() string {
	if _, err := exec.LookPath(r.Bin); err != nil {
		return ClaudeMissing
	}
	if runtime.GOOS != "linux" {
		return ClaudeOK
	}
	for _, k := range []string{"ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "CLAUDE_CODE_OAUTH_TOKEN", "CLAUDE_CODE_USE_BEDROCK", "CLAUDE_CODE_USE_VERTEX"} {
		if clienv.Held(k) != "" {
			return ClaudeOK
		}
	}
	dir := clienv.Held("CLAUDE_CONFIG_DIR")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return ClaudeOK
		}
		dir = filepath.Join(home, ".claude")
	}
	if st, err := os.Stat(filepath.Join(dir, ".credentials.json")); err == nil && st.Size() > 0 {
		return ClaudeOK
	}
	return ClaudeSignedOut
}

// What to do about Claude, in a person's words. Inside Brine the accounts
// are Brine's to manage.
func (r *Runner) missingHelp() string {
	if r.Embedded {
		return "Claude is not installed where Vicent runs. Install Vicent again from Brine, then try again."
	}
	return "Claude Code was not found (" + r.Bin + "): install it and sign in, then try again"
}

func (r *Runner) signInHelp() string {
	if r.Embedded {
		return "Claude is not signed in. Sign in to Claude in Brine, under Accounts, then try again."
	}
	return "Claude is not signed in. Run `claude` in a terminal, sign in, then try again."
}

// signedOut reports whether what Claude Code said means it is not signed in.
func signedOut(msg string) bool {
	m := strings.ToLower(msg)
	for _, s := range []string{"/login", "invalid api key", "not logged in", "authentication_error", "oauth token has expired", "please log in"} {
		if strings.Contains(m, s) {
			return true
		}
	}
	return false
}

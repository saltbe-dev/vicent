// Package clienv decides what environment every process Vicent starts gets.
//
// Nothing is inherited by default: a child (a project's dev server and its
// installs, git, ffmpeg, the browser that takes pictures, an AI CLI) starts
// from a short allowlist of plain variables, never from Vicent's whole
// environment. The sign-ins of the AI CLIs (Claude Code, Codex, Gemini CLI,
// Antigravity) are taken out of Vicent's own environment as soon as it
// starts (Hold) and kept in memory; each CLI gets only its own (For).
package clienv

import (
	"os"
	"runtime"
	"sort"
	"strings"
	"sync"
)

// The AI CLIs' variables, by CLI: what each one signs in with or is
// pointed somewhere by.
var cliVars = map[string][]string{
	"claude": {"ANTHROPIC_", "CLAUDE_CODE_", "CLAUDE_CONFIG_DIR", "AWS_BEARER_TOKEN_BEDROCK"},
	"codex":  {"OPENAI_", "CODEX_"},
	"gemini": {"GEMINI_", "GOOGLE_GENAI_", "GOOGLE_API_KEY", "GOOGLE_APPLICATION_CREDENTIALS", "GOOGLE_CLOUD_PROJECT", "GOOGLE_CLOUD_LOCATION", "GOOGLE_CLOUD_ACCESS_TOKEN", "GOOGLE_GEMINI_BASE_URL", "VERTEXAI_"},
	// Antigravity uses GEMINI_API_KEY as Gemini CLI does (Brine gives the
	// one that wins), and reads its sign-in through brine-keyring.
	"agy": {"AGY_", "ANTIGRAVITY_", "GEMINI_API_KEY", "BRINE_KEYRING"},
}

func match(name, p string) bool {
	if strings.HasSuffix(p, "_") {
		return strings.HasPrefix(name, p)
	}
	return name == p
}

// Is says whether the variable called name is an AI CLI's.
func Is(name string) bool {
	for _, ps := range cliVars {
		for _, p := range ps {
			if match(name, p) {
				return true
			}
		}
	}
	return false
}

// allowed are the plain variables a child may get: where programs are,
// who and where the user is, language and time, proxies and certificates,
// where Node's tools live, and what Windows needs to start anything.
var allowed = map[string]bool{
	"PATH": true, "HOME": true, "USER": true, "LOGNAME": true, "SHELL": true, "LANG": true, "LANGUAGE": true, "TZ": true,
	"TMPDIR": true, "TMP": true, "TEMP": true, "TERM": true, "COLORTERM": true, "NO_COLOR": true,
	"HTTP_PROXY": true, "HTTPS_PROXY": true, "NO_PROXY": true, "ALL_PROXY": true, "http_proxy": true, "https_proxy": true, "no_proxy": true, "all_proxy": true,
	"SSL_CERT_FILE": true, "SSL_CERT_DIR": true, "NODE_EXTRA_CA_CERTS": true,
	"PNPM_HOME": true, "NVM_DIR": true, "NVM_BIN": true, "VOLTA_HOME": true, "BUN_INSTALL": true, "DENO_DIR": true, "COREPACK_HOME": true,
	"DISPLAY": true, "WAYLAND_DISPLAY": true, "XAUTHORITY": true, "DBUS_SESSION_BUS_ADDRESS": true,
	"GIT_AUTHOR_NAME": true, "GIT_AUTHOR_EMAIL": true, "GIT_COMMITTER_NAME": true, "GIT_COMMITTER_EMAIL": true,
	"VICENT_DATA_DIR": true,
	// Windows.
	"SYSTEMROOT": true, "SYSTEMDRIVE": true, "WINDIR": true, "COMSPEC": true, "PATHEXT": true, "APPDATA": true, "LOCALAPPDATA": true,
	"USERPROFILE": true, "PROGRAMDATA": true, "PROGRAMFILES": true, "PROGRAMFILES(X86)": true, "COMMONPROGRAMFILES": true,
	"NUMBER_OF_PROCESSORS": true, "PROCESSOR_ARCHITECTURE": true, "OS": true, "HOMEDRIVE": true, "HOMEPATH": true, "USERNAME": true, "PUBLIC": true,
}

var allowedPrefixes = []string{"LC_", "XDG_"}

// PassEnv names more variables the person lets through to what Vicent
// starts (alone, a dev server may need its own): "NAME,NAME". An AI CLI's
// variable is never let through this way.
const PassEnv = "VICENT_PASS_ENV"

func isAllowed(name string) bool {
	if runtime.GOOS == "windows" {
		name = strings.ToUpper(name)
	}
	if allowed[name] {
		return true
	}
	for _, p := range allowedPrefixes {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

func passed() map[string]bool {
	out := map[string]bool{}
	for _, n := range strings.Split(os.Getenv(PassEnv), ",") {
		if n = strings.TrimSpace(n); n != "" && !Is(n) {
			out[n] = true
		}
	}
	return out
}

// Base is the environment of any child: the allowed variables of Vicent's
// environment, and those the person let through.
func Base() []string {
	pass := passed()
	var out []string
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		if name == "" || Is(name) {
			continue
		}
		if isAllowed(name) || pass[name] {
			out = append(out, kv)
		}
	}
	return out
}

var (
	mu   sync.Mutex
	held = map[string]string{}
)

// Hold takes the AI CLIs' variables out of Vicent's environment and keeps
// them in memory, for For. It is called once, first thing.
func Hold() {
	mu.Lock()
	defer mu.Unlock()
	for _, kv := range os.Environ() {
		name, value, _ := strings.Cut(kv, "=")
		if Is(name) {
			held[name] = value
			_ = os.Unsetenv(name)
		}
	}
}

// Keep adds variables held by another way (the start's handover, below).
func Keep(vars map[string]string) {
	mu.Lock()
	defer mu.Unlock()
	for k, v := range vars {
		if Is(k) {
			held[k] = v
		}
	}
}

// Held is a held variable ("" when there is none).
func Held(name string) string {
	mu.Lock()
	defer mu.Unlock()
	return held[name]
}

// For is the environment of a CLI: Base, and that CLI's own variables;
// never another CLI's.
func For(cli string) []string {
	out := Base()
	mu.Lock()
	defer mu.Unlock()
	var names []string
	for name := range held {
		for _, p := range cliVars[cli] {
			if match(name, p) {
				names = append(names, name)
				break
			}
		}
	}
	sort.Strings(names)
	for _, n := range names {
		out = append(out, n+"="+held[n])
	}
	return out
}

// Without is env without the named variables.
func Without(env []string, names ...string) []string {
	var out []string
	for _, kv := range env {
		name, _, _ := strings.Cut(kv, "=")
		drop := false
		for _, n := range names {
			drop = drop || name == n
		}
		if !drop {
			out = append(out, kv)
		}
	}
	return out
}

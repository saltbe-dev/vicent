package clienv

import (
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
)

func TestBaseAndFor(t *testing.T) {
	t.Setenv("PATH", "/bin")
	t.Setenv("SOME_APP_SECRET", "s3")
	t.Setenv("DATABASE_URL", "postgres://x")
	t.Setenv("ANTHROPIC_API_KEY", "sk-ant")
	t.Setenv(PassEnv, "DATABASE_URL,OPENAI_API_KEY")
	mu.Lock()
	held = map[string]string{}
	mu.Unlock()
	Hold()
	t.Cleanup(func() {
		mu.Lock()
		held = map[string]string{}
		mu.Unlock()
	})
	Keep(map[string]string{"OPENAI_API_KEY": "sk-o", "GEMINI_API_KEY": "g", "AGY_ACCOUNT": "a", "BRINE_KEYRING": "k", "NOT_A_CLI": "x"})
	if os.Getenv("ANTHROPIC_API_KEY") != "" {
		t.Fatal("still in the environment")
	}
	base := strings.Join(Base(), " ")
	if !strings.Contains(base, "PATH=/bin") || !strings.Contains(base, "DATABASE_URL=") || strings.Contains(base, "SOME_APP_SECRET") || strings.Contains(base, "sk-") {
		t.Fatalf("base: %s", base)
	}
	for cli, want := range map[string]string{"claude": "ANTHROPIC_API_KEY=sk-ant", "codex": "OPENAI_API_KEY=sk-o", "gemini": "GEMINI_API_KEY=g", "agy": "AGY_ACCOUNT=a"} {
		env := strings.Join(For(cli), " ")
		if !strings.Contains(env, want) {
			t.Errorf("%s lacks %s", cli, want)
		}
		for _, other := range []string{"sk-ant", "sk-o", "AGY_ACCOUNT"} {
			if !strings.Contains(want, other) && strings.Contains(env, other) && !(cli == "agy" && other == "AGY_ACCOUNT") {
				t.Errorf("%s gets %s", cli, other)
			}
		}
	}
	// Antigravity's sign-in: the Gemini key, Brine's keyring, and the home
	// its keyrings are under (~/.local/share/keyrings).
	agy := strings.Join(For("agy"), " ")
	for _, want := range []string{"GEMINI_API_KEY=g", "BRINE_KEYRING=k", "HOME="} {
		if !strings.Contains(agy, want) {
			t.Errorf("Antigravity lacks %s", want)
		}
	}
	if strings.Contains(strings.Join(For("gemini"), " "), "BRINE_KEYRING") {
		t.Error("Gemini CLI gets Antigravity's keyring")
	}
}

// Scrub starts the process again without the keys: what /proc shows of it
// has none, and the keys are still held.
func TestScrub(t *testing.T) {
	if os.Getenv("CLIENV_SCRUB_CHILD") == "1" {
		Scrub()
		b, _ := os.ReadFile("/proc/self/environ")
		os.Stdout.WriteString("held=" + Held("OPENAI_API_KEY") + "\nenviron=" + strings.ReplaceAll(string(b), "\x00", " ") + "\n")
		os.Exit(0)
	}
	if runtime.GOOS != "linux" {
		t.Skip("/proc is Linux's")
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestScrub$")
	cmd.Env = append(os.Environ(), "CLIENV_SCRUB_CHILD=1", "OPENAI_API_KEY=sk-secret-123", "CLAUDE_CODE_OAUTH_TOKEN=tok-456")
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	if !strings.Contains(s, "held=sk-secret-123") || strings.Contains(s, "environ=") && (strings.Contains(s[strings.Index(s, "environ="):], "sk-secret-123") || strings.Contains(s, "tok-456")) {
		t.Fatalf("%s", s)
	}
}

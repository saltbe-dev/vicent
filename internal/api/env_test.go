package api_test

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Brine gives Vicent the sign-ins of every AI CLI in its environment. None
// reaches a project's dev server (nor its installs and repairs, started the
// same way), nor the embed secret; each CLI gets its own key only; and
// Vicent's own /proc/<pid>/environ no longer shows them.
func TestNoKeyReachesTheApp(t *testing.T) {
	keys := map[string]string{
		"ANTHROPIC_API_KEY":       "sk-ant-key-111",
		"CLAUDE_CODE_OAUTH_TOKEN": "claude-token-222",
		"OPENAI_API_KEY":          "sk-openai-333",
		"CODEX_API_KEY":           "codex-key-444",
		"GEMINI_API_KEY":          "gemini-key-555",
		"GOOGLE_API_KEY":          "google-key-666",
		"AGY_LLM_GATEWAY_API_KEY": "agy-key-777",
	}
	var env []string
	for k, v := range keys {
		env = append(env, k+"="+v)
	}
	e := startEmbeddedWith(t, env...)
	id, dir := e.newProject("Keys")
	e.open(id)
	var body string
	for i := 0; i < 100; i++ {
		resp, b := e.req("GET", e.frames, "/__env", nil, map[string]string{"Sec-Fetch-Dest": "iframe"})
		if resp.StatusCode == 200 && strings.Contains(b, "PATH=") {
			body = b
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if body == "" {
		t.Fatalf("the dev server did not answer:\n%s", e.logs.String())
	}
	appEnv, _, _ := strings.Cut(body, "--- request")
	for k, v := range keys {
		if strings.Contains(appEnv, v) || strings.Contains(appEnv, k) {
			t.Errorf("the app got %s", k)
		}
	}
	if strings.Contains(appEnv, embedSecret) || strings.Contains(appEnv, "EMBED") {
		t.Error("the app got the embed secret")
	}

	// Claude Code gets its own, and no other CLI's.
	if c := e.json("POST", "/api/projects/"+id+"/ask", map[string]string{"text": "DUMPENV"}, nil); c != 202 {
		t.Fatalf("ask: %d", c)
	}
	var agentEnv string
	for i := 0; i < 200 && agentEnv == ""; i++ {
		b, _ := os.ReadFile(filepath.Join(dir, "agent-env.txt"))
		agentEnv = string(b)
		time.Sleep(50 * time.Millisecond)
	}
	if !strings.Contains(agentEnv, keys["ANTHROPIC_API_KEY"]) || !strings.Contains(agentEnv, keys["CLAUDE_CODE_OAUTH_TOKEN"]) {
		t.Errorf("Claude Code lacks its sign-in")
	}
	for _, k := range []string{"OPENAI_API_KEY", "CODEX_API_KEY", "GEMINI_API_KEY", "GOOGLE_API_KEY", "AGY_LLM_GATEWAY_API_KEY"} {
		if strings.Contains(agentEnv, keys[k]) {
			t.Errorf("Claude Code got %s", k)
		}
	}
	if strings.Contains(agentEnv, embedSecret) {
		t.Error("Claude Code got the embed secret")
	}

	if runtime.GOOS == "linux" {
		b, err := os.ReadFile("/proc/" + strconv.Itoa(e.pid) + "/environ")
		if err != nil {
			t.Fatal(err)
		}
		for k, v := range keys {
			if strings.Contains(string(b), v) {
				t.Errorf("Vicent's /proc environ shows %s", k)
			}
		}
	}
}

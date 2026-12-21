package clienv

import (
	"strings"
	"testing"
)

func TestStrip(t *testing.T) {
	in := []string{"PATH=/bin", "ANTHROPIC_API_KEY=a", "CLAUDE_CODE_OAUTH_TOKEN=b", "OPENAI_API_KEY=c", "CODEX_HOME=/h", "GEMINI_API_KEY=d", "GOOGLE_API_KEY=e", "AGY_ACCOUNT=f", "HOME=/home/x", "NEXT_PUBLIC_URL=x"}
	if got := strings.Join(Strip(in), " "); got != "PATH=/bin HOME=/home/x NEXT_PUBLIC_URL=x" {
		t.Fatal(got)
	}
}

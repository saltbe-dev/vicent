// Package clienv knows which environment variables are the sign-in of an
// AI CLI (Claude Code, Codex, Gemini CLI, Antigravity), so that they reach
// those CLIs and nothing else: never a project's dev server, never a tool.
package clienv

import "strings"

// prefixes and names of the variables a CLI signs in with or is pointed
// somewhere by.
var (
	prefixes = []string{"ANTHROPIC_", "CLAUDE_CODE_", "OPENAI_", "CODEX_", "GEMINI_", "GOOGLE_GENAI_", "AGY_", "VERTEXAI_", "AWS_BEARER_TOKEN_BEDROCK"}
	names    = map[string]bool{"GOOGLE_API_KEY": true, "GOOGLE_APPLICATION_CREDENTIALS": true, "GOOGLE_CLOUD_ACCESS_TOKEN": true, "CLAUDE_CONFIG_DIR": true}
)

// Is says whether the variable called name belongs to an AI CLI.
func Is(name string) bool {
	if names[name] {
		return true
	}
	for _, p := range prefixes {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

// Strip is env ("NAME=value" items) without the AI CLIs' variables.
func Strip(env []string) []string {
	out := make([]string, 0, len(env))
	for _, kv := range env {
		name, _, _ := strings.Cut(kv, "=")
		if !Is(name) {
			out = append(out, kv)
		}
	}
	return out
}

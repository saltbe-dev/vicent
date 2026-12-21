package agent

import (
	"context"
	"errors"
	"github.com/saltbe-dev/vicent/internal/clienv"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestResetFrom(t *testing.T) {
	now := time.Date(2026, 12, 21, 18, 0, 0, 0, time.UTC)
	for said, want := range map[string]string{
		"You've hit your usage limit. Upgrade to Pro or try again at 7:20 PM.": "2026-12-21T19:20:00Z",
		"You've hit your usage limit ... try again at 5:05 PM":                 "2026-12-22T17:05:00Z",
		"Claude AI usage limit reached|1798149600":                             "2026-12-24T22:00:00Z",
		`{"rate_limit_info":{"resetsAt": 1798149600}}`:                         "2026-12-24T22:00:00Z",
		"You have exhausted your daily quota. Quota will reset after 3h20m.":   "2026-12-21T21:20:00Z",
		"Request rejected (429)":                                               "0001-01-01T00:00:00Z",
	} {
		if got := resetFrom(said, now).Format(time.RFC3339); got != want {
			t.Errorf("%q: %s, want %s", said, got, want)
		}
		if !isLimit(said) && !strings.Contains(said, "resetsAt") {
			t.Errorf("%q is not seen as a limit", said)
		}
	}
	if isLimit("Model metadata for `x` not found") {
		t.Error("a warning seen as a limit")
	}
}

// fakeCLI writes a shell script that prints out and exits with code.
func fakeCLI(t *testing.T, dir, name, script string) string {
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte("#!/bin/sh\ncat >/dev/null\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

// The fakes of the CLIs say what each real one says when a plan's limit
// is reached; the run ends with a *LimitError that says when it comes back.
func TestLimits(t *testing.T) {
	dir := t.TempDir()
	in := time.Now().Add(2 * time.Hour).Unix()
	r := &Runner{Self: "/bin/true", RunsDir: filepath.Join(dir, "runs"), Bins: map[string]string{}}
	r.Bin = fakeCLI(t, dir, "claude", `echo '{"type":"system","subtype":"init","session_id":"s1"}'
echo '{"type":"rate_limit_event","rate_limit_info":{"status":"rejected","resetsAt":`+strconv.FormatInt(in, 10)+`}}'
echo '{"type":"assistant","message":{"content":[{"type":"text","text":"Claude AI usage limit reached"}]},"error":"rate_limit"}'
echo '{"type":"result","subtype":"success","is_error":true,"result":"Claude AI usage limit reached","session_id":"s1"}'`)
	r.Bins[Codex] = fakeCLI(t, dir, "codex", `echo '{"type":"thread.started","thread_id":"t1"}'
echo '{"type":"turn.started"}'
echo '{"type":"error","message":"You'"'"'ve hit your usage limit. Upgrade to Pro or try again at 7:20 PM."}'
echo '{"type":"turn.failed","error":{"message":"You'"'"'ve hit your usage limit. Upgrade to Pro or try again at 7:20 PM."}}'
exit 1`)
	r.Bins[Gemini] = fakeCLI(t, dir, "gemini", `echo '{"type":"init","session_id":"g1","model":"m"}'
echo 'You have exhausted your daily quota on this model. Quota will reset after 5h.' >&2
exit 173`)
	// Antigravity says nothing and retries; the 429 is in its log.
	r.Bins[Antigravity] = fakeCLI(t, dir, "agy", `while [ "$1" != "--log-file" ]; do shift; done
echo '{"event":"init","conversation_id":"a1"}'
echo 'E1221 18:20:46.743985 21 model.go:88] model call failed: status 429 RESOURCE_EXHAUSTED, retrying' >> "$2"
sleep 30`)
	AgyLimitWatch = 50 * time.Millisecond
	for _, cli := range Order {
		t.Run(cli, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			start := time.Now()
			_, err := r.Run(ctx, Request{CLI: cli, Model: "m", ProjectID: "p", Dir: dir, Prompt: "hi"}, func(Message) {})
			var le *LimitError
			if !errors.As(err, &le) {
				t.Fatalf("%v", err)
			}
			// Antigravity's log does not say when: the chat says "for now".
			if le.Choice.CLI != cli || (cli != Antigravity && !le.Resets.After(time.Now())) {
				t.Fatalf("%+v", le)
			}
			if time.Since(start) > 10*time.Second {
				t.Fatal("the limit was seen late")
			}
		})
	}
}

func TestCatalog(t *testing.T) {
	c := &CLIs{Embedded: true}
	list := c.List()
	if len(list) != 4 || list[0].ID != Claude || list[0].Connected {
		t.Fatalf("%+v", list)
	}
	c.SetBrine([]CLI{{ID: Claude, Connected: true}, {ID: Codex, Connected: true, Models: []Model{{ID: "gpt-x", Name: "GPT X"}, {ID: "gpt-x-mini", Name: "GPT X mini", Cheap: true}}}, {ID: "other", Connected: true}})
	list = c.List()
	if !list[0].Connected || !list[1].Connected || list[2].Connected || len(list) != 4 {
		t.Fatalf("%+v", list)
	}
	if got := Cheap(Choice{CLI: Codex, Model: "gpt-x"}, list); got.Model != "gpt-x-mini" {
		t.Fatal(got)
	}
	if got := Cheap(Default, list); got.Model != "haiku" {
		t.Fatal(got)
	}
	if got := ModelName(Choice{CLI: Codex, Model: "gpt-x"}, list); got != "Codex · GPT X" {
		t.Fatal(got)
	}
	if !c.Valid(Choice{CLI: Codex, Model: "gpt-x"}) || c.Valid(Choice{CLI: Codex, Model: "nope"}) || c.Valid(Choice{CLI: "other"}) {
		t.Fatal("valid")
	}
}

// Codex with an API key is signed in in Vicent's own folder, once, with the
// key on stdin; its runs then have the folder and not the key.
func TestCodexSignIn(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	bin := filepath.Join(dir, "codex")
	os.WriteFile(bin, []byte("#!/bin/sh\necho \"$1 home=$CODEX_HOME key=$OPENAI_API_KEY stdin=$(cat)\" >> "+log+"\n"), 0o755)
	clienv.Keep(map[string]string{"OPENAI_API_KEY": "sk-codex-key", "CODEX_HOME": "/brine/mounted"})
	r := &Runner{Bins: map[string]string{Codex: bin}, CodexHome: filepath.Join(dir, "home")}
	env := strings.Join(r.CodexEnv(), " ")
	r.CodexEnv() // the second time it is signed in already
	b, _ := os.ReadFile(log)
	if got := strings.TrimSpace(string(b)); got != "login home="+r.CodexHome+" key= stdin=sk-codex-key" {
		t.Fatalf("login: %q", got)
	}
	if strings.Contains(env, "sk-codex-key") || strings.Contains(env, "/brine/mounted") || !strings.Contains(env, "CODEX_HOME="+r.CodexHome) {
		t.Fatalf("env: %s", env)
	}
}

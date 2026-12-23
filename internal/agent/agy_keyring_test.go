package agent

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"
)

func TestAgyCommandKeyring(t *testing.T) {
	found := func(n string) (string, error) {
		if n == "brine-keyring" {
			return "/usr/local/bin/brine-keyring", nil
		}
		return "", errors.New("not found")
	}
	withBus := func(n string) (string, error) { return "/usr/bin/" + n, nil }
	missing := func(string) (string, error) { return "", errors.New("not found") }
	args := []string{"--print", "x"}
	// Inside Brine with its keyring helper: Antigravity runs through it.
	bin, got := agyCommand("/usr/local/bin/agy", args, true, found)
	if bin != "/usr/local/bin/brine-keyring" || !slices.Equal(got, []string{"/usr/local/bin/agy", "--print", "x"}) {
		t.Fatalf("embedded: %s %v", bin, got)
	}
	// With dbus-run-session, the bus ends with the turn.
	bin, got = agyCommand("/usr/local/bin/agy", args, true, withBus)
	if bin != "/usr/bin/dbus-run-session" || !slices.Equal(got, []string{"--", "/usr/bin/brine-keyring", "/usr/local/bin/agy", "--print", "x"}) {
		t.Fatalf("with a bus: %s %v", bin, got)
	}
	// Alone on a computer, or without the helper: as it is.
	for _, c := range []struct {
		embedded bool
		look     func(string) (string, error)
	}{{false, found}, {true, missing}} {
		bin, got := agyCommand("/usr/local/bin/agy", args, c.embedded, c.look)
		if bin != "/usr/local/bin/agy" || !slices.Equal(got, args) {
			t.Fatalf("embedded=%v: %s %v", c.embedded, bin, got)
		}
	}
}

// Antigravity sends its answer in pieces, the last with DONE: the chat
// shows all of it (as a real run of agy 2026-12 does).
func TestAgyAnswerInPieces(t *testing.T) {
	dir := t.TempDir()
	r := &Runner{Self: "/bin/true", RunsDir: filepath.Join(dir, "runs"), Bins: map[string]string{}}
	step := func(state, text string) string {
		return `printf '%s\n' '{"event":"step_update","step_update":{"conversation_id":"a1","state":"` + state + `","step_type":"agent_response","text_delta":"` + text + `"}}'`
	}
	r.Bins[Antigravity] = fakeCLI(t, dir, "agy", step("ACTIVE", "GIF é um for")+"\n"+step("ACTIVE", "mato de image")+"\n"+step("DONE", "m.\\n")+`
printf '%s\n' '{"event":"result","result":{"conversation_id":"a1","status":"SUCCESS","response":"GIF é um formato de imagem.\n"}}'`)
	var said []string
	res, err := r.Run(context.Background(), Request{CLI: Antigravity, ProjectID: "p", Dir: dir, Prompt: "hi"}, func(m Message) {
		if m.Kind == "text" {
			said = append(said, m.Text)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(said) != 1 || said[0] != "GIF é um formato de imagem." || res.Text != said[0] {
		t.Fatalf("said %q, result %q", said, res.Text)
	}
}

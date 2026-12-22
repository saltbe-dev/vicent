package agent

import (
	"errors"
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

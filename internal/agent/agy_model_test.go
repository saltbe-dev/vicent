package agent

import (
	"slices"
	"testing"
)

func TestDefaultModelIsNoFlag(t *testing.T) {
	for _, args := range [][]string{
		AgyArgs(Request{Model: "default"}, "log"),
		GeminiArgs(Request{Model: "default"}),
	} {
		if slices.Contains(args, "default") {
			t.Errorf("\"default\" reached the CLI: %q", args)
		}
	}
	if args := AgyArgs(Request{Model: "x"}, "log"); !slices.Contains(args, "x") {
		t.Errorf("a chosen model is lost: %q", args)
	}
}

package gitx

import "testing"

func TestLinkStays(t *testing.T) {
	for _, c := range []struct {
		name, target string
		ok           bool
	}{
		{"a", "b", true},
		{"src/a", "../lib/b", true},
		{"src/deep/a", "../../README.md", true},
		{"a", "./b/c", true},
		{"a", "/etc/passwd", false},
		{"a", "../b", false},
		{"src/a", "../../b", false},
		{"a", "b/../../c", false}, // b could be a link: up from it could be out
		{"a", "b/..", false},
		{"a", ".git/config", false},
		{"src/a", "../.git/hooks/x", false},
		{"a", "", false},
		{"a", `b\c`, false},
	} {
		if got := linkStays(c.name, c.target); got != c.ok {
			t.Errorf("%s -> %s: %v, want %v", c.name, c.target, got, c.ok)
		}
	}
}

func TestCheckName(t *testing.T) {
	for _, ok := range []string{"a", "src/app/page.tsx", "My File (1).png", "a/.gitignore", "ünï/ço.de", ".github/workflows/x.yml"} {
		if err := checkName(ok); err != nil {
			t.Errorf("%q refused: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "/a", ".git", ".git/config", "a/.GIT/b", "a/.git./b", "a/git~1/b", "a/../b", "a//b", "a\nb", `a\b`, "a/./b", string([]byte{'a', 0xff})} {
		if checkName(bad) == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

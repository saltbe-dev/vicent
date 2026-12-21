package api

import "testing"

func TestScreenName(t *testing.T) {
	for route, want := range map[string]string{
		"/":                    "Home",
		"/login":               "Login",
		"/settings/profile":    "Settings profile",
		"/cart?step=2":         "Cart",
		"/blog/my-first_post/": "Blog my first post",
	} {
		if got := screenName(route); got != want {
			t.Errorf("%s: %q, want %q", route, got, want)
		}
	}
}

func TestBridgeMetaClean(t *testing.T) {
	base := "0123456789abcdef0123456789abcdef01234567"
	m := bridgeMeta{Link: "s:1", Base: base, Dir: "/apps/web/", Name: " My\napp ", Session: "Fix‮ it", Missing: []string{".env", ".env.local", "A=1", ".env/../x", ".envrc with space"}}
	if err := m.clean(); err != nil {
		t.Fatal(err)
	}
	if m.Dir != "apps/web" || m.Name != "My app" || m.Session != "Fix it" || len(m.Paths) != 1 || m.Paths[0] != "/" {
		t.Errorf("cleaned: %+v", m)
	}
	if len(m.Missing) != 2 || m.Missing[0] != ".env" || m.Missing[1] != ".env.local" {
		t.Errorf("missing: %v", m.Missing)
	}
	for _, dir := range []string{"..", "a/../b", "a/./b", ".git", "a/.GIT/b", "node_modules/x", `a\b`} {
		bad := bridgeMeta{Link: "s", Base: base, Dir: dir}
		if bad.clean() == nil {
			t.Errorf("dir %q accepted", dir)
		}
	}
}

package embed

import (
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoad(t *testing.T) {
	t.Setenv(EnvEmbedded, "")
	if c, err := Load(); c != nil || err != nil {
		t.Fatalf("off: %v %v", c, err)
	}
	dir := t.TempDir()
	file := filepath.Join(dir, "embed.secret")
	if err := os.WriteFile(file, []byte(secret+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(EnvEmbedded, "1")
	t.Setenv(EnvSecretFile, file)
	t.Setenv(EnvPreviewListen, "127.0.0.1:7634")
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	// The file is gone as soon as it was read: code that runs later as the
	// same user (a project's) has nothing to read.
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Errorf("the secret's file is still there: %v", err)
	}
	// What Vicent starts after this (a dev server, the agent) inherits
	// neither the secret nor the way to its file.
	out, err := exec.Command("env").Output()
	if err != nil {
		t.Skip("no env command")
	}
	if strings.Contains(string(out), EnvSecretFile) || strings.Contains(string(out), file) || strings.Contains(string(out), secret) {
		t.Error("a child process sees the secret's file or the secret")
	}
	// Nothing prints it.
	for _, s := range []string{fmt.Sprint(c), fmt.Sprintf("%v", c), fmt.Sprintf("%+v", c), fmt.Sprintf("%#v", c), fmt.Sprintf("%s", c)} {
		if strings.Contains(s, secret) {
			t.Errorf("printed: %s", s)
		}
	}
	r, _ := http.NewRequest("GET", "http://127.0.0.1:7633/", nil)
	if c.Authorized(r) {
		t.Error("no secret accepted")
	}
	r.Header.Set(HeaderSecret, secret+"x")
	if c.Authorized(r) {
		t.Error("a wrong secret accepted")
	}
	r.Header.Set(HeaderSecret, secret)
	if !c.Authorized(r) {
		t.Error("the secret refused")
	}
	r.Header.Add(HeaderSecret, secret) // sent twice: something between is adding headers
	if c.Authorized(r) {
		t.Error("two secret headers accepted")
	}
}

func TestLoadRefuses(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string, mode os.FileMode) string {
		f := filepath.Join(dir, name)
		if err := os.WriteFile(f, []byte(body), mode); err != nil {
			t.Fatal(err)
		}
		_ = os.Chmod(f, mode)
		return f
	}
	cases := map[string]string{
		"no file":       "",
		"missing":       filepath.Join(dir, "nope"),
		"open to all":   write("open", secret, 0o644),
		"too short":     write("short", "abc", 0o600),
		"several lines": write("lines", secret+"\n"+secret, 0o600),
	}
	for name, file := range cases {
		t.Setenv(EnvEmbedded, "1")
		t.Setenv(EnvSecretFile, file)
		c, err := Load()
		if err == nil || c != nil {
			t.Errorf("%s: accepted", name)
			continue
		}
		if file != "" && strings.Contains(err.Error(), file) || strings.Contains(err.Error(), secret) {
			t.Errorf("%s: the error tells too much: %v", name, err)
		}
	}
	// A file that cannot be deleted would stay for a project's code to
	// read: Vicent does not start.
	if os.Getuid() != 0 {
		locked := filepath.Join(dir, "locked")
		os.Mkdir(locked, 0o700)
		stuck := filepath.Join(locked, "stuck")
		os.WriteFile(stuck, []byte(secret), 0o600)
		os.Chmod(locked, 0o500)
		t.Cleanup(func() { os.Chmod(locked, 0o700) })
		t.Setenv(EnvEmbedded, "1")
		t.Setenv(EnvSecretFile, stuck)
		c, err := Load()
		if err == nil || c != nil {
			t.Error("started with a secret's file it could not delete")
		} else if strings.Contains(err.Error(), stuck) || strings.Contains(err.Error(), secret) || !strings.Contains(err.Error(), "deleted") {
			t.Errorf("the error: %v", err)
		}
	}
	t.Setenv(EnvEmbedded, "1")
	t.Setenv(EnvSecretFile, write("ok", secret, 0o600))
	t.Setenv(EnvPreviewListen, "0.0.0.0:7634")
	if _, err := Load(); err == nil {
		t.Error("a preview open to the network accepted")
	}
}

func TestOrigin(t *testing.T) {
	good := map[string]string{
		"http://127.0.0.1:5100":         "http://127.0.0.1:5100",
		"https://Box.Tail1234.ts.net":   "https://box.tail1234.ts.net",
		"http://192.168.1.20:5101":      "http://192.168.1.20:5101",
		"https://box.tail1234.ts.net:8": "https://box.tail1234.ts.net:8",
	}
	for in, want := range good {
		if got, ok := Origin(in); !ok || got != want {
			t.Errorf("%q: %q %v", in, got, ok)
		}
	}
	for _, bad := range []string{"", "*", "null", "http://", "http://a.b/", "http://a.b/x", "http://a.b?x", "javascript:alert(1)", "http://a.b; script-src *", "http://a.b 'unsafe-inline'", "http://u:p@a.b", "ftp://a.b", "http://a.b\r\nX: y", "//a.b", "a.b", "http://*.b"} {
		if got, ok := Origin(bad); ok {
			t.Errorf("%q accepted as %q", bad, got)
		}
	}
	r, _ := http.NewRequest("GET", "http://127.0.0.1:7633/", nil)
	r.Header.Set(HeaderParentOrigin, "http://127.0.0.1:5000")
	r.Header.Set(HeaderUIOrigin, "http://127.0.0.1:5001")
	r.Header.Set(HeaderPreviewOrigin, "http://127.0.0.1:5002")
	if o, err := OriginsOf(r); err != nil || o.Preview != "http://127.0.0.1:5002" {
		t.Errorf("origins: %+v %v", o, err)
	}
	r.Header.Set(HeaderPreviewOrigin, "http://127.0.0.1:5001")
	if _, err := OriginsOf(r); err == nil {
		t.Error("the UI and the frames on one origin accepted")
	}
	r.Header.Set("x-vicent-anything", "1")
	StripHeaders(r.Header)
	for k := range r.Header {
		if strings.HasPrefix(strings.ToLower(k), "x-vicent-") {
			t.Errorf("%s stayed", k)
		}
	}
}

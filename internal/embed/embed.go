// Package embed is Vicent's side of running inside Brine: Brine starts
// Vicent in a container of its own and shows its UI in a tab, through
// Brine's preview proxy. The contract is in docs/brine-embed.md.
//
// In this mode the proxy is the only way in. It proves itself with a secret
// (a header on every request to the UI's port) and says, per connection,
// which origins the browser sees: Brine's page, Vicent's UI and the frames.
package embed

import (
	"crypto/subtle"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
)

// The environment Brine starts Vicent with.
const (
	EnvEmbedded      = "VICENT_EMBEDDED"
	EnvSecretFile    = "VICENT_EMBED_SECRET_FILE"
	EnvPreviewListen = "VICENT_PREVIEW_LISTEN"
)

// The headers the proxy sets on every request, after removing any
// X-Vicent-* header the browser sent.
const (
	HeaderSecret        = "X-Vicent-Embed"          // the secret; only on the UI's port
	HeaderParentOrigin  = "X-Vicent-Parent-Origin"  // Brine's page on this connection
	HeaderUIOrigin      = "X-Vicent-UI-Origin"      // Vicent's UI, as the browser sees it
	HeaderPreviewOrigin = "X-Vicent-Preview-Origin" // the frames, as the browser sees them
)

// HeaderPrefix is every header of the contract: none of them goes on to a
// project's dev server.
const HeaderPrefix = "X-Vicent-"

// MinSecret is the shortest secret accepted.
const MinSecret = 24

// Config is the embedded mode, as read at start.
type Config struct {
	secret []byte
	// PreviewListen is where the open project's frames are served
	// (127.0.0.1:7634).
	PreviewListen string
}

// Enabled reports whether Brine asked for the embedded mode.
func Enabled() bool { return os.Getenv(EnvEmbedded) == "1" }

// Load reads the embedded mode from the environment (nil when it is off).
// The secret is read from its file, the file is deleted, and the file's
// name leaves the environment, so that nothing Vicent starts (a project's
// dev server, the agent) has a way to it.
func Load() (*Config, error) {
	if !Enabled() {
		return nil, nil
	}
	file := os.Getenv(EnvSecretFile)
	_ = os.Unsetenv(EnvSecretFile)
	if file == "" {
		return nil, fmt.Errorf("%s=1 needs %s: the file with the secret Brine's proxy sends", EnvEmbedded, EnvSecretFile)
	}
	st, err := os.Stat(file)
	if err != nil {
		return nil, fmt.Errorf("the embed secret's file cannot be read: %w", pathless(err))
	}
	if st.Mode().Perm()&0o077 != 0 {
		return nil, errors.New("the embed secret's file must be readable by its owner only (mode 0600)")
	}
	b, err := os.ReadFile(file)
	if err != nil {
		return nil, fmt.Errorf("the embed secret's file cannot be read: %w", pathless(err))
	}
	// The file goes as soon as it is read, before any port opens and before
	// any code of a project runs: that code runs as the same user and could
	// read it otherwise. A file that stays is a reason not to start.
	if err := os.Remove(file); err != nil {
		return nil, fmt.Errorf("the embed secret's file could not be deleted after reading it, so Vicent does not start: %w", pathless(err))
	}
	secret := strings.TrimSpace(string(b))
	if len(secret) < MinSecret || strings.ContainsAny(secret, " \t\r\n") {
		return nil, fmt.Errorf("the embed secret must be one line of at least %d characters", MinSecret)
	}
	c := &Config{secret: []byte(secret), PreviewListen: os.Getenv(EnvPreviewListen)}
	if c.PreviewListen == "" {
		c.PreviewListen = "127.0.0.1:7634"
	}
	host, _, err := net.SplitHostPort(c.PreviewListen)
	if err != nil || (host != "127.0.0.1" && host != "localhost") {
		return nil, fmt.Errorf("%s must be on 127.0.0.1", EnvPreviewListen)
	}
	return c, nil
}

// pathless is err without the file's name.
func pathless(err error) error {
	var pe *os.PathError
	if errors.As(err, &pe) {
		return pe.Err
	}
	return err
}

// New is a configuration with a given secret (for tests).
func New(secret, previewListen string) *Config {
	return &Config{secret: []byte(secret), PreviewListen: previewListen}
}

// Authorized reports whether the request carries the secret.
func (c *Config) Authorized(r *http.Request) bool {
	vals := r.Header.Values(HeaderSecret)
	if len(vals) != 1 {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(vals[0]), c.secret) == 1
}

// String never shows the secret.
func (c *Config) String() string { return "embedded (secret hidden)" }

// GoString never shows the secret.
func (c *Config) GoString() string { return c.String() }

// Origins are the origins the proxy gave for a connection.
type Origins struct {
	Parent, UI, Preview string
}

// OriginsOf reads the three origins of a request. Each must be a plain
// origin (scheme://host[:port]); they must differ from one another.
func OriginsOf(r *http.Request) (Origins, error) {
	var o Origins
	var ok bool
	if o.Parent, ok = Origin(r.Header.Get(HeaderParentOrigin)); !ok {
		return o, errors.New("bad " + HeaderParentOrigin)
	}
	if o.UI, ok = Origin(r.Header.Get(HeaderUIOrigin)); !ok {
		return o, errors.New("bad " + HeaderUIOrigin)
	}
	if o.Preview, ok = Origin(r.Header.Get(HeaderPreviewOrigin)); !ok {
		return o, errors.New("bad " + HeaderPreviewOrigin)
	}
	if o.Parent == o.UI || o.Parent == o.Preview || o.UI == o.Preview {
		return o, errors.New("the proxy's origins must differ from one another")
	}
	return o, nil
}

// Origin checks that s is an origin and nothing more (it goes into a
// Content-Security-Policy), and returns it in its usual form.
func Origin(s string) (string, bool) {
	if s == "" || len(s) > 300 || strings.ContainsAny(s, " \t\r\n;,'\"*<>\\") {
		return "", false
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return "", false
	}
	if u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" {
		return "", false
	}
	if u.Hostname() == "" {
		return "", false
	}
	return u.Scheme + "://" + strings.ToLower(u.Host), true
}

// StripHeaders removes every header of the contract.
func StripHeaders(h http.Header) {
	for k := range h {
		if len(k) >= len(HeaderPrefix) && strings.EqualFold(k[:len(HeaderPrefix)], HeaderPrefix) {
			delete(h, k)
		}
	}
}

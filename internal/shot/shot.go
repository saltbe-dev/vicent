// Package shot renders a design project's frames to images in a headless
// browser on this computer: one tab per frame, at the frame's size.
//
// The browser may only load the project's preview: every request of the
// page is checked against the preview's origin, everything not on this
// computer goes to a proxy that does not exist, and pop-ups are blocked.
// Its profile is a temporary folder in Vicent's own data, removed after.
package shot

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	"github.com/chromedp/cdproto/browser"
	"github.com/chromedp/cdproto/fetch"
	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/chromedp"
)

// Frame is one page to render.
type Frame struct {
	ID     string
	Path   string
	Width  int
	Height int
}

// Shot is a rendered frame.
type Shot struct {
	ID  string
	PNG []byte
}

// ErrNoBrowser means no Chromium-based browser was found.
var ErrNoBrowser = errors.New("no browser to take screenshots with: install Google Chrome, Chromium, Microsoft Edge or Brave (or set VICENT_BROWSER to one)")

// Shooter takes screenshots.
type Shooter struct {
	// Browser is the browser's program ("" finds one).
	Browser string
	// TempDir holds the browser's temporary profiles.
	TempDir string
	// Timeout bounds one frame (default 30s).
	Timeout time.Duration
	// NoSandbox turns off the browser's sandbox, for containers that cannot
	// give it one (VICENT_BROWSER_NO_SANDBOX=1). Leave it off elsewhere.
	NoSandbox bool
}

// Find looks for a Chromium-based browser: VICENT_BROWSER, then the usual
// places for each system.
func Find() string {
	if b := os.Getenv("VICENT_BROWSER"); b != "" {
		return b
	}
	var list []string
	switch runtime.GOOS {
	case "darwin":
		for _, app := range []string{"Google Chrome", "Chromium", "Microsoft Edge", "Brave Browser"} {
			list = append(list, "/Applications/"+app+".app/Contents/MacOS/"+app)
			if home, err := os.UserHomeDir(); err == nil {
				list = append(list, filepath.Join(home, "Applications", app+".app/Contents/MacOS", app))
			}
		}
	case "windows":
		for _, env := range []string{"ProgramFiles", "ProgramFiles(x86)", "LocalAppData"} {
			base := os.Getenv(env)
			if base == "" {
				continue
			}
			list = append(list,
				filepath.Join(base, `Google\Chrome\Application\chrome.exe`),
				filepath.Join(base, `Microsoft\Edge\Application\msedge.exe`),
				filepath.Join(base, `BraveSoftware\Brave-Browser\Application\brave.exe`),
				filepath.Join(base, `Chromium\Application\chrome.exe`))
		}
	default:
		for _, name := range []string{"google-chrome", "google-chrome-stable", "chromium", "chromium-browser", "microsoft-edge", "brave-browser", "chrome-headless-shell"} {
			if p, err := exec.LookPath(name); err == nil {
				list = append(list, p)
			}
		}
	}
	for _, p := range list {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	return ""
}

// Allowed reports whether the page may load u: only the preview's origin
// (data: and blob: never reach the network).
func Allowed(origin, u string) bool {
	if strings.HasPrefix(u, "data:") || strings.HasPrefix(u, "blob:") {
		return true
	}
	return u == origin || strings.HasPrefix(u, origin+"/")
}

// pageURL is the frame's page on the preview, refusing anything that would
// leave it.
func pageURL(origin, p string) (string, error) {
	o, err := url.Parse(origin)
	if err != nil || o.Scheme != "http" || o.Hostname() != "127.0.0.1" || o.Path != "" {
		return "", fmt.Errorf("not a preview: %q", origin)
	}
	if !strings.HasPrefix(p, "/") || strings.HasPrefix(p, "//") || strings.ContainsAny(p, "\\\r\n\t") {
		return "", fmt.Errorf("bad page path %q", p)
	}
	u, err := url.Parse(origin + p)
	if err != nil || u.Host != o.Host || u.Scheme != "http" {
		return "", fmt.Errorf("bad page path %q", p)
	}
	return u.String(), nil
}

// Shoot renders each frame from the preview at origin.
func (s *Shooter) Shoot(ctx context.Context, origin string, frames []Frame) ([]Shot, error) {
	bin := s.Browser
	if bin == "" {
		bin = Find()
	}
	if bin == "" {
		return nil, ErrNoBrowser
	}
	urls := make([]string, len(frames))
	for i, f := range frames {
		u, err := pageURL(origin, f.Path)
		if err != nil {
			return nil, err
		}
		if f.Width < 1 || f.Height < 1 || f.Width > 8000 || f.Height > 8000 {
			return nil, fmt.Errorf("bad size for %s", f.ID)
		}
		urls[i] = u
	}
	if err := os.MkdirAll(s.TempDir, 0o700); err != nil {
		return nil, err
	}
	profile, err := os.MkdirTemp(s.TempDir, "browser-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(profile)

	opts := append(chromedp.DefaultExecAllocatorOptions[:],
		chromedp.ExecPath(bin),
		chromedp.UserDataDir(profile),
		chromedp.Flag("block-new-web-contents", true),
		// Only this computer: everything else goes to a proxy that is not
		// there (loopback never uses a proxy).
		chromedp.ProxyServer("http://127.0.0.1:9"),
		chromedp.Flag("disable-extensions", true),
		chromedp.Flag("disable-component-update", true),
		chromedp.Flag("disable-sync", true),
		chromedp.Flag("hide-scrollbars", true),
		chromedp.Flag("mute-audio", true),
	)
	if s.NoSandbox {
		opts = append(opts, chromedp.NoSandbox)
	}
	actx, cancelA := chromedp.NewExecAllocator(ctx, opts...)
	defer cancelA()
	bctx, cancelB := chromedp.NewContext(actx)
	defer cancelB()
	if err := chromedp.Do(bctx); err != nil {
		return nil, fmt.Errorf("the browser did not start (%s): %w", bin, err)
	}
	if _, err := chromedp.CallBrowser(bctx, browser.SetDownloadBehavior, browser.SetDownloadBehaviorParams{Behavior: browser.SetDownloadBehaviorBehaviorDeny}); err != nil {
		return nil, err
	}
	out := make([]Shot, 0, len(frames))
	for i, f := range frames {
		png, err := s.one(bctx, origin, urls[i], f)
		if err != nil {
			return out, fmt.Errorf("frame %s: %w", f.ID, err)
		}
		out = append(out, Shot{ID: f.ID, PNG: png})
	}
	return out, nil
}

func (s *Shooter) one(bctx context.Context, origin, u string, f Frame) ([]byte, error) {
	timeout := s.Timeout
	if timeout == 0 {
		timeout = 30 * time.Second
	}
	tctx, cancel := chromedp.NewContext(bctx)
	defer cancel()
	tctx, cancelT := context.WithTimeout(tctx, timeout)
	defer cancelT()

	// Open the tab at the frame's size, then hold every request of the
	// page until it is checked.
	if err := chromedp.Do(tctx, chromedp.EmulateViewport(int64(f.Width), int64(f.Height))); err != nil {
		return nil, err
	}
	var last atomic.Int64 // when the page last asked for something
	last.Store(time.Now().UnixNano())
	paused := chromedp.Events(tctx, fetch.RequestPaused)
	go func() {
		for ev, err := range paused {
			if err != nil {
				return
			}
			last.Store(time.Now().UnixNano())
			if Allowed(origin, ev.Request.URL) {
				_, _ = chromedp.Call(tctx, fetch.ContinueRequest, fetch.ContinueRequestParams{RequestID: ev.RequestID})
			} else {
				_, _ = chromedp.Call(tctx, fetch.FailRequest, fetch.FailRequestParams{RequestID: ev.RequestID, ErrorReason: network.ErrorReasonBlockedByClient})
			}
		}
	}()
	if _, err := chromedp.Call(tctx, fetch.Enable, fetch.EnableParams{Patterns: []*fetch.RequestPattern{{URLPattern: "*"}}}); err != nil {
		return nil, err
	}
	err := chromedp.Do(tctx, chromedp.Navigate(u))
	if err == nil {
		// Wait for the page to stop loading things (Vite loads modules one
		// by one), then for its fonts and two paints.
		deadline := time.Now().Add(timeout / 2)
		for time.Now().Before(deadline) && time.Since(time.Unix(0, last.Load())) < 400*time.Millisecond {
			time.Sleep(50 * time.Millisecond)
		}
		err = chromedp.Do(tctx, chromedp.Evaluate[chromedp.Void](`(async () => {
			await document.fonts.ready;
			await new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r)));
		})()`, chromedp.EvalAwaitPromise))
	}
	var png []byte
	if err == nil {
		png, err = chromedp.Run(tctx, chromedp.CaptureScreenshot())
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(tctx.Err(), context.DeadlineExceeded) {
		return nil, errors.New("the page took too long to render")
	}
	return png, err
}

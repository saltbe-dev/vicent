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
	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/cdproto/fetch"
	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/cdproto/page"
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

// Session is a browser open on one preview.
type Session struct {
	s       *Shooter
	origin  string
	bctx    context.Context
	cancel  func()
	profile string
}

// Open starts the browser for the preview at origin. Close it after.
func (s *Shooter) Open(ctx context.Context, origin string) (*Session, error) {
	if _, err := pageURL(origin, "/"); err != nil {
		return nil, err
	}
	bin := s.Browser
	if bin == "" {
		bin = Find()
	}
	if bin == "" {
		return nil, ErrNoBrowser
	}
	if err := os.MkdirAll(s.TempDir, 0o700); err != nil {
		return nil, err
	}
	profile, err := os.MkdirTemp(s.TempDir, "browser-")
	if err != nil {
		return nil, err
	}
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
	bctx, cancelB := chromedp.NewContext(actx)
	se := &Session{s: s, origin: origin, bctx: bctx, profile: profile, cancel: func() {
		cancelB()
		cancelA()
		os.RemoveAll(profile)
	}}
	if err := chromedp.Do(bctx); err != nil {
		se.Close()
		return nil, fmt.Errorf("the browser did not start (%s): %w", bin, err)
	}
	if _, err := chromedp.CallBrowser(bctx, browser.SetDownloadBehavior, browser.SetDownloadBehaviorParams{Behavior: browser.SetDownloadBehaviorBehaviorDeny}); err != nil {
		se.Close()
		return nil, err
	}
	return se, nil
}

// Close stops the browser and removes its profile.
func (se *Session) Close() { se.cancel() }

// Shoot renders each frame from the preview at origin, at its size.
func (s *Shooter) Shoot(ctx context.Context, origin string, frames []Frame) ([]Shot, error) {
	for _, f := range frames {
		if err := f.check(origin); err != nil {
			return nil, err
		}
	}
	se, err := s.Open(ctx, origin)
	if err != nil {
		return nil, err
	}
	defer se.Close()
	out := make([]Shot, 0, len(frames))
	for _, f := range frames {
		png, err := se.PNG(f, 1)
		if err != nil {
			return out, fmt.Errorf("frame %s: %w", f.ID, err)
		}
		out = append(out, Shot{ID: f.ID, PNG: png})
	}
	return out, nil
}

func (f Frame) check(origin string) error {
	if _, err := pageURL(origin, f.Path); err != nil {
		return err
	}
	if f.Width < 1 || f.Height < 1 || f.Width > 8000 || f.Height > 8000 {
		return fmt.Errorf("bad size for %s", f.ID)
	}
	return nil
}

// PNG renders a frame; scale 2 doubles its pixels (for sharp exports).
func (se *Session) PNG(f Frame, scale float64) ([]byte, error) {
	var png []byte
	err := se.Page(f, scale, func(ctx context.Context) error {
		var err error
		png, err = chromedp.Run(ctx, chromedp.CaptureScreenshot())
		return err
	})
	return png, err
}

// PDF prints a frame on one page of its own size, as the screen shows it
// (text stays text).
func (se *Session) PDF(f Frame) ([]byte, error) {
	var pdf []byte
	err := se.Page(f, 1, func(ctx context.Context) error {
		if _, err := chromedp.Call(ctx, emulation.SetEmulatedMedia, emulation.SetEmulatedMediaParams{Media: "screen"}); err != nil {
			return err
		}
		var err error
		pdf, err = chromedp.Run(ctx, chromedp.PrintToPDF(func(p *page.PrintToPDFParams) {
			yes, no, zero := true, false, 0.0
			p.PaperWidth = float64(f.Width) / 96
			p.PaperHeight = float64(f.Height) / 96
			p.MarginTop, p.MarginBottom, p.MarginLeft, p.MarginRight = &zero, &zero, &zero, &zero
			p.PrintBackground = &yes
			p.PreferCSSPageSize = &no
			p.PageRanges = "1"
		}))
		return err
	})
	return pdf, err
}

// Page loads a frame in a new tab at its size and runs fn there once the
// page has rendered.
func (se *Session) Page(f Frame, scale float64, fn func(ctx context.Context) error) error {
	if err := f.check(se.origin); err != nil {
		return err
	}
	u, _ := pageURL(se.origin, f.Path)
	timeout := se.s.Timeout
	if timeout == 0 {
		timeout = 30 * time.Second
	}
	if scale <= 0 || scale > 3 {
		scale = 1
	}
	tctx, cancel := chromedp.NewContext(se.bctx)
	defer cancel()
	tctx, cancelT := context.WithTimeout(tctx, timeout)
	defer cancelT()

	// Open the tab at the frame's size, then hold every request of the
	// page until it is checked.
	err := chromedp.Do(tctx, chromedp.EmulateViewport(int64(f.Width), int64(f.Height), func(p *emulation.SetDeviceMetricsOverrideParams, _ *emulation.SetTouchEmulationEnabledParams) {
		p.DeviceScaleFactor = scale
	}))
	if err != nil {
		return err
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
			if Allowed(se.origin, ev.Request.URL) {
				_, _ = chromedp.Call(tctx, fetch.ContinueRequest, fetch.ContinueRequestParams{RequestID: ev.RequestID})
			} else {
				_, _ = chromedp.Call(tctx, fetch.FailRequest, fetch.FailRequestParams{RequestID: ev.RequestID, ErrorReason: network.ErrorReasonBlockedByClient})
			}
		}
	}()
	if _, err := chromedp.Call(tctx, fetch.Enable, fetch.EnableParams{Patterns: []*fetch.RequestPattern{{URLPattern: "*"}}}); err != nil {
		return err
	}
	err = chromedp.Do(tctx, chromedp.Navigate(u))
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
	if err == nil {
		err = fn(tctx)
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(tctx.Err(), context.DeadlineExceeded) {
		return errors.New("the page took too long to render")
	}
	return err
}

// TextBlock is a block of text on a frame, as the page lays it out.
type TextBlock struct {
	X          float64 `json:"x"`
	Y          float64 `json:"y"`
	W          float64 `json:"w"`
	H          float64 `json:"h"`
	Text       string  `json:"text"`
	Size       float64 `json:"size"`
	LineHeight float64 `json:"lineHeight"`
	Color      string  `json:"color"` // rrggbb
	Alpha      float64 `json:"alpha"`
	Bold       bool    `json:"bold"`
	Italic     bool    `json:"italic"`
	Align      string  `json:"align"`
	Font       string  `json:"font"`
	OneLine    bool    `json:"oneLine"`
}

// textsJS finds the blocks of plain text on the page (an element whose
// content is text and inline elements only, not transformed), hides their
// text, and returns them. What it cannot map stays in the picture.
const textsJS = `(() => {
  const inline = new Set(["B","STRONG","I","EM","SPAN","A","CODE","BR","SMALL","MARK","SUB","SUP","U","S","ABBR","TIME","LABEL","Q","KBD"]);
  const skip = new Set(["SCRIPT","STYLE","NOSCRIPT","TEXTAREA","INPUT","SELECT","OPTION","IFRAME","CANVAS","VIDEO","AUDIO","svg","SVG","MATH","TEMPLATE"]);
  const cv = document.createElement("canvas"); cv.width = cv.height = 1;
  const g = cv.getContext("2d", { willReadFrequently: true });
  const rgb = (c) => { g.clearRect(0, 0, 1, 1); g.fillStyle = "#000"; g.fillStyle = c; g.fillRect(0, 0, 1, 1); const d = g.getImageData(0, 0, 1, 1).data; return [d[0], d[1], d[2], d[3] / 255]; };
  const hex = (n) => n.toString(16).padStart(2, "0");
  const out = [], taken = [];
  for (const el of document.body.querySelectorAll("*")) {
    if (skip.has(el.tagName) || taken.some((t) => t.contains(el))) continue;
    let ok = true, text = false;
    for (const n of el.childNodes) {
      if (n.nodeType === 3) { if (n.textContent.trim()) text = true; }
      else if (n.nodeType === 1) {
        if (!inline.has(n.tagName) || [...n.querySelectorAll("*")].some((d) => !inline.has(d.tagName))) { ok = false; break; }
        if (n.textContent.trim()) text = true;
      }
    }
    if (!ok || !text) continue;
    const cs = getComputedStyle(el);
    if (cs.visibility !== "visible" || +cs.opacity < 0.05 || cs.transform !== "none" || cs.writingMode !== "horizontal-tb" || cs.backgroundClip === "text" || cs.webkitBackgroundClip === "text") continue;
    let hidden = false;
    for (let a = el.parentElement; a; a = a.parentElement) { const s = getComputedStyle(a); if (s.transform !== "none" || +s.opacity < 0.05) { hidden = true; break; } }
    if (hidden) continue;
    const range = document.createRange(); range.selectNodeContents(el);
    const r = range.getBoundingClientRect();
    if (r.width < 1 || r.height < 1 || r.right <= 0 || r.bottom <= 0 || r.left >= innerWidth || r.top >= innerHeight) continue;
    const [cr, cg, cb, ca] = rgb(cs.color);
    if (ca === 0) continue;
    const size = parseFloat(cs.fontSize), lh = parseFloat(cs.lineHeight);
    const lines = range.getClientRects();
    const tops = new Set([...lines].map((l) => Math.round(l.top)));
    out.push({ x: r.left, y: r.top, w: r.width, h: r.height, text: el.innerText.replace(/ /g, " ").trim(), size, lineHeight: isNaN(lh) ? 0 : lh,
      color: hex(cr) + hex(cg) + hex(cb), alpha: ca, bold: +cs.fontWeight >= 600, italic: cs.fontStyle === "italic",
      align: cs.textAlign === "start" ? "left" : cs.textAlign, font: cs.fontFamily, oneLine: tops.size <= 1 });
    taken.push(el);
    el.setAttribute("data-vicent-text", "");
  }
  const st = document.createElement("style");
  st.textContent = "[data-vicent-text],[data-vicent-text] *{color:transparent!important;-webkit-text-fill-color:transparent!important;text-shadow:none!important;text-decoration-color:transparent!important}";
  document.head.appendChild(st);
  return out;
})()`

// Slide renders a frame for a deck: its blocks of text, then its picture
// with that text hidden.
func (se *Session) Slide(f Frame, scale float64) ([]byte, []TextBlock, error) {
	var png []byte
	var texts []TextBlock
	err := se.Page(f, scale, func(ctx context.Context) error {
		var err error
		texts, err = chromedp.Run(ctx, chromedp.Evaluate[[]TextBlock](textsJS))
		if err != nil {
			return err
		}
		if err := chromedp.Do(ctx, chromedp.Evaluate[chromedp.Void](`new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r)))`, chromedp.EvalAwaitPromise)); err != nil {
			return err
		}
		png, err = chromedp.Run(ctx, chromedp.CaptureScreenshot())
		return err
	})
	return png, texts, err
}

package shot

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/chromedp"
)

//go:embed clock.js
var clockJS string

// MaxRecord is the longest recording, in seconds.
const MaxRecord = 30

// perPicture is the time a recording allows for each picture on top of the
// frame's timeout: a PNG at the frame's size on a small server, with room.
// Without it a few seconds of video (150 pictures at 30 a second) ran past
// the 30 s a still frame gets.
const perPicture = 800 * time.Millisecond

// Record plays a frame for seconds and writes one PNG per picture, fps a
// second, into dir as f00001.png, f00002.png… The page's time is held by
// Vicent's clock (clock.js), so each picture is its exact moment, however
// slow the computer: animations, timers and requestAnimationFrame all
// follow it. progress, when set, is told how many pictures are done of
// how many.
func (se *Session) Record(f Frame, scale, seconds float64, fps int, dir string, progress func(done, total int)) (int, error) {
	if seconds <= 0 || seconds > MaxRecord {
		return 0, fmt.Errorf("a recording is 1 to %d seconds", MaxRecord)
	}
	if fps < 1 || fps > 60 {
		return 0, errors.New("fps must be 1 to 60")
	}
	total := int(seconds*float64(fps) + 0.5)
	step := 1000 / float64(fps)
	n := 0
	err := se.page(f, scale, time.Duration(total)*perPicture, func(ctx context.Context) error {
		_, err := chromedp.Call(ctx, page.AddScriptToEvaluateOnNewDocument, page.AddScriptToEvaluateOnNewDocumentParams{Source: clockJS})
		return err
	}, func(ctx context.Context) error {
		if err := chromedp.Do(ctx, chromedp.Evaluate[chromedp.Void](`window.__vicentClock.freeze()`)); err != nil {
			return fmt.Errorf("the page's clock: %w", err)
		}
		for n < total {
			yes := true
			shot, err := chromedp.Call(ctx, page.CaptureScreenshot, page.CaptureScreenshotParams{Format: page.CaptureScreenshotFormatPng, FromSurface: &yes, OptimizeForSpeed: &yes})
			if err != nil {
				return err
			}
			png := shot.Data
			n++
			if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("f%05d.png", n)), png, 0o600); err != nil {
				return err
			}
			if progress != nil {
				progress(n, total)
			}
			if err := chromedp.Do(ctx, chromedp.Evaluate[chromedp.Void](fmt.Sprintf(`window.__vicentClock.step(%g)`, step), chromedp.EvalAwaitPromise)); err != nil {
				return err
			}
		}
		return nil
	})
	return n, err
}

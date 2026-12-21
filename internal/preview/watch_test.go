package preview_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
	"github.com/saltbe-dev/vicent/internal/shot"
)

// Vite draws its error over every open page. The watch counts it for a
// page only when that page loaded the module that failed; on the others
// the overlay goes and nothing is reported.
func TestViteOverlayOnlyOnItsPage(t *testing.T) {
	bin := shot.Find()
	if bin == "" {
		t.Skip("no browser")
	}
	watch, err := os.ReadFile("watch.js")
	if err != nil {
		t.Fatal(err)
	}
	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/w.js":
			w.Header().Set("Content-Type", "text/javascript")
			w.Write(watch)
		case "/src/pages/Home.tsx", "/src/pages/Quebrada.tsx":
			w.Header().Set("Content-Type", "text/javascript")
			w.Write([]byte(`document.body.insertAdjacentHTML("beforeend", "<h1>A page</h1>");`))
		default:
			page := map[string]string{"/home": "Home", "/quebrada": "Quebrada"}[r.URL.Path]
			if page == "" {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "text/html")
			// The overlay comes a little after the page, as Vite's does.
			fmt.Fprintf(w, `<!doctype html><html><body><script src="/w.js"></script><script src="/src/pages/%s.tsx"></script>
<script>
customElements.define("vite-error-overlay", class extends HTMLElement {
  constructor() { super(); this.attachShadow({mode: "open"}).innerHTML = '<div class="message-body">Failed to resolve import "missing-pkg" from "src/pages/Quebrada.tsx"</div><div class="file">/home/me/app/src/pages/Quebrada.tsx:3:22</div>'; }
});
setTimeout(() => document.body.appendChild(document.createElement("vite-error-overlay")), 400);
</script></body></html>`, page)
		}
	}))
	defer app.Close()
	parent := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprintf(w, `<!doctype html><html><body><script>
window.got = {};
addEventListener("message", (e) => { if (e.data && e.data.vicentWatch) got[e.source === frames[0] ? "home" : "quebrada"] = e.data.vicentWatch; });
</script>
<iframe src="%[1]s/home" onload="this.contentWindow.postMessage({vicentWatch:'report'}, '*')"></iframe>
<iframe src="%[1]s/quebrada" onload="this.contentWindow.postMessage({vicentWatch:'report'}, '*')"></iframe>
</body></html>`, app.URL)
	}))
	defer parent.Close()

	opts := append(chromedp.DefaultExecAllocatorOptions[:], chromedp.ExecPath(bin))
	if os.Getenv("VICENT_BROWSER_NO_SANDBOX") == "1" {
		opts = append(opts, chromedp.NoSandbox)
	}
	actx, cancel := chromedp.NewExecAllocator(context.Background(), opts...)
	defer cancel()
	ctx, cancel := chromedp.NewContext(actx)
	defer cancel()
	ctx, cancel = context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	type report struct {
		Overlay string `json:"overlay"`
	}
	if err := chromedp.Do(ctx, chromedp.Navigate(parent.URL)); err != nil {
		t.Fatal(err)
	}
	time.Sleep(3 * time.Second)
	got, err := chromedp.Run(ctx, chromedp.Evaluate[map[string]report](`window.got`))
	if err != nil {
		t.Fatal(err)
	}
	if got["quebrada"].Overlay == "" {
		t.Errorf("the broken page's own error was not reported: %+v", got)
	}
	if got["home"].Overlay != "" {
		t.Errorf("Home reported another page's error: %+v", got)
	}
}

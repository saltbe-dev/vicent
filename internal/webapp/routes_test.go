package webapp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRoutes(t *testing.T) {
	dir := t.TempDir()
	w := func(rel, text string) {
		p := filepath.Join(dir, rel)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(text), 0o644)
	}
	w("src/main.tsx", `<Route path="/conta" element={<A/>} /><Route path="/products/:id" />
const routes = [{ path: "/login", element: x }, { path: '/about/' }, { path: "*" }, { path: "relative" }]`)
	w("app/page.tsx", "x")
	w("app/(shop)/cart/page.tsx", "x")
	w("app/blog/[slug]/page.tsx", "x")
	w("pages/settings.tsx", "x")
	w("pages/_app.tsx", "x")
	w("pages/api/hello.ts", "x")
	w("src/routes/pricing/+page.svelte", "x")
	w("node_modules/lib/index.js", `{ path: "/never" }`)
	got := strings.Join(Routes(dir), " ")
	if got != "/ /about /cart /conta /login /pricing /settings" {
		t.Fatalf("routes: %s", got)
	}
}

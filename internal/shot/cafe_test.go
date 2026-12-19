package shot

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"
)

func TestSlideCafe(t *testing.T) {
	bin := Find()
	if bin == "" {
		t.Skip("no browser")
	}
	page, err := os.ReadFile("testdata/cafe.html")
	if err != nil {
		t.Fatal(err)
	}
	preview := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write(page)
	}))
	defer preview.Close()
	s := &Shooter{Browser: bin, TempDir: t.TempDir(), NoSandbox: os.Getenv("VICENT_BROWSER_NO_SANDBOX") == "1"}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	se, err := s.Open(ctx, preview.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer se.Close()
	_, lines, err := se.Slide(Frame{ID: "cafe", Path: "/", Width: 390, Height: 844}, 1)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]TextLine{}
	for _, l := range lines {
		got[l.Text] = l
	}
	// The title is one line, in one run, where the page has it.
	title, ok := got["O que vai ser hoje?"]
	if !ok || len(title.Runs) != 1 || !title.Runs[0].Bold || title.X != 20 || title.Runs[0].Size != 32 {
		t.Errorf("title: %+v", title)
	}
	// The cart bar: three runs of white text in a row, at their places.
	for text, align := range map[string]string{"Ver carrinho": "left", "4 itens": "center", "R$ 36,00": "right"} {
		l, ok := got[text]
		if !ok || len(l.Runs) != 1 || l.Runs[0].Color != "ffffff" || l.Align != align || l.Y < 770 || l.Y > 800 {
			t.Errorf("%s: %+v", text, l)
		}
	}
	if a := got["4 itens"].Runs; len(a) != 1 || a[0].Alpha < 0.79 || a[0].Alpha > 0.81 || a[0].Bold {
		t.Errorf("faded run: %+v", a)
	}
	if got["Ver carrinho"].X != 36 {
		t.Errorf("cart label at %v", got["Ver carrinho"].X)
	}
	// A paragraph keeps its lines as the browser broke them, and its bold run.
	p := got["Pedidos feitos até as 10h saem com pão de queijo"]
	if len(p.Runs) != 2 || p.Runs[1].Text != "pão de queijo" || !p.Runs[1].Bold || p.Runs[0].Bold {
		t.Errorf("paragraph: %+v", p)
	}
	if _, ok := got["estoque."]; !ok {
		t.Errorf("last line of the paragraph: %v", lines)
	}
	if r := got["R$ 12,00"]; r.Align != "right" {
		t.Errorf("price: %+v", r)
	}
	for _, l := range lines {
		for _, r := range l.Runs {
			if r.Width <= 0 || r.Text == "" {
				t.Errorf("run: %+v", r)
			}
		}
	}
}

// A stand-in for a project's dev server in tests: it serves every frame's
// page on $PORT, with the frame's id in big letters on a blue page.
package main

import (
	"fmt"
	"html"
	"net/http"
	"os"
	"strings"
)

func main() {
	// What the dev server was started with and what a request brought, for
	// the tests to read.
	http.HandleFunc("/__env", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		fmt.Fprintln(w, strings.Join(os.Environ(), "\n"))
		fmt.Fprintln(w, "--- request")
		for k, v := range r.Header {
			fmt.Fprintln(w, k+": "+strings.Join(v, ","))
		}
	})
	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimPrefix(r.URL.Path, "/frames/")
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprintf(w, `<!doctype html><html><body style="margin:0;background:rgb(0,0,255);color:#fff"><h1>%s</h1></body></html>`, html.EscapeString(id))
	})
	if err := http.ListenAndServe("127.0.0.1:"+os.Getenv("PORT"), nil); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

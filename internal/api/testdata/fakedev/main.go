// A stand-in for a project's dev server in tests: it serves every frame's
// page on $PORT, with the frame's id in big letters on a blue page.
package main

import (
	"fmt"
	"html"
	"io"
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
	// An app with a backend, when the dev script says where it is:
	// FAKE_API_PORT is the API its pages ask through this server,
	// FAKE_DB_PORT a service its own server asks before it answers /notes,
	// and with FAKE_SIGNIN /account is for who is signed in (a cookie named "session").
	page := func(w http.ResponseWriter, text string) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprintf(w, `<!doctype html><html><body><h1>%s</h1></body></html>`, html.EscapeString(text))
	}
	ask := func(port, path string) (string, error) {
		resp, err := http.Get("http://127.0.0.1:" + port + path)
		if err != nil {
			return "", fmt.Errorf("fetch failed: connect ECONNREFUSED 127.0.0.1:%s", port)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return string(b), nil
	}
	if port := os.Getenv("FAKE_API_PORT"); port != "" {
		http.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
			body, err := ask(port, r.URL.Path)
			if err != nil {
				http.Error(w, "Bad Gateway", http.StatusBadGateway)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, body)
		})
	}
	if port := os.Getenv("FAKE_DB_PORT"); port != "" {
		http.HandleFunc("/notes", func(w http.ResponseWriter, r *http.Request) {
			body, err := ask(port, "/notes")
			if err != nil {
				fmt.Fprintln(os.Stderr, "Error:", err)
				http.Error(w, "Internal Server Error", http.StatusInternalServerError)
				return
			}
			page(w, "notes: "+body)
		})
	}
	if os.Getenv("FAKE_SIGNIN") != "" {
		http.HandleFunc("/account", func(w http.ResponseWriter, r *http.Request) {
			c, err := r.Cookie("session")
			if err != nil {
				http.Redirect(w, r, "/login", http.StatusFound)
				return
			}
			page(w, "account of "+c.Value)
		})
	}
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

// Package sample is the preview-only layer of a project that came from a
// Brine session (docs/brine-embed.md, "A screen always opens"): what stands
// in, in Vicent's preview and nowhere else, for what the app could not get
// here. An answer for a request that failed, a cookie that says somebody is
// signed in, a small HTTP service on a port nobody answers.
//
// None of it is a file of the project: it is kept next to Vicent's state,
// applied where the preview passes requests on, and so it can never be in
// what goes back to the session.
package sample

import (
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Header marks an answer that is sample data, for the page's watch to see.
const Header = "X-Vicent-Sample"

// Limits of a layer.
const (
	MaxAnswers  = 40
	MaxBody     = 256 << 10
	MaxCookies  = 6
	MaxServices = 4
	maxTried    = 64
)

// Answer stands in for one request's answer.
type Answer struct {
	// Method is GET, POST…; "" is any.
	Method string `json:"method,omitempty"`
	// Path is the request's path, without the query. A segment that is "*"
	// matches any one segment.
	Path   string `json:"path"`
	Status int    `json:"status,omitempty"`
	// Type is the content type: JSON or plain text, nothing a browser runs.
	Type string `json:"type,omitempty"`
	Body string `json:"body"`
}

// Cookie is sent to the app with every request that does not have it: a
// sample of somebody signed in.
type Cookie struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// Service is a small HTTP service on a loopback port where the app's own
// server looks for one and nobody answers.
type Service struct {
	Port    int      `json:"port"`
	Answers []Answer `json:"answers"`
}

// Layer is everything that stands in for one project.
type Layer struct {
	Answers  []Answer  `json:"answers,omitempty"`
	Cookies  []Cookie  `json:"cookies,omitempty"`
	Services []Service `json:"services,omitempty"`
	// Tried are the causes a repair was already made for: one repair per
	// cause, whether it worked or not.
	Tried []string `json:"tried,omitempty"`
}

// Empty: nothing stands in for anything.
func (l *Layer) Empty() bool {
	return l == nil || len(l.Answers) == 0 && len(l.Cookies) == 0 && len(l.Services) == 0
}

var (
	methodRe = regexp.MustCompile(`^(GET|POST|PUT|PATCH|DELETE|HEAD)$`)
	tokenRe  = regexp.MustCompile(`^[A-Za-z0-9!#$%&'*+.^_|~-]{1,64}$`)
	valueRe  = regexp.MustCompile(`^[A-Za-z0-9!#$%&'()*+./:<=>?@\[\]^_{|}~-]{1,512}$`)
)

func cleanAnswers(in []Answer) []Answer {
	var out []Answer
	for _, a := range in {
		a.Method = strings.ToUpper(strings.TrimSpace(a.Method))
		if a.Method != "" && !methodRe.MatchString(a.Method) {
			continue
		}
		if i := strings.IndexAny(a.Path, "?#"); i >= 0 {
			a.Path = a.Path[:i]
		}
		if !strings.HasPrefix(a.Path, "/") || strings.HasPrefix(a.Path, "//") || len(a.Path) > 300 || strings.ContainsAny(a.Path, "\r\n\x00 ") || strings.HasPrefix(a.Path, "/__vicent") {
			continue
		}
		if a.Status < 200 || a.Status > 299 {
			a.Status = 200
		}
		// Only what a page reads as data: never a page or a script.
		switch t := strings.ToLower(strings.TrimSpace(strings.Split(a.Type, ";")[0])); t {
		case "text/plain", "text/csv":
			a.Type = t + "; charset=utf-8"
		default:
			a.Type = "application/json; charset=utf-8"
		}
		if len(a.Body) > MaxBody {
			continue
		}
		if len(out) == MaxAnswers {
			break
		}
		out = append(out, a)
	}
	return out
}

// Clean keeps of a layer what a layer may hold, and drops the rest. skip
// names the ports that are not for a sample service (Vicent's own).
func (l *Layer) Clean(skip func(port int) bool) {
	l.Answers = cleanAnswers(l.Answers)
	var cookies []Cookie
	for _, c := range l.Cookies {
		if tokenRe.MatchString(c.Name) && valueRe.MatchString(c.Value) && !strings.HasPrefix(strings.ToLower(c.Name), "vicent") && len(cookies) < MaxCookies {
			cookies = append(cookies, c)
		}
	}
	l.Cookies = cookies
	var services []Service
	seen := map[int]bool{}
	for _, s := range l.Services {
		if s.Port < 1024 || s.Port > 65535 || seen[s.Port] || skip != nil && skip(s.Port) || len(services) == MaxServices {
			continue
		}
		seen[s.Port] = true
		s.Answers = cleanAnswers(s.Answers)
		services = append(services, s)
	}
	l.Services = services
	if len(l.Tried) > maxTried {
		l.Tried = l.Tried[len(l.Tried)-maxTried:]
	}
}

// Merge adds what a repair found to the layer: a newer answer for the same
// request takes the older one's place.
func (l *Layer) Merge(more Layer) {
	for _, a := range more.Answers {
		l.Answers = put(l.Answers, a)
	}
	for _, c := range more.Cookies {
		at := -1
		for i, old := range l.Cookies {
			if old.Name == c.Name {
				at = i
			}
		}
		if at >= 0 {
			l.Cookies[at] = c
		} else {
			l.Cookies = append(l.Cookies, c)
		}
	}
	for _, s := range more.Services {
		at := -1
		for i, old := range l.Services {
			if old.Port == s.Port {
				at = i
			}
		}
		if at < 0 {
			l.Services = append(l.Services, s)
			continue
		}
		for _, a := range s.Answers {
			l.Services[at].Answers = put(l.Services[at].Answers, a)
		}
	}
}

func put(list []Answer, a Answer) []Answer {
	for i, old := range list {
		if old.Method == a.Method && old.Path == a.Path {
			list[i] = a
			return list
		}
	}
	return append(list, a)
}

// HasTried reports whether a repair was already made for a cause.
func (l *Layer) HasTried(cause string) bool {
	for _, t := range l.Tried {
		if t == cause {
			return true
		}
	}
	return false
}

// Match finds the answer for a request: an exact path before one with "*".
func Match(list []Answer, method, path string) (Answer, bool) {
	best, found := Answer{}, false
	for _, a := range list {
		if a.Method != "" && a.Method != method && !(a.Method == "GET" && method == "HEAD") {
			continue
		}
		if a.Path == path {
			return a, true
		}
		if !found && wild(a.Path, path) {
			best, found = a, true
		}
	}
	return best, found
}

func wild(pattern, path string) bool {
	if !strings.Contains(pattern, "*") {
		return false
	}
	ps, xs := strings.Split(pattern, "/"), strings.Split(path, "/")
	if len(ps) != len(xs) {
		return false
	}
	for i := range ps {
		if ps[i] != "*" && ps[i] != xs[i] {
			return false
		}
	}
	return true
}

// Failed reports whether an answer of the app is one a sample may stand in
// for: an error, a refusal, nothing there.
func Failed(status int) bool {
	return status >= 500 || status == 401 || status == 403 || status == 404
}

// Write sends an answer as the reply to a request.
func (a Answer) Write(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Type", a.Type)
	h.Set("Content-Length", strconv.Itoa(len(a.Body)))
	h.Set("Cache-Control", "no-store")
	h.Set(Header, "1")
	w.WriteHeader(a.Status)
	if r.Method != http.MethodHead {
		_, _ = w.Write([]byte(a.Body))
	}
}

// Load reads a project's layer (an empty one when there is none).
func Load(file string) *Layer {
	l := &Layer{}
	if b, err := os.ReadFile(file); err == nil {
		_ = json.Unmarshal(b, l)
	}
	return l
}

// Save writes a project's layer, next to Vicent's state.
func Save(file string, l *Layer) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	b, err := json.Marshal(l)
	if err != nil {
		return err
	}
	tmp := file + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, file)
}

// Services are the sample services of one open project, while they run.
type Services struct {
	mu   sync.Mutex
	srv  map[int]*http.Server
	used map[int]bool
}

// ErrBusy: something already listens on the port (the session's own
// service, through the tunnel: then no sample is needed).
var ErrBusy = errors.New("the port is in use")

// Start serves a sample service on its loopback port. A request it has no
// answer for gets an empty JSON object, so the app's server shows an empty
// screen and not an error.
func (s *Services) Start(svc Service) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.srv == nil {
		s.srv, s.used = map[int]*http.Server{}, map[int]bool{}
	}
	if old := s.srv[svc.Port]; old != nil {
		_ = old.Close()
		delete(s.srv, svc.Port)
	}
	ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(svc.Port)))
	if err != nil {
		return ErrBusy
	}
	answers, port := svc.Answers, svc.Port
	srv := &http.Server{ReadHeaderTimeout: 10 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.used[port] = true
		s.mu.Unlock()
		a, ok := Match(answers, r.Method, r.URL.Path)
		if !ok {
			a = Answer{Status: 200, Type: "application/json; charset=utf-8", Body: "{}"}
		}
		a.Write(w, r)
	})}
	s.srv[svc.Port] = srv
	go func() { _ = srv.Serve(ln) }()
	return nil
}

// Stop ends the service on a port (the session's own takes its place).
func (s *Services) Stop(port int) {
	s.mu.Lock()
	srv := s.srv[port]
	delete(s.srv, port)
	delete(s.used, port)
	s.mu.Unlock()
	if srv != nil {
		_ = srv.Close()
	}
}

// Close ends every service.
func (s *Services) Close() {
	s.mu.Lock()
	list := s.srv
	s.srv, s.used = nil, nil
	s.mu.Unlock()
	for _, srv := range list {
		_ = srv.Close()
	}
}

// Used are the ports whose sample service answered something, in order.
func (s *Services) Used() []int {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []int
	for p := range s.used {
		out = append(out, p)
	}
	for i := range out {
		for j := i + 1; j < len(out); j++ {
			if out[j] < out[i] {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	return out
}

// A stand-in for Brine, for walking Vicent's embedded mode and the bridge
// without Brine (docs/brine-embed.md): the page with the frame, the proxy
// in front of Vicent's two ports, and the part of Brine's server that
// sends a session's app to Vicent and takes its changes back. It follows
// the contract as Vicent reads it; it is a tool for this repository's
// tests by hand, not Brine.
//
//	go run ./internal/standin -secret-file <file> -app "Shop=/path/to/repo::/,/login"
//
// An app is name=repo:folder:paths[:preview], the repository standing for
// the session's work tree; preview is where the session's own dev server
// answers, for pictures of its screens. A port after "+" is a port of the
// session: the tunnel reaches it, at that port plus -shift on this machine
// (the session's "container" is this machine, where Vicent already
// listens on the port itself).
package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/saltbe-dev/vicent/internal/shot"
	"github.com/saltbe-dev/vicent/internal/tunnel/tunneltest"
)

type app struct {
	Name, Repo, Dir, Preview string
	Paths                    []string
	Ports                    []int
}

var (
	secret  string
	vicent  = flag.String("vicent", "127.0.0.1:7633", "Vicent's UI port")
	frames  = flag.String("frames", "127.0.0.1:7634", "Vicent's frames port")
	shift   = flag.Int("shift", 10000, "a session's port N is reached at N+shift on this machine")
	apps    = map[string]app{}
	mu      sync.Mutex
	tunnels = map[string]*tunneltest.Peer{}
)

const (
	parent  = "http://127.0.0.1:8600"
	ui      = "http://127.0.0.1:8633"
	preview = "http://127.0.0.1:8634"
)

type appFlags []string

func (a *appFlags) String() string     { return strings.Join(*a, " ") }
func (a *appFlags) Set(v string) error { *a = append(*a, v); return nil }

func proxy(target, secret string) http.Handler {
	u, _ := url.Parse("http://" + target)
	p := httputil.NewSingleHostReverseProxy(u)
	p.FlushInterval = -1
	d := p.Director
	p.Director = func(r *http.Request) {
		d(r)
		r.Host = target
		for k := range r.Header {
			if strings.HasPrefix(strings.ToLower(k), "x-vicent-") {
				r.Header.Del(k)
			}
		}
		if secret != "" {
			r.Header.Set("X-Vicent-Embed", secret)
		}
		r.Header.Set("X-Vicent-Parent-Origin", parent)
		r.Header.Set("X-Vicent-UI-Origin", ui)
		r.Header.Set("X-Vicent-Preview-Origin", preview)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The bridge is for Brine's server alone.
		if r.URL.Path == "/api/brine" || strings.HasPrefix(r.URL.Path, "/api/brine/") {
			http.NotFound(w, r)
			return
		}
		p.ServeHTTP(w, r)
	})
}

func git(dir string, env []string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(append(os.Environ(), "GIT_AUTHOR_NAME=Brine", "GIT_AUTHOR_EMAIL=brine@example.com", "GIT_COMMITTER_NAME=Brine", "GIT_COMMITTER_EMAIL=brine@example.com"), env...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git %s: %v: %s", args[0], err, strings.TrimSpace(string(out)))
	}
	return strings.TrimSpace(string(out)), nil
}

// snapshot is the session's work tree as one commit after HEAD, in a
// bundle: what is not committed and what is new included, what git ignores
// left out, the session's index, branch and files untouched.
func snapshot(repo string) (base, bundle string, err error) {
	tmp, err := os.MkdirTemp("", "standin")
	if err != nil {
		return "", "", err
	}
	idx := []string{"GIT_INDEX_FILE=" + filepath.Join(tmp, "index")}
	steps := [][]string{{"read-tree", "HEAD"}, {"add", "-A"}}
	for _, s := range steps {
		if _, err = git(repo, idx, s...); err != nil {
			return "", "", err
		}
	}
	tree, err := git(repo, idx, "write-tree")
	if err != nil {
		return "", "", err
	}
	if base, err = git(repo, nil, "commit-tree", tree, "-p", "HEAD", "-m", "Snapshot for Vicent"); err != nil {
		return "", "", err
	}
	if _, err = git(repo, nil, "update-ref", "refs/brine/vicent-base", base); err != nil {
		return "", "", err
	}
	bundle = filepath.Join(tmp, "session.bundle")
	_, err = git(repo, nil, "bundle", "create", "-q", bundle, "refs/brine/vicent-base")
	return base, bundle, err
}

var envFile = regexp.MustCompile(`^\.env(\.[A-Za-z0-9._-]+)?$`)

// settings are the app's .env* files: their names, and what they set.
func settings(dir string) (names []string, vars map[string]string) {
	vars = map[string]string{}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if e.IsDir() || !envFile.MatchString(e.Name()) || strings.HasSuffix(e.Name(), ".example") {
			continue
		}
		names = append(names, e.Name())
		b, _ := os.ReadFile(filepath.Join(dir, e.Name()))
		for _, line := range strings.Split(string(b), "\n") {
			line = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "export "))
			if k, v, ok := strings.Cut(line, "="); ok && !strings.HasPrefix(line, "#") {
				vars[strings.TrimSpace(k)] = strings.Trim(strings.TrimSpace(v), `"'`)
			}
		}
	}
	return names, vars
}

// stills takes a picture of each screen from the session's own preview.
func stills(a app) []byte {
	if a.Preview == "" {
		return nil
	}
	tmp, err := os.MkdirTemp("", "standin-shots")
	if err != nil {
		return nil
	}
	defer os.RemoveAll(tmp)
	sh := &shot.Shooter{TempDir: tmp, NoSandbox: os.Getenv("VICENT_BROWSER_NO_SANDBOX") == "1"}
	// As Brine does: <n>.png at 1280×800, <n>-phone.png at 390×844, and
	// paths.json from entry name to path; at most 5 paths.
	paths := a.Paths
	if len(paths) > 5 {
		paths = paths[:5]
	}
	var list []shot.Frame
	names := map[string]string{}
	for i, p := range paths {
		list = append(list,
			shot.Frame{ID: strconv.Itoa(i) + ".png", Path: p, Width: 1280, Height: 800},
			shot.Frame{ID: strconv.Itoa(i) + "-phone.png", Path: p, Width: 390, Height: 844})
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	got, err := sh.Shoot(ctx, a.Preview, list)
	if err != nil || len(got) == 0 {
		log.Printf("no pictures of %s: %v", a.Name, err)
		return nil
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	where := map[string]string{}
	for _, f := range list {
		where[f.ID] = f.Path
	}
	for _, g := range got {
		w, _ := zw.CreateHeader(&zip.FileHeader{Name: g.ID, Method: zip.Store})
		_, _ = w.Write(g.PNG)
		names[g.ID] = where[g.ID]
	}
	w, _ := zw.Create("paths.json")
	_ = json.NewEncoder(w).Encode(names)
	_ = zw.Close()
	return buf.Bytes()
}

// call is a request to Vicent as Brine's server makes it.
func call(method, path string, body io.Reader, contentType string) (*http.Response, []byte, error) {
	req, _ := http.NewRequest(method, "http://"+*vicent+path, body)
	req.Header.Set("X-Vicent-Embed", secret)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := http.DefaultTransport.RoundTrip(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, b, nil
}

func link(a app) string { return "standin:" + a.Name + ":" + a.Dir }

// open is "Open in Vicent".
func open(a app, replace bool) (int, []byte, error) {
	base, bundle, err := snapshot(a.Repo)
	if err != nil {
		return 0, nil, err
	}
	defer os.RemoveAll(filepath.Dir(bundle))
	names, _ := settings(filepath.Join(a.Repo, a.Dir))
	meta := map[string]any{"link": link(a), "name": a.Name, "session": "Session “" + a.Name + "”", "base": base, "dir": a.Dir, "paths": a.Paths, "missing": names, "replace": replace}
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	mp, _ := mw.CreateFormField("meta")
	_ = json.NewEncoder(mp).Encode(meta)
	bp, _ := mw.CreateFormFile("bundle", "session.bundle")
	b, _ := os.ReadFile(bundle)
	_, _ = bp.Write(b)
	if z := stills(a); z != nil {
		sp, _ := mw.CreateFormFile("stills", "stills.zip")
		_, _ = sp.Write(z)
	}
	_ = mw.Close()
	resp, out, err := call("POST", "/api/brine/projects", &buf, mw.FormDataContentType())
	if err != nil {
		return 0, nil, err
	}
	return resp.StatusCode, out, nil
}

// connect opens the tunnel for a project and lends it the app's settings.
func connect(a app, id string, env bool) string {
	mu.Lock()
	old := tunnels[id]
	delete(tunnels, id)
	mu.Unlock()
	if old != nil {
		old.Close()
	}
	said := ""
	if len(a.Ports) > 0 {
		var peer *tunneltest.Peer
		var err error
		for i := 0; i < 50; i++ { // the project opens a moment after it came
			peer, err = tunneltest.Open("ws://"+*vicent+"/api/brine/projects/"+id+"/tunnel", http.Header{"X-Vicent-Embed": {secret}}, func(port int) (net.Conn, error) {
				return net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(port+*shift), 5*time.Second)
			})
			if err == nil {
				break
			}
			time.Sleep(200 * time.Millisecond)
		}
		if err != nil {
			return "no tunnel: " + err.Error()
		}
		mu.Lock()
		tunnels[id] = peer
		mu.Unlock()
		said = fmt.Sprintf("tunnel: %+v", peer.Ports(a.Ports...))
	}
	if env {
		_, vars := settings(filepath.Join(a.Repo, a.Dir))
		b, _ := json.Marshal(map[string]any{"vars": vars})
		_, out, _ := call("POST", "/api/brine/projects/"+id+"/env", bytes.NewReader(b), "application/json")
		said += " settings: " + strings.TrimSpace(string(out))
	}
	return said
}

func byProject(id string) (app, bool) {
	_, b, err := call("GET", "/api/brine/projects/"+id, nil, "")
	if err != nil {
		return app{}, false
	}
	var st struct {
		Link string `json:"link"`
	}
	_ = json.Unmarshal(b, &st)
	for _, a := range apps {
		if link(a) == st.Link {
			return a, true
		}
	}
	return app{}, false
}

// review fetches what Vicent changed and says what it is.
func review(id string) (map[string]any, error) {
	a, ok := byProject(id)
	if !ok {
		return nil, fmt.Errorf("no session has this project")
	}
	resp, b, err := call("GET", "/api/brine/projects/"+id+"/bundle", nil, "")
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusNoContent {
		return map[string]any{"nothing": true}, nil
	}
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("%s", b)
	}
	head, base := resp.Header.Get("X-Vicent-Head"), resp.Header.Get("X-Vicent-Base")
	f, _ := os.CreateTemp("", "back-*.bundle")
	_, _ = f.Write(b)
	f.Close()
	defer os.Remove(f.Name())
	if _, err := git(a.Repo, nil, "fetch", "-q", f.Name(), "refs/heads/vicent:refs/brine/vicent-head"); err != nil {
		return nil, err
	}
	stat, _ := git(a.Repo, nil, "diff", "--stat", base, head)
	diff, _ := git(a.Repo, nil, "diff", base, head)
	return map[string]any{"head": head, "base": base, "stat": stat, "diff": diff}, nil
}

// accept is "Bring into session": a three-way merge into the work tree,
// nothing applied when it does not fit.
func accept(id, base, head string) error {
	a, ok := byProject(id)
	if !ok {
		return fmt.Errorf("no session has this project")
	}
	cmd := exec.Command("sh", "-c", `git diff --binary "$1" "$2" | git apply --3way --whitespace=nowarn`, "sh", base, head)
	cmd.Dir = a.Repo
	if out, err := cmd.CombinedOutput(); err != nil {
		_, _ = git(a.Repo, nil, "checkout", "--merge", ".")
		return fmt.Errorf("the session moved on in the same places; nothing was applied:\n%s", out)
	}
	b, _ := json.Marshal(map[string]string{"head": head})
	resp, out, err := call("POST", "/api/brine/projects/"+id+"/returned", bytes.NewReader(b), "application/json")
	if err != nil {
		return err
	}
	if resp.StatusCode != 200 {
		return fmt.Errorf("%s", out)
	}
	return nil
}

const page = `<!doctype html><meta charset=utf-8><meta name=viewport content="width=device-width,initial-scale=1">
<title>Brine (stand-in)</title>
<style>html,body{height:100%%;margin:0;background:#101418;color:#cbd5e1;font:13px system-ui}
body{display:flex;flex-direction:column}
header{display:flex;gap:8px;align-items:center;padding:8px 12px;border-bottom:1px solid #253040;flex-wrap:wrap}
header b{color:#fff} #log{margin-left:auto;opacity:.7;white-space:nowrap;overflow:hidden;text-overflow:ellipsis;max-width:40%%}
button{background:#1e293b;color:#e2e8f0;border:1px solid #334155;border-radius:8px;padding:8px 12px;font:inherit}
iframe{flex:1;border:0;width:100%%;min-height:0}
nav{display:flex;border-top:1px solid #253040}nav span{flex:1;text-align:center;padding:14px 0}
@media(min-width:700px){nav{display:none}}
dialog{background:#0f172a;color:#e2e8f0;border:1px solid #334155;border-radius:12px;max-width:min(720px,92vw);padding:16px}
dialog pre{max-height:50vh;overflow:auto;background:#020617;padding:10px;border-radius:8px;font-size:12px}</style>
<header><b>Brine</b>%s<label><input type=checkbox id=env> settings</label><label><input type=checkbox id=replace> replace</label><span id=log></span></header>
<iframe id=f src="%s/" allow="web-share; clipboard-write"></iframe>
<nav><span>Chats</span><span>Files</span><span>Vicent</span><span>More</span></nav>
<dialog id=d><h3>Review changes from Vicent</h3><pre id=stat></pre><pre id=diff></pre>
<button id=yes>Bring into session</button> <button id=no>Not now</button></dialog>
<script>
const UI='%s',f=document.getElementById('f'),log=document.getElementById('log'),d=document.getElementById('d');window.msgs=[];
const say=t=>log.textContent=t;
let cur=null;
addEventListener('message',async e=>{if(e.origin!==UI||e.source!==f.contentWindow)return;msgs.push(e.data);say(JSON.stringify(e.data));
  if(e.data&&e.data.vicentConnect){document.getElementById('log').textContent='Brine would open Accounts to connect '+e.data.vicentConnect.cli;return}
  if(e.data&&e.data.vicentSend){const id=e.data.vicentSend.project;const r=await(await fetch('/standin/review?project='+id)).json();
    if(r.error){say(r.error);return}if(r.nothing){say('nothing to review');return}
    cur={id,base:r.base,head:r.head};document.getElementById('stat').textContent=r.stat;document.getElementById('diff').textContent=r.diff;d.showModal()}});
document.getElementById('no').onclick=()=>d.close();
document.getElementById('yes').onclick=async()=>{const r=await(await fetch('/standin/accept?project='+cur.id+'&base='+cur.base+'&head='+cur.head,{method:'POST'})).json();
  d.close();if(r.error){say(r.error);alert(r.error);return}f.contentWindow.postMessage({vicentReturned:{project:cur.id}},UI);say('brought into the session')};
window.send=p=>f.contentWindow.postMessage({brine:'route',path:p},UI);
window.openApp=async name=>{say('sending '+name+'…');
  const r=await(await fetch('/standin/open?app='+encodeURIComponent(name)+'&env='+(document.getElementById('env').checked?1:0)+'&replace='+(document.getElementById('replace').checked?1:0),{method:'POST'})).json();
  window.last=r;say(JSON.stringify(r));if(r.path)send(r.path)};
</script>`

func main() {
	var list appFlags
	file := flag.String("secret-file", "", "a copy of the secret Vicent was started with")
	flag.Var(&list, "app", "name=repo:folder:paths[:preview][+port…]")
	clis := flag.String("clis", "", "a JSON file of the AI CLIs, sent as PUT /api/brine/clis at start")
	flag.Parse()
	if *clis != "" {
		go func() {
			b, err := os.ReadFile(*clis)
			if err != nil {
				log.Fatal(err)
			}
			for range 60 {
				if resp, _, err := call("PUT", "/api/brine/clis", bytes.NewReader(b), "application/json"); err == nil && resp.StatusCode == 200 {
					return
				}
				time.Sleep(time.Second)
			}
		}()
	}
	b, err := os.ReadFile(*file)
	if err != nil {
		log.Fatal(err)
	}
	secret = strings.TrimSpace(string(b))
	buttons := ""
	for _, v := range list {
		name, rest, _ := strings.Cut(v, "=")
		rest, ports, _ := strings.Cut(rest, "+")
		f := strings.SplitN(rest, ":", 4)
		if len(f) < 3 {
			log.Fatalf("app %q: name=repo:folder:paths", v)
		}
		a := app{Name: name, Repo: f[0], Dir: f[1], Paths: strings.Split(f[2], ",")}
		if len(f) == 4 {
			a.Preview = f[3]
		}
		for _, p := range strings.Split(ports, "+") {
			if n, err := strconv.Atoi(p); err == nil {
				a.Ports = append(a.Ports, n)
			}
		}
		apps[name] = a
		buttons += fmt.Sprintf(`<button onclick="openApp(%q)">Open in Vicent: %s</button>`, name, name)
	}
	answer := func(w http.ResponseWriter, v any, err error) {
		w.Header().Set("Content-Type", "application/json")
		if err != nil {
			v = map[string]string{"error": err.Error()}
		}
		_ = json.NewEncoder(w).Encode(v)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /standin/open", func(w http.ResponseWriter, r *http.Request) {
		a, ok := apps[r.URL.Query().Get("app")]
		if !ok {
			answer(w, nil, fmt.Errorf("no such app"))
			return
		}
		code, out, err := open(a, r.URL.Query().Get("replace") == "1")
		if err != nil {
			answer(w, nil, err)
			return
		}
		var v map[string]any
		_ = json.Unmarshal(out, &v)
		v["status"] = code
		if id, _ := v["id"].(string); id != "" && code < 300 {
			v["connect"] = connect(a, id, r.URL.Query().Get("env") == "1")
		} else if id != "" && code == http.StatusConflict {
			// The copy is kept as it is; the page opens it, and the tunnel follows.
			go connect(a, id, r.URL.Query().Get("env") == "1")
		}
		answer(w, v, nil)
	})
	mux.HandleFunc("GET /standin/review", func(w http.ResponseWriter, r *http.Request) {
		v, err := review(r.URL.Query().Get("project"))
		answer(w, v, err)
	})
	mux.HandleFunc("POST /standin/accept", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		answer(w, map[string]bool{"ok": true}, accept(q.Get("project"), q.Get("base"), q.Get("head")))
	})
	mux.HandleFunc("GET /standin/state", func(w http.ResponseWriter, r *http.Request) {
		_, b, err := call("GET", "/api/brine/projects/"+r.URL.Query().Get("project"), nil, "")
		w.Header().Set("Content-Type", "application/json")
		if err != nil {
			answer(w, nil, err)
			return
		}
		_, _ = w.Write(b)
	})
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprintf(w, page, buttons, ui, ui)
	})
	go func() { log.Fatal(http.ListenAndServe("127.0.0.1:8633", proxy(*vicent, secret))) }()
	go func() { log.Fatal(http.ListenAndServe("127.0.0.1:8634", proxy(*frames, ""))) }()
	log.Fatal(http.ListenAndServe("127.0.0.1:8600", mux))
}

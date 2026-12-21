// Command vicent is Vicent's core: the daemon (`vicent up`) that the
// desktop app and the web UI talk to, and a small CLI for it.
package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"github.com/saltbe-dev/vicent/internal/clienv"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/saltbe-dev/vicent/internal/agent"
	"github.com/saltbe-dev/vicent/internal/api"
	"github.com/saltbe-dev/vicent/internal/embed"
	"github.com/saltbe-dev/vicent/internal/events"
	"github.com/saltbe-dev/vicent/internal/mcpserver"
	"github.com/saltbe-dev/vicent/internal/paths"
	"github.com/saltbe-dev/vicent/internal/shot"
	"github.com/saltbe-dev/vicent/internal/state"
	"github.com/saltbe-dev/vicent/internal/video"
)

// version is the build's version: scripts/build-linux.sh sets it.
var version = "0.1.0-dev"

const usage = `Vicent: your AI creative copilot.

Usage:
  vicent up [--listen 127.0.0.1:7633]   start Vicent (foreground)
  vicent ui [--open]                    print (or open) the sign-in link of the web UI
  vicent folders ls|allow PATH|rm PATH  folders Vicent may read and write
  vicent project ls                     list projects
  vicent project new NAME DIR           new design project from Vicent's template
  vicent project add DIR                open an existing web project in Vicent
  vicent mcp stdio --project ID         the Vicent MCP server (started by the agent)
  vicent mcp stdio --video ID           the same, with the video tools for a video
  vicent version
`

func main() {
	// The AI CLIs' sign-ins leave the environment first: nothing Vicent
	// starts inherits them, and its own /proc/<pid>/environ has none.
	clienv.Scrub()
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "up":
		err = up(os.Args[2:])
	case "ui":
		err = ui(os.Args[2:])
	case "folders":
		err = foldersCmd(os.Args[2:])
	case "project", "projects":
		err = projectCmd(os.Args[2:])
	case "mcp":
		err = mcpCmd(os.Args[2:])
	case "version", "--version":
		fmt.Println("vicent", version)
	case "help", "-h", "--help":
		fmt.Print(usage)
	default:
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "vicent:", err)
		os.Exit(1)
	}
}

func loadKey(path string) ([]byte, error) {
	b, err := os.ReadFile(path)
	if err == nil {
		k, err := hex.DecodeString(strings.TrimSpace(string(b)))
		if err == nil && len(k) == 32 {
			return k, nil
		}
	}
	k := make([]byte, 32)
	if _, err := rand.Read(k); err != nil {
		return nil, err
	}
	return k, os.WriteFile(path, []byte(hex.EncodeToString(k)+"\n"), 0o600)
}

func up(args []string) error {
	fs := flag.NewFlagSet("up", flag.ExitOnError)
	listen := fs.String("listen", envOr("VICENT_LISTEN", "127.0.0.1:7633"), "web UI address (this computer only)")
	_ = fs.Parse(args)
	// Inside Brine (docs/brine-embed.md). Read first: the way to the secret
	// leaves the environment before anything else is started.
	emb, err := embed.Load()
	if err != nil {
		return err
	}
	host, _, err := net.SplitHostPort(*listen)
	if err != nil || (host != "127.0.0.1" && host != "localhost") {
		return errors.New("--listen must be on 127.0.0.1: Vicent is reached only from this computer for now")
	}
	dir := paths.DataDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	sock := paths.Socket(dir)
	if c, err := net.DialTimeout("unix", sock, time.Second); err == nil {
		c.Close()
		return errors.New("Vicent is already running")
	}
	_ = os.Remove(sock)
	st, err := state.Open(paths.State(dir))
	if err != nil {
		return err
	}
	key, err := loadKey(paths.Key(dir))
	if err != nil {
		return err
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	self, err := os.Executable()
	if err != nil {
		return err
	}
	runner := &agent.Runner{Bin: envOr("VICENT_CLAUDE_BIN", "claude"), Self: self, RunsDir: paths.Runs(dir), Bins: map[string]string{
		agent.Codex: envOr("VICENT_CODEX_BIN", "codex"), agent.Gemini: envOr("VICENT_GEMINI_BIN", "gemini"), agent.Antigravity: envOr("VICENT_AGY_BIN", "agy")}, CodexHome: filepath.Join(dir, "codex-home")}
	srv := api.New(st, events.New(), runner, key, log)
	srv.Data = dir
	srv.Shooter = &shot.Shooter{TempDir: filepath.Join(dir, "tmp"), NoSandbox: os.Getenv("VICENT_BROWSER_NO_SANDBOX") == "1"}
	if srv.Images, err = api.OpenImages(paths.Presets(dir), paths.Photos(dir), filepath.Join(dir, "tmp")); err != nil {
		return err
	}
	ff, ferr := video.Find()
	if ferr != nil {
		log.Info("no ffmpeg: videos cannot be added", "hint", ferr.Error())
	}
	if err := srv.OpenVideos(filepath.Join(dir, "videos"), ff); err != nil {
		return err
	}
	if emb != nil {
		runner.Embedded = true
		if err := srv.Embedded(emb, dir); err != nil {
			return err
		}
	}

	wl, err := net.Listen("tcp", *listen)
	if err != nil {
		return err
	}
	srv.Port = wl.Addr().(*net.TCPAddr).Port
	var cl net.Listener
	private(func() { cl, err = net.Listen("unix", sock) })
	if err != nil {
		return err
	}
	_ = os.Chmod(sock, 0o600)
	_ = os.WriteFile(paths.Addr(dir), []byte(srv.UIOrigin()+"\n"), 0o600)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go srv.Watch(ctx)
	web := &http.Server{Handler: srv.Web(), ReadHeaderTimeout: 10 * time.Second}
	ctl := &http.Server{Handler: srv.Control(), ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = web.Serve(wl) }()
	go func() { _ = ctl.Serve(cl) }()
	if emb != nil {
		log.Info("vicent is up inside Brine", "ui", srv.UIOrigin(), "frames", srv.Shared.Origin(), "data", dir)
	} else {
		log.Info("vicent is up", "ui", srv.UIOrigin(), "data", dir)
		fmt.Fprintln(os.Stderr, "Open the UI with `vicent ui --open` (or the desktop app).")
	}
	<-ctx.Done()
	log.Info("stopping")
	sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = web.Shutdown(sctx)
	_ = ctl.Shutdown(sctx)
	srv.Close()
	_ = os.Remove(sock)
	_ = os.Remove(paths.Addr(dir))
	return nil
}

func envOr(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}

// call asks the running daemon over its control socket.
func call(method, path string, body, out any) error {
	sock := paths.Socket(paths.DataDir())
	c := &http.Client{Timeout: 5 * time.Minute, Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "unix", sock)
	}}}
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, "http://vicent"+path, r)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.Do(req)
	if err != nil {
		return errors.New("Vicent is not running: start it with `vicent up`")
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		var e struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(b, &e) == nil && e.Error != "" {
			return errors.New(e.Error)
		}
		return fmt.Errorf("%s", resp.Status)
	}
	if out != nil {
		return json.Unmarshal(b, out)
	}
	return nil
}

func ui(args []string) error {
	fs := flag.NewFlagSet("ui", flag.ExitOnError)
	open := fs.Bool("open", false, "open it in the browser")
	_ = fs.Parse(args)
	var out struct {
		URL string `json:"url"`
	}
	if err := call(http.MethodGet, "/api/sign-in", nil, &out); err != nil {
		return err
	}
	fmt.Println(out.URL)
	if *open {
		return openBrowser(out.URL)
	}
	return nil
}

func openBrowser(u string) error {
	switch runtime.GOOS {
	case "darwin":
		return start(exec.Command("open", u))
	case "windows":
		return start(exec.Command("rundll32", "url.dll,FileProtocolHandler", u))
	}
	return start(exec.Command("xdg-open", u))
}

func abs(p string) string {
	if strings.HasPrefix(p, "~/") {
		home, _ := os.UserHomeDir()
		p = filepath.Join(home, p[2:])
	}
	a, err := filepath.Abs(p)
	if err != nil {
		return p
	}
	return a
}

func foldersCmd(args []string) error {
	var out struct {
		Folders []string `json:"folders"`
	}
	switch {
	case len(args) == 0 || args[0] == "ls":
		if err := call(http.MethodGet, "/api/folders", nil, &out); err != nil {
			return err
		}
	case args[0] == "allow" && len(args) == 2:
		if err := call(http.MethodPost, "/api/folders", map[string]string{"path": abs(args[1])}, &out); err != nil {
			return err
		}
	case args[0] == "rm" && len(args) == 2:
		if err := call(http.MethodDelete, "/api/folders", map[string]string{"path": abs(args[1])}, &out); err != nil {
			return err
		}
	default:
		return errors.New("usage: vicent folders ls|allow PATH|rm PATH")
	}
	for _, f := range out.Folders {
		fmt.Println(f)
	}
	return nil
}

func projectCmd(args []string) error {
	switch {
	case len(args) == 0 || args[0] == "ls":
		var out struct {
			Projects []struct {
				ID      string `json:"id"`
				Name    string `json:"name"`
				Dir     string `json:"dir"`
				Allowed bool   `json:"allowed"`
			} `json:"projects"`
		}
		if err := call(http.MethodGet, "/api/projects", nil, &out); err != nil {
			return err
		}
		tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "ID\tNAME\tFOLDER")
		for _, p := range out.Projects {
			d := p.Dir
			if !p.Allowed {
				d += " (folder not allowed)"
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\n", p.ID, p.Name, d)
		}
		return tw.Flush()
	case args[0] == "new" && len(args) == 3:
		var p state.Project
		if err := call(http.MethodPost, "/api/projects", map[string]string{"name": args[1], "dir": abs(args[2])}, &p); err != nil {
			return err
		}
		fmt.Println(p.ID)
		return nil
	case args[0] == "add" && len(args) == 2:
		var p state.Project
		if err := call(http.MethodPost, "/api/projects/import", map[string]string{"dir": abs(args[1])}, &p); err != nil {
			return err
		}
		fmt.Println(p.ID)
		return nil
	}
	return errors.New("usage: vicent project ls | new NAME DIR | add DIR")
}

func mcpCmd(args []string) error {
	if len(args) == 0 || args[0] != "stdio" {
		return errors.New("usage: vicent mcp stdio --project ID | --video ID")
	}
	fs := flag.NewFlagSet("mcp", flag.ExitOnError)
	project := fs.String("project", "", "project id")
	vid := fs.String("video", "", "video id")
	files := fs.String("files", "", "the project's folder, for the file tools")
	readOnly := fs.Bool("read-only", false, "only the file tools that read")
	att := fs.String("attach", "", "the folder of the files attached to the request")
	noPDF := fs.Bool("attach-no-pdf", false, "the CLI cannot give its model a PDF")
	_ = fs.Parse(args[1:])
	if (*project == "") == (*vid == "") {
		return errors.New("give --project or --video")
	}
	s := &mcpserver.Server{Project: *project, Video: *vid, Files: *files, ReadOnly: *readOnly, Attach: *att, AttachNoPDF: *noPDF, Socket: paths.Socket(paths.DataDir())}
	return s.Serve(os.Stdin, os.Stdout)
}

// start starts a helper with the allowed variables only.
func start(cmd *exec.Cmd) error {
	cmd.Env = clienv.Base()
	return cmd.Start()
}

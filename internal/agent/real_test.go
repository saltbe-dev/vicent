package agent

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"github.com/saltbe-dev/vicent/internal/clienv"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Real runs: each CLI installed here, started by its runner as Vicent
// starts it, against a fake model server that asks for Vicent's read_project_file
// on hello.txt and then says what it read. It shows the CLI took Vicent's
// MCP server, approved its tool, ran it, and that the runner read its
// stream. Skipped for a CLI that is not installed.

// fakeModel answers as the OpenAI Responses API (Codex) and as the Gemini
// API (Gemini CLI, Antigravity's gateway).
func fakeModel(t *testing.T) string {
	return fakeModelWith(t, func(body string) (string, string, string) {
		if strings.Contains(body, "HELLO-FROM-FILE") {
			return "", "", "The file says HELLO-FROM-FILE."
		}
		return "read_project_file", `{"path":"hello.txt"}`, "The file says ."
	})
}

// fakeModelWith answers as step says: a call of Vicent's tool (with its
// arguments as JSON), or else a text.
func fakeModelWith(t *testing.T, step func(body string) (tool, args, text string)) string {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		body := string(b)
		tool, args, text := step(body)
		if strings.Contains(r.URL.Path, "GenerateContent") || strings.Contains(r.URL.Path, "generateContent") {
			part, _ := json.Marshal(map[string]string{"text": text})
			switch {
			case tool == "":
			case strings.Contains(body, `"call_mcp_tool"`):
				part = []byte(`{"functionCall":{"name":"call_mcp_tool","args":{"ServerName":"vicent","ToolName":"` + tool + `","Arguments":` + args + `}}}`)
			case strings.Contains(body, `"mcp_vicent_`+tool+`"`):
				part = []byte(`{"functionCall":{"name":"mcp_vicent_` + tool + `","args":` + args + `}}`)
			}
			out := `{"candidates":[{"content":{"role":"model","parts":[` + string(part) + `]},"finishReason":"STOP","index":0}],"usageMetadata":{"promptTokenCount":5,"candidatesTokenCount":3,"totalTokenCount":8}}`
			if strings.Contains(r.URL.Path, "stream") {
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprintf(w, "data: %s\r\n\r\n", out)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, out)
			return
		}
		if !strings.HasSuffix(r.URL.Path, "/responses") {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		ev := func(name, data string) { fmt.Fprintf(w, "event: %s\ndata: %s\n\n", name, data) }
		ev("response.created", `{"type":"response.created","response":{"id":"resp_1"}}`)
		if tool != "" && strings.Contains(body, `"mcp__vicent"`) {
			a, _ := json.Marshal(args)
			ev("response.output_item.done", `{"type":"response.output_item.done","item":{"type":"function_call","id":"fc_1","call_id":"call_1","name":"`+tool+`","namespace":"mcp__vicent","arguments":`+string(a)+`}}`)
		} else {
			tx, _ := json.Marshal(text)
			ev("response.output_item.done", `{"type":"response.output_item.done","item":{"type":"message","role":"assistant","id":"msg_1","content":[{"type":"output_text","text":`+string(tx)+`}]}}`)
		}
		ev("response.completed", `{"type":"response.completed","response":{"id":"resp_1","usage":{"input_tokens":5,"output_tokens":3,"total_tokens":8}}}`)
	})}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	return "http://" + ln.Addr().String()
}

// vicentBin builds Vicent, the MCP server the CLIs start.
func vicentBin(t *testing.T) string {
	bin := filepath.Join(t.TempDir(), "vicent")
	cmd := exec.Command("go", "build", "-o", bin, "../../cmd/vicent")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	return bin
}

func TestRealCLIs(t *testing.T) {
	var have []string
	for _, id := range []string{Codex, Gemini, Antigravity} {
		if _, err := exec.LookPath(id); err == nil {
			have = append(have, id)
		}
	}
	if len(have) == 0 {
		t.Skip("no CLI other than Claude Code is installed here")
	}
	url := fakeModel(t)
	self := vicentBin(t)
	for _, id := range have {
		t.Run(id, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			project := t.TempDir()
			os.WriteFile(filepath.Join(project, "hello.txt"), []byte("HELLO-FROM-FILE\n"), 0o644)
			os.WriteFile(filepath.Join(project, ".env"), []byte("SECRET=never\n"), 0o600)
			req := Request{CLI: id, ProjectID: "p1", Dir: project, Prompt: "Read hello.txt"}
			r := realRunner(t, id, url, self, home, &req)
			var tools []string
			ctx, cancel := contextTimeout(90 * time.Second)
			defer cancel()
			res, err := r.Run(ctx, req, func(m Message) {
				if m.Kind == "tool" {
					tools = append(tools, m.Text)
				}
			})
			if err != nil {
				t.Fatalf("run: %v", err)
			}
			if !strings.Contains(res.Text, "HELLO-FROM-FILE") || strings.Join(tools, ",") != "Read hello.txt" || res.Session == "" {
				t.Fatalf("text %q tools %q session %q", res.Text, tools, res.Session)
			}
			// The conversation goes on where it was.
			req.Session, req.Prompt = res.Session, "Again"
			res2, err := r.Run(ctx, req, func(Message) {})
			if err != nil || res2.Session != res.Session {
				t.Fatalf("resume: %v, session %q then %q", err, res.Session, res2.Session)
			}
			b, _ := json.Marshal(res2)
			t.Logf("%s: %s", id, b)
		})
	}
}

// realRunner is a Runner that starts the CLI id against the fake model at url.
func realRunner(t *testing.T, id, url, self, home string, req *Request) *Runner {
	r := &Runner{Self: self, RunsDir: filepath.Join(home, "runs")}
	switch id {
	case Codex:
		os.MkdirAll(filepath.Join(home, "codex"), 0o700)
		clienv.Keep(map[string]string{"CODEX_HOME": filepath.Join(home, "codex"), "OPENAI_API_KEY": "sk-fake"})
		r.Extra = map[string][]string{Codex: {"-c", "model_provider=fake", "-c", `model_providers.fake.name="fake"`,
			"-c", `model_providers.fake.base_url="` + url + `/v1"`, "-c", `model_providers.fake.env_key="OPENAI_API_KEY"`,
			"-c", `model_providers.fake.wire_api="responses"`}}
		req.Model = "test-model"
	case Gemini:
		os.MkdirAll(filepath.Join(home, ".gemini"), 0o700)
		os.WriteFile(filepath.Join(home, ".gemini", "settings.json"), []byte(`{"security":{"auth":{"selectedType":"gemini-api-key"}}}`), 0o600)
		clienv.Keep(map[string]string{"GEMINI_API_KEY": "fake", "GOOGLE_GEMINI_BASE_URL": url})
		req.Model = "gemini-test"
	case Antigravity:
		clienv.Keep(map[string]string{"AGY_LLM_GATEWAY_URL": url, "AGY_LLM_GATEWAY_API_KEY": "fake"})
	}
	return r
}

func contextTimeout(d time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), d)
}

// TestRealAttach: what each CLI gives its model of an attached picture and
// PDF, through Vicent's view_attachment. It says which kinds each model
// really sees (attach.go's Reads must agree).
func TestRealAttach(t *testing.T) {
	var have []string
	for _, id := range []string{Codex, Gemini, Antigravity} {
		if _, err := exec.LookPath(id); err == nil {
			have = append(have, id)
		}
	}
	if len(have) == 0 {
		t.Skip("no CLI other than Claude Code is installed here")
	}
	// A real 1×1 PNG and a small PDF.
	png, _ := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==")
	pdf := []byte("%PDF-1.4\n1 0 obj<</Type/Catalog/Pages 2 0 R>>endobj 2 0 obj<</Type/Pages/Kids[]/Count 0>>endobj\ntrailer<</Root 1 0 R>>\n%%EOF\n")
	b64 := map[string]string{"png": base64.StdEncoding.EncodeToString(png), "pdf": base64.StdEncoding.EncodeToString(pdf)}
	url := fakeModelWith(t, func(body string) (string, string, string) {
		kind := "png"
		if strings.Contains(body, "VIEW-PDF") {
			kind = "pdf"
		}
		if !strings.Contains(body, "Attached file") {
			id := map[string]string{"png": "aaaaaaaaaaaaaaaa", "pdf": "bbbbbbbbbbbbbbbb"}[kind]
			return "view_attachment", `{"id":"` + id + `"}`, "no tool"
		}
		switch {
		case kind == "pdf" && strings.Contains(body, `\"blob\"`):
			return "", "", "NOT-SEEN-pdf (as text)"
		case strings.Contains(body, b64[kind]):
			return "", "", "SAW-" + kind
		case kind == "png" && (strings.Contains(body, "inlineData") || strings.Contains(body, "input_image")):
			return "", "", "SAW-png-changed"
		}
		return "", "", "NOT-SEEN-" + kind
	})
	self := vicentBin(t)
	for _, id := range have {
		t.Run(id, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			project := t.TempDir()
			att := filepath.Join(home, "attachments", "p1")
			for fid, f := range map[string]struct {
				name string
				data []byte
				kind string
			}{"aaaaaaaaaaaaaaaa": {"dot.png", png, "image"}, "bbbbbbbbbbbbbbbb": {"guide.pdf", pdf, "pdf"}} {
				os.MkdirAll(filepath.Join(att, fid), 0o700)
				os.WriteFile(filepath.Join(att, fid, f.name), f.data, 0o600)
				mime := map[string]string{"image": "image/png", "pdf": "application/pdf"}[f.kind]
				meta, _ := json.Marshal(map[string]any{"id": fid, "name": f.name, "kind": f.kind, "mime": mime, "size": len(f.data)})
				os.WriteFile(filepath.Join(att, fid, "meta.json"), meta, 0o600)
			}
			for _, kind := range []string{"png", "pdf"} {
				req := Request{CLI: id, ProjectID: "p1", Dir: project, Prompt: "VIEW-" + strings.ToUpper(kind), Attach: att}
				r := realRunner(t, id, url, self, home, &req)
				ctx, cancel := contextTimeout(90 * time.Second)
				res, err := r.Run(ctx, req, func(Message) {})
				cancel()
				if err != nil {
					t.Fatalf("%s: %v", kind, err)
				}
				t.Logf("%s %s: %s", id, kind, res.Text)
				want := "SAW-" + kind
				if !Reads(id, map[string]string{"png": "image", "pdf": "pdf"}[kind], false) {
					want = "NOT-SEEN-" + kind
				}
				if !strings.HasPrefix(res.Text, want) {
					t.Errorf("%s %s: the model got %q, want %s", id, kind, res.Text, want)
				}
			}
		})
	}
}

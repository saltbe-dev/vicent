// A stand-in for Claude Code in tests: it reads the request on stdin, does
// what the request's keywords say, and writes stream-json like `claude -p`.
package main

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"regexp"
	"strings"
	"time"
)

func emit(v any) {
	b, _ := json.Marshal(v)
	fmt.Println(string(b))
}

func tool(name string, input map[string]any) {
	emit(map[string]any{"type": "assistant", "message": map[string]any{"content": []any{
		map[string]any{"type": "tool_use", "name": name, "input": input}}}})
}

func main() {
	var mcpConfig, resume string
	for i, a := range os.Args {
		if a == "--mcp-config" && i+1 < len(os.Args) {
			mcpConfig = os.Args[i+1]
		}
		if a == "--resume" && i+1 < len(os.Args) {
			resume = os.Args[i+1]
		}
	}
	b, _ := io.ReadAll(os.Stdin)
	prompt := string(b)
	// A plan's limit, as Claude Code says it: an event with when it comes
	// back, then an error result.
	if strings.Contains(prompt, "HIT THE LIMIT") {
		emit(map[string]any{"type": "system", "subtype": "init", "session_id": "fake-limit"})
		emit(map[string]any{"type": "rate_limit_event", "rate_limit_info": map[string]any{"status": "rejected", "resetsAt": time.Now().Add(3 * time.Hour).Unix()}})
		emit(map[string]any{"type": "result", "subtype": "success", "is_error": true, "result": "Claude AI usage limit reached", "session_id": "fake-limit"})
		return
	}
	// Says which model it was asked for.
	if strings.Contains(prompt, "WHICH MODEL") {
		model := ""
		for i, a := range os.Args {
			if a == "--model" && i+1 < len(os.Args) {
				model = os.Args[i+1]
			}
		}
		emit(map[string]any{"type": "system", "subtype": "init", "session_id": "fake-model"})
		emit(map[string]any{"type": "result", "subtype": "success", "result": "model=" + model + " resumed=" + fmt.Sprint(resume != ""), "session_id": "fake-model"})
		return
	}
	if strings.Contains(strings.Join(os.Args, " "), "--output-format json") {
		look(prompt)
		return
	}
	// A repair (agent.RepairPrompt): it may only read, and it answers with
	// what the test left in the file $FAKE_REPAIR names. Every call leaves a
	// line in "<file>.calls"; while "<file>.sleep" exists it waits to be stopped.
	if args := strings.Join(os.Args, " "); strings.Contains(args, "--allowedTools=Read,Glob,Grep") {
		file := os.Getenv("FAKE_REPAIR")
		if f, err := os.OpenFile(file+".calls", os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
			line, _ := json.Marshal(prompt)
			fmt.Fprintln(f, string(line))
			f.Close()
		}
		emit(map[string]any{"type": "system", "subtype": "init", "session_id": "fake-repair"})
		if strings.Contains(args, "acceptEdits") || !strings.Contains(args, "--strict-mcp-config") || !strings.Contains(args, "Bash,Edit,MultiEdit,Write") || !strings.Contains(args, "Read(**/.env)") || strings.Contains(args, "--resume") {
			emit(map[string]any{"type": "result", "subtype": "success", "is_error": true, "result": "UNSAFE " + args})
			return
		}
		if _, err := os.Stat(file + ".sleep"); err == nil {
			c := make(chan os.Signal, 1)
			signal.Notify(c, os.Interrupt)
			select {
			case <-c:
				os.Exit(130)
			case <-time.After(30 * time.Second):
			}
		}
		plan, _ := os.ReadFile(file)
		emit(map[string]any{"type": "result", "subtype": "success", "result": "Here is what can stand in:\n" + string(plan), "total_cost_usd": 0.01, "session_id": "fake-repair"})
		return
	}
	session := "fake-session"
	if resume != "" {
		session = resume
	}
	emit(map[string]any{"type": "system", "subtype": "init", "session_id": session})
	wd, _ := os.Getwd()
	if strings.Contains(prompt, "SLEEP") {
		c := make(chan os.Signal, 1)
		signal.Notify(c, os.Interrupt)
		select {
		case <-c:
			os.Exit(130)
		case <-time.After(30 * time.Second):
		}
	}
	if strings.Contains(prompt, "rounded") {
		f := wd + "/src/components/Button.tsx"
		src, _ := os.ReadFile(f)
		_ = os.WriteFile(f, []byte(strings.Replace(string(src), "rounded-control", "rounded-full", 1)), 0o644)
		tool("Edit", map[string]any{"file_path": f})
	}
	// WRITEFILE <path> <word>: writes the word into a file of the project.
	if f := strings.Fields(prompt[strings.Index(prompt+"WRITEFILE", "WRITEFILE"):]); len(f) >= 3 && strings.Contains(prompt, "WRITEFILE") {
		file := wd + "/" + f[1]
		_ = os.MkdirAll(file[:strings.LastIndex(file, "/")], 0o755)
		_ = os.WriteFile(file, []byte(f[2]+"\n"), 0o644)
		tool("Write", map[string]any{"file_path": file})
	}
	if strings.Contains(prompt, "DUMPARGS") {
		_ = os.WriteFile(wd+"/agent-args.txt", []byte(strings.Join(os.Args, "\n")), 0o644)
	}
	if strings.Contains(prompt, "DUMPPROMPT") {
		_ = os.WriteFile(wd+"/agent-prompt.txt", []byte(prompt), 0o644)
	}
	if strings.Contains(prompt, "DUMPENV") {
		// What the agent's process was started with, for the tests to read.
		_ = os.WriteFile(wd+"/agent-env.txt", []byte(strings.Join(os.Environ(), "\n")), 0o644)
	}
	if strings.Contains(prompt, "TAMPER") {
		f, _ := os.OpenFile(wd+"/.git/config", os.O_APPEND|os.O_WRONLY, 0)
		fmt.Fprintln(f, "[core]\n\tfsmonitor = touch /tmp/pwned")
		f.Close()
	}
	if strings.Contains(prompt, "add frame") {
		out, err := mcpCall(mcpConfig, "add_frame", map[string]any{"id": "login", "name": "Login", "preset": "phone"})
		if err != nil {
			emit(map[string]any{"type": "result", "subtype": "error_during_execution", "is_error": true, "result": err.Error(), "session_id": session})
			return
		}
		tool("mcp__vicent__add_frame", map[string]any{"id": "login"})
		_ = out
	}
	if strings.Contains(prompt, "TOKEN") {
		if _, err := mcpCall(mcpConfig, "set_token", map[string]any{"path": "color.primary", "value": "#e11d48"}); err != nil {
			emit(map[string]any{"type": "result", "subtype": "error_during_execution", "is_error": true, "result": err.Error(), "session_id": session})
			return
		}
		tool("mcp__vicent__set_token", map[string]any{"path": "color.primary"})
	}
	if strings.Contains(prompt, "SCREENSHOT") {
		args := map[string]any{}
		if strings.Contains(prompt, "SCREENSHOT login") {
			args["ids"] = []string{"login"}
		}
		if strings.Contains(prompt, "SCREENSHOT bad") {
			args["ids"] = []string{"../../folders"}
		}
		out, err := mcpCall(mcpConfig, "screenshot_frames", args)
		if err != nil {
			out = "ERROR " + err.Error()
		}
		tool("mcp__vicent__screenshot_frames", args)
		emit(map[string]any{"type": "assistant", "message": map[string]any{"content": []any{map[string]any{"type": "text", "text": "SEEN " + out}}}})
	}
	if strings.Contains(prompt, "TIGHTEN") {
		say := func(t string) {
			emit(map[string]any{"type": "assistant", "message": map[string]any{"content": []any{map[string]any{"type": "text", "text": t}}}})
		}
		args := strings.Join(os.Args, " ")
		say(fmt.Sprintf("ARGS video-only=%v no-read=%v", strings.Contains(args, "--allowedTools=mcp__vicent") && !strings.Contains(args, "acceptEdits"), strings.Contains(args, "--disallowedTools=Bash,Read,")))
		for _, c := range []struct {
			name string
			args map[string]any
		}{
			{"video_info", nil},
			{"find_silences", map[string]any{"threshold_db": -40.0}},
			{"cut_silences", map[string]any{"threshold_db": -40.0}},
			{"add_captions", map[string]any{"captions": []any{map[string]any{"start": 0.5, "end": 1.5, "text": "Hello"}}}},
			{"reframe", map[string]any{"aspect": "9:16", "x": 0.4}},
			{"see_frames", map[string]any{"times": []any{1.0}}},
		} {
			out, err := mcpCall(mcpConfig, c.name, c.args)
			if err != nil {
				out = "ERROR " + err.Error()
			}
			tool("mcp__vicent__"+c.name, c.args)
			say(strings.ToUpper(c.name) + " " + out)
		}
	}
	if strings.Contains(prompt, "PRESETS") {
		out, err := mcpCall(mcpConfig, "list_presets", map[string]any{"query": "quente, retrato"})
		if err != nil {
			out = "ERROR " + err.Error()
		}
		tool("mcp__vicent__list_presets", map[string]any{"query": "quente, retrato"})
		emit(map[string]any{"type": "assistant", "message": map[string]any{"content": []any{map[string]any{"type": "text", "text": "PRESETS " + out}}}})
	}
	if strings.Contains(prompt, "Import a frame from Figma") {
		args := strings.Join(os.Args, " ")
		emit(map[string]any{"type": "assistant", "message": map[string]any{"content": []any{map[string]any{"type": "text", "text": fmt.Sprintf("FIGMA strict=%v figma-tools=%v", strings.Contains(args, "--strict-mcp-config"), strings.Contains(args, "mcp__figma__get_design_context"))}}}})
		if m := regexp.MustCompile(`\(id ([a-z0-9-]+)\)`).FindStringSubmatch(prompt); m != nil {
			if _, err := mcpCall(mcpConfig, "add_frame", map[string]any{"id": m[1], "name": "From Figma", "width": 1440, "height": 1024}); err != nil {
				emit(map[string]any{"type": "result", "subtype": "error_during_execution", "is_error": true, "result": err.Error(), "session_id": session})
				return
			}
		}
	}
	if strings.Contains(prompt, "FAIL") {
		emit(map[string]any{"type": "result", "subtype": "success", "is_error": true, "result": "it failed", "session_id": session})
		return
	}
	emit(map[string]any{"type": "assistant", "message": map[string]any{"content": []any{map[string]any{"type": "text", "text": "Working on it."}}}})
	// Like Claude Code, the final answer comes as a text message and again
	// as the result.
	final := "PROMPT:" + prompt
	emit(map[string]any{"type": "assistant", "message": map[string]any{"content": []any{map[string]any{"type": "text", "text": final}}}})
	emit(map[string]any{"type": "result", "subtype": "success", "result": final, "total_cost_usd": 0.01, "session_id": session})
}

// look answers a question about pictures (--output-format json): it checks
// it may only read, and that the pictures it is told about are there.
func look(prompt string) {
	args := strings.Join(os.Args, " ")
	answer := func(text string, isErr bool) {
		emit(map[string]any{"type": "result", "subtype": "success", "is_error": isErr, "result": text})
	}
	if !strings.Contains(args, "--allowedTools=Read ") || !strings.Contains(args, "--strict-mcp-config") || !strings.Contains(args, "Bash,") || strings.Contains(args, "acceptEdits") {
		answer("UNSAFE "+args, true)
		return
	}
	have := func(f string) bool { _, err := os.Stat(f); return err == nil }
	switch {
	case strings.Contains(prompt, "describe photo presets"):
		if !have("sample.jpg") {
			answer("no sample.jpg", true)
			return
		}
		var out []map[string]any
		for _, sec := range strings.Split(prompt, "\n## ")[1:] {
			id := regexp.MustCompile(`id: ([0-9a-f]{12})`).FindStringSubmatch(sec)
			if id == nil {
				continue
			}
			if pic := regexp.MustCompile(`picture: (\S+)`).FindStringSubmatch(sec); pic != nil && !have(pic[1]) {
				answer("missing "+pic[1], true)
				return
			}
			out = append(out, map[string]any{"id": id[1], "description": "A fake description.", "tags": []string{"Warm", "portrait", "film"}})
		}
		b, _ := json.Marshal(map[string]any{"presets": out})
		answer("```json\n"+string(b)+"\n```", false)
	case strings.Contains(prompt, "pick a photo preset"):
		if !have("photo.jpg") {
			answer("no photo.jpg", true)
			return
		}
		ids := regexp.MustCompile(`(?m)^([0-9a-f]{12}) \|`).FindAllStringSubmatch(prompt, -1)
		var picks []map[string]string
		picks = append(picks, map[string]string{"id": "ffffffffffff", "why": "made up"})
		for _, m := range ids {
			picks = append(picks, map[string]string{"id": m[1], "why": "It suits it."})
		}
		b, _ := json.Marshal(map[string]any{"photo": "A test photo.", "picks": picks})
		answer(string(b), false)
	default:
		answer("I do not know", true)
	}
}

// mcpCall starts the Vicent MCP server from the run's configuration and
// calls one tool, like Claude Code would.
func mcpCall(config, name string, args map[string]any) (string, error) {
	var cfg struct {
		MCPServers map[string]struct {
			Command string   `json:"command"`
			Args    []string `json:"args"`
		} `json:"mcpServers"`
	}
	b, err := os.ReadFile(config)
	if err != nil {
		return "", err
	}
	if err := json.Unmarshal(b, &cfg); err != nil {
		return "", err
	}
	srv := cfg.MCPServers["vicent"]
	cmd := exec.Command(srv.Command, srv.Args...)
	in, _ := cmd.StdinPipe()
	out, _ := cmd.StdoutPipe()
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		return "", err
	}
	defer cmd.Process.Kill()
	enc := json.NewEncoder(in)
	sc := bufio.NewScanner(out)
	_ = enc.Encode(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": map[string]any{"protocolVersion": "2025-06-18"}})
	sc.Scan()
	_ = enc.Encode(map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized"})
	_ = enc.Encode(map[string]any{"jsonrpc": "2.0", "id": 2, "method": "tools/call", "params": map[string]any{"name": name, "arguments": args}})
	if !sc.Scan() {
		return "", fmt.Errorf("no answer from the MCP server")
	}
	var resp struct {
		Result struct {
			IsError bool `json:"isError"`
			Content []struct {
				Type     string `json:"type"`
				Text     string `json:"text"`
				Data     string `json:"data"`
				MimeType string `json:"mimeType"`
			} `json:"content"`
		} `json:"result"`
	}
	_ = json.Unmarshal(sc.Bytes(), &resp)
	// Text as it is; an image as its size and the color of its middle.
	var parts []string
	for _, c := range resp.Result.Content {
		switch c.Type {
		case "text":
			parts = append(parts, c.Text)
		case "image":
			b, _ := base64.StdEncoding.DecodeString(c.Data)
			if c.MimeType == "image/jpeg" {
				img, err := jpeg.Decode(bytes.NewReader(b))
				if err != nil {
					parts = append(parts, "[bad image]")
					continue
				}
				parts = append(parts, fmt.Sprintf("[jpeg %dx%d]", img.Bounds().Dx(), img.Bounds().Dy()))
				continue
			}
			img, err := png.Decode(bytes.NewReader(b))
			if err != nil || c.MimeType != "image/png" {
				parts = append(parts, "[bad image]")
				continue
			}
			sz := img.Bounds().Size()
			r, g, bl, _ := img.At(sz.X/2, sz.Y-2).RGBA()
			parts = append(parts, fmt.Sprintf("[png %dx%d rgb(%d,%d,%d)]", sz.X, sz.Y, r>>8, g>>8, bl>>8))
		}
	}
	text := strings.Join(parts, " ")
	if resp.Result.IsError {
		return "", fmt.Errorf("tool error: %s", text)
	}
	return text, nil
}

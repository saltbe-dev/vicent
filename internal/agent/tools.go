package agent

import (
	"encoding/json"
	"path"
	"path/filepath"
	"strings"
)

// describeTool says what a tool call did in a person's words ("Edited the
// Cart screen", "Checked how it looks", "Cut the pauses"), and gives the
// technical side (the tool, the file) apart, for who wants to see it.
func describeTool(name string, input json.RawMessage, dir string, screen func(rel string) string) (text, detail string) {
	var in map[string]any
	_ = json.Unmarshal(input, &in)
	str := func(k string) string {
		s, _ := in[k].(string)
		return strings.TrimSpace(s)
	}
	rel := func(p string) string {
		if p == "" {
			return ""
		}
		if r, err := filepath.Rel(dir, p); err == nil && !strings.HasPrefix(r, "..") {
			return filepath.ToSlash(r)
		}
		return filepath.Base(p)
	}
	join := func(a, b string) string { return strings.TrimSpace(a + " " + b) }
	switch name {
	case "Read":
		f := rel(str("file_path"))
		return "Read " + fileName(f, screen), join("Read", f)
	case "Edit", "MultiEdit":
		f := rel(str("file_path"))
		return "Edited " + fileName(f, screen), join(name, f)
	case "Write":
		f := rel(str("file_path"))
		return "Wrote " + fileName(f, screen), join("Write", f)
	case "Glob", "Grep":
		return "Looked through the project", join(name, str("pattern"))
	case "TodoWrite":
		return "Planned the steps", name
	}
	if t, ok := strings.CutPrefix(name, "mcp__vicent__"); ok {
		id := firstNonEmpty(str("name"), str("id"))
		quoted := ""
		if id != "" {
			quoted = " “" + id + "”"
		}
		detail = join(t, firstNonEmpty(str("id"), str("path"), str("preset")))
		switch t {
		case "list_frames":
			return "Looked at the frames", detail
		case "add_frame":
			return "Added the frame" + quoted, detail
		case "update_frame":
			return "Changed the frame" + quoted, detail
		case "remove_frame":
			return "Removed the frame" + quoted, detail
		case "list_tokens":
			return "Read the design tokens", detail
		case "set_token":
			if p := str("path"); p != "" {
				return "Changed the token " + p, detail
			}
			return "Changed a design token", detail
		case "screenshot_frames":
			return "Checked how it looks", detail
		case "list_presets":
			return "Looked at the presets", detail
		case "video_info":
			return "Looked at the video", detail
		case "see_frames":
			return "Watched some moments of the video", detail
		case "find_silences":
			return "Listened for pauses", detail
		case "cut_silences":
			return "Cut the pauses", detail
		case "cut":
			return "Cut a part", detail
		case "restore":
			return "Put a cut part back", detail
		case "add_captions":
			return "Added captions", detail
		case "remove_captions":
			return "Removed captions", detail
		case "color_grade":
			return "Changed the colors", detail
		case "reframe":
			return "Reframed the video", detail
		case "export_video":
			return "Exported the video", detail
		case "view_attachment":
			return "Looked at the attached file", detail
		case "list_references":
			return "Looked through the repo", detail
		case "search_references":
			return "Searched the repo", join(t, str("pattern"))
		case "read_reference_file":
			return "Read " + path.Base(str("path")) + " in the repo", join(t, str("path"))
		case "copy_reference_asset":
			return "Copied " + path.Base(str("path")) + " from the repo", join(t, str("path"))
		case "save_brand_sheet":
			return "Made the brand sheet", t
		case "offer_reference":
			return "Asked for the brand's repo", t
		}
		return "Used Vicent's tools", detail
	}
	if strings.HasPrefix(name, "mcp__") && strings.Contains(strings.ToLower(name), "figma") {
		return "Read the Figma file", name
	}
	return "Worked on it", name
}

// fileName is a file of the project as a person would call it: the screen
// it is the page of, the component it holds, else its own name.
func fileName(rel string, screen func(rel string) string) string {
	if rel == "" {
		return "a file"
	}
	if screen != nil {
		if n := screen(rel); n != "" {
			return "the " + n + " screen"
		}
	}
	base := path.Base(rel)
	stem := strings.TrimSuffix(base, path.Ext(base))
	switch {
	case base == "tokens.json":
		return "the design tokens"
	case base == "vicent.json":
		return "the list of frames"
	case base == "CLAUDE.md":
		return "the project's notes"
	case strings.Contains("/"+rel, "/components/") && stem != "" && stem != "index":
		return "the " + stem + " component"
	case path.Ext(base) == ".css":
		return "the styles"
	}
	return base
}

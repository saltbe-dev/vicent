package mcpserver

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var (
	secProp    = func(d string) map[string]any { return map[string]any{"type": "number", "minimum": 0, "description": d} }
	rangesProp = map[string]any{
		"type":        "array",
		"minItems":    1,
		"maxItems":    2000,
		"description": "Stretches of the original video, in seconds.",
		"items":       obj(map[string]any{"start": secProp("Start, seconds."), "end": secProp("End, seconds.")}, "start", "end"),
	}
	silenceProps = map[string]any{
		"threshold_db": map[string]any{"type": "number", "minimum": -90, "maximum": -10, "description": "Quieter than this is silence, in dBFS. Default -40; -35 for a noisy room, -50 for a quiet one."},
		"min_seconds":  map[string]any{"type": "number", "minimum": 0.1, "maximum": 30, "description": "Shortest silence. Default 0.6."},
		"pad_seconds":  map[string]any{"type": "number", "minimum": 0, "maximum": 1, "description": "Kept at each side of a silence, so words are not clipped. Default 0.12."},
	}
	adjustProps = map[string]any{
		"exposure":   map[string]any{"type": "number", "minimum": -5, "maximum": 5, "description": "Stops."},
		"contrast":   map[string]any{"type": "number", "minimum": -100, "maximum": 100},
		"highlights": map[string]any{"type": "number", "minimum": -100, "maximum": 100},
		"shadows":    map[string]any{"type": "number", "minimum": -100, "maximum": 100},
		"whites":     map[string]any{"type": "number", "minimum": -100, "maximum": 100},
		"blacks":     map[string]any{"type": "number", "minimum": -100, "maximum": 100},
		"temp":       map[string]any{"type": "number", "minimum": -100, "maximum": 100, "description": "Warmer above 0."},
		"tint":       map[string]any{"type": "number", "minimum": -100, "maximum": 100, "description": "Magenta above 0, green below."},
		"vibrance":   map[string]any{"type": "number", "minimum": -100, "maximum": 100},
		"saturation": map[string]any{"type": "number", "minimum": -100, "maximum": 100},
	}
)

var videoTools = []map[string]any{
	{
		"name":        "video_info",
		"description": "The video (length, size, sound) and its edit now: cuts, captions with their ids, look, frame, and where the history is. Times are seconds on the original's clock.",
		"inputSchema": obj(map[string]any{}),
	},
	{
		"name":        "see_frames",
		"description": "See the edited picture (with the look and the frame; captions are not drawn) at times of the original, in seconds: at most 6 at once.",
		"inputSchema": obj(map[string]any{"times": map[string]any{"type": "array", "minItems": 1, "maxItems": 6, "items": secProp("Seconds."), "description": "Times on the original's clock."}}, "times"),
	},
	{
		"name":        "find_silences",
		"description": "Find the quiet stretches (pauses in speech, dead air) without changing anything: each as start–end in seconds, padding already taken off.",
		"inputSchema": obj(silenceProps),
	},
	{
		"name":        "cut_silences",
		"description": "Cut every quiet stretch find_silences finds with the same settings, as one step the person can undo.",
		"inputSchema": obj(silenceProps),
	},
	{
		"name":        "cut",
		"description": "Cut stretches of the original out of the edited video, as one step. Overlapping cuts merge.",
		"inputSchema": obj(map[string]any{"ranges": rangesProp, "label": map[string]any{"type": "string", "description": "A few words for the history, e.g. \"Cut the false start\"."}}, "ranges"),
	},
	{
		"name":        "restore",
		"description": "Put stretches back that were cut (all or part of a cut), as one step.",
		"inputSchema": obj(map[string]any{"ranges": rangesProp}, "ranges"),
	},
	{
		"name":        "add_captions",
		"description": "Add captions or titles, timed on the original's clock: short text, in the editor at once and burnt in on export. A caption shows at the bottom unless position says top or middle. style \"title\" makes it a title, in larger letters (for an opening title: style title, position middle). A caption over a cut is shortened with it.",
		"inputSchema": obj(map[string]any{"captions": map[string]any{
			"type": "array", "minItems": 1, "maxItems": 500,
			"items": obj(map[string]any{"start": secProp("Start, seconds."), "end": secProp("End, seconds."), "text": map[string]any{"type": "string", "maxLength": 240},
				"position": map[string]any{"type": "string", "enum": []string{"top", "middle", "bottom"}, "description": "Where it shows. Bottom when left out."},
				"style":    map[string]any{"type": "string", "enum": []string{"caption", "title"}, "description": "title: larger letters. caption when left out."}}, "start", "end", "text"),
		}}, "captions"),
	},
	{
		"name":        "remove_captions",
		"description": "Remove captions by id (from video_info), or all of them.",
		"inputSchema": obj(map[string]any{"ids": map[string]any{"type": "array", "items": map[string]any{"type": "string"}}, "all": map[string]any{"type": "boolean"}}),
	},
	{
		"name":        "list_presets",
		"description": "List or search the person's color presets (Lightroom presets, LUTs): id, name, kind, tags and description. The search takes looks and subjects in English, Portuguese or Spanish, separated by commas (\"warm, film, moody\").",
		"inputSchema": obj(map[string]any{"query": map[string]any{"type": "string", "description": "What to look for. Leave out for every preset."}}),
	},
	{
		"name":        "color_grade",
		"description": "Set the video's look: a preset from list_presets at a strength, then color adjustments on top (all replace the look there was). Leave preset out for none. Spatial effects (clarity, grain, vignette) do not apply to video.",
		"inputSchema": obj(map[string]any{
			"preset":   map[string]any{"type": "string", "description": "Preset id; leave out for none."},
			"strength": map[string]any{"type": "number", "minimum": 0, "maximum": 100, "description": "The preset's strength, percent. Default 100."},
			"adjust":   obj(adjustProps),
		}),
	},
	{
		"name":        "reframe",
		"description": "Change the picture's shape: crop to an aspect (9:16 for stories and reels, 1:1, 4:5, 16:9), centered where x and y say (0 to 1 across the original; 0.5 is the middle), or back to the original's.",
		"inputSchema": obj(map[string]any{
			"aspect": map[string]any{"type": "string", "enum": []string{"original", "16:9", "9:16", "1:1", "4:5"}},
			"x":      map[string]any{"type": "number", "minimum": 0, "maximum": 1},
			"y":      map[string]any{"type": "number", "minimum": 0, "maximum": 1},
		}, "aspect"),
	},
	{
		"name":        "export_video",
		"description": "Render the edit from the original, at full quality, into a new MP4 (never over a file): by default in a \"Vicent\" folder next to the video. Only when the person asks. It runs in the background; the person sees its progress in the editor.",
		"inputSchema": obj(map[string]any{
			"short_side": map[string]any{"type": "integer", "enum": []int{0, 2160, 1080, 720}, "description": "The picture's short side in pixels; 0 (default) keeps the original's."},
		}),
	},
}

func (s *Server) videoCall(name string, args json.RawMessage) ([]any, error) {
	text := func(t string, err error) ([]any, error) {
		if err != nil {
			return nil, err
		}
		return []any{map[string]any{"type": "text", "text": t}}, nil
	}
	var a map[string]any
	if len(args) > 0 {
		if err := json.Unmarshal(args, &a); err != nil {
			return nil, fmt.Errorf("bad arguments")
		}
	}
	if a == nil {
		a = map[string]any{}
	}
	base := "/api/video/videos/" + url.PathEscape(s.Video)
	switch name {
	case "video_info":
		return text(s.do(http.MethodGet, base+"/summary", nil))
	case "see_frames":
		return s.seeFrames(base, a)
	case "find_silences":
		q := url.Values{}
		for k, p := range map[string]string{"threshold_db": "db", "min_seconds": "min", "pad_seconds": "pad"} {
			if v, ok := a[k].(float64); ok {
				q.Set(p, fmt.Sprint(v))
			}
		}
		b, err := s.request(http.MethodGet, base+"/silences?"+q.Encode(), nil, 30*time.Second, 4<<20)
		if err != nil {
			return nil, err
		}
		var out struct {
			Silences []struct{ Start, End float64 }
			Total    float64
		}
		if err := json.Unmarshal(b, &out); err != nil {
			return nil, err
		}
		if len(out.Silences) == 0 {
			return text("No silence that long and that quiet.", nil)
		}
		var sb strings.Builder
		fmt.Fprintf(&sb, "%d silences, %.1f s in all (start–end, seconds):\n", len(out.Silences), out.Total)
		for _, r := range out.Silences {
			fmt.Fprintf(&sb, "%.2f–%.2f\n", r.Start, r.End)
		}
		return text(sb.String(), nil)
	case "cut_silences":
		return text(s.edited(http.MethodPost, base+"/cut-silences", a))
	case "cut":
		return text(s.edited(http.MethodPost, base+"/edit/do", map[string]any{"cut": a["ranges"], "label": a["label"]}))
	case "restore":
		return text(s.edited(http.MethodPost, base+"/edit/do", map[string]any{"restore": a["ranges"]}))
	case "add_captions":
		return text(s.edited(http.MethodPost, base+"/edit/do", map[string]any{"add_captions": a["captions"]}))
	case "remove_captions":
		all, _ := a["all"].(bool)
		if !all && a["ids"] == nil {
			return nil, fmt.Errorf("give ids, or all")
		}
		return text(s.edited(http.MethodPost, base+"/edit/do", map[string]any{"remove_captions": a["ids"], "clear_captions": all}))
	case "list_presets":
		q, _ := a["query"].(string)
		return text(s.listPresets(q))
	case "color_grade":
		look := map[string]any{"amount": 100.0, "adjust": map[string]any{}}
		if p, ok := a["preset"].(string); ok && p != "" {
			look["preset"] = p
		}
		if v, ok := a["strength"].(float64); ok {
			look["amount"] = v
		}
		if adj, ok := a["adjust"].(map[string]any); ok {
			look["adjust"] = adj
		}
		return text(s.edited(http.MethodPost, base+"/edit/do", map[string]any{"look": look}))
	case "reframe":
		aspect, _ := a["aspect"].(string)
		if aspect == "original" {
			aspect = ""
		}
		f := map[string]any{"aspect": aspect, "x": 0.5, "y": 0.5}
		for _, k := range []string{"x", "y"} {
			if v, ok := a[k].(float64); ok {
				f[k] = v
			}
		}
		return text(s.edited(http.MethodPost, base+"/edit/do", map[string]any{"frame": f}))
	case "export_video":
		short := 0.0
		if v, ok := a["short_side"].(float64); ok {
			short = v
		}
		b, err := s.request(http.MethodPost, base+"/exports", map[string]any{"short": int(short)}, 30*time.Second, 1<<20)
		if err != nil {
			return nil, err
		}
		var x struct{ Out string }
		_ = json.Unmarshal(b, &x)
		return text("Exporting into "+x.Out+": the person sees the progress in the editor, and can take the file back.", nil)
	}
	return nil, fmt.Errorf("unknown tool %s", name)
}

// edited makes a change and says where the edit stands.
func (s *Server) edited(method, path string, body any) (string, error) {
	b, err := s.request(method, path, body, 30*time.Second, 8<<20)
	if err != nil {
		return "", err
	}
	var h struct {
		States  []struct{ Label string }
		Pos     int
		Length  float64
		Changed bool
		Edit    struct {
			Cuts     []any
			Captions []any
		}
	}
	if err := json.Unmarshal(b, &h); err != nil || len(h.States) == 0 {
		return "Done.", nil
	}
	if !h.Changed {
		return fmt.Sprintf("Nothing changed: the edit already was that. The edited video is %s long, with %d cuts and %d captions.", clock(h.Length), len(h.Edit.Cuts), len(h.Edit.Captions)), nil
	}
	return fmt.Sprintf("Done: %s. The edited video is now %s long, with %d cuts and %d captions. The person can undo this step in the editor.",
		h.States[h.Pos].Label, clock(h.Length), len(h.Edit.Cuts), len(h.Edit.Captions)), nil
}

func clock(t float64) string {
	m := int(t) / 60
	return fmt.Sprintf("%d:%04.1f", m, t-float64(m*60))
}

func (s *Server) seeFrames(base string, a map[string]any) ([]any, error) {
	times, _ := a["times"].([]any)
	if len(times) == 0 || len(times) > 6 {
		return nil, fmt.Errorf("give 1 to 6 times")
	}
	var content []any
	for _, t := range times {
		sec, ok := t.(float64)
		if !ok || math.IsNaN(sec) || sec < 0 {
			return nil, fmt.Errorf("times are seconds")
		}
		b, err := s.request(http.MethodGet, fmt.Sprintf("%s/frame?t=%.3f&edge=768", base, sec), nil, time.Minute, 16<<20)
		if err != nil {
			return nil, err
		}
		content = append(content,
			map[string]any{"type": "text", "text": fmt.Sprintf("At %s (%.2f s):", clock(sec), sec)},
			map[string]any{"type": "image", "data": base64.StdEncoding.EncodeToString(b), "mimeType": "image/jpeg"})
	}
	return content, nil
}

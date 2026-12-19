package agent

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

// FigmaTools are the Figma MCP tools an import may use: reading only. The
// person's own Claude Code reaches Figma with the Figma MCP server they
// set up (remote "figma", or the desktop app's "figma-desktop"); Vicent
// never sees their Figma sign-in.
var FigmaTools = func() string {
	var t []string
	for _, server := range []string{"figma", "figma-desktop"} {
		for _, tool := range []string{"get_design_context", "get_variable_defs", "get_screenshot", "get_metadata"} {
			t = append(t, "mcp__"+server+"__"+tool)
		}
	}
	return strings.Join(t, ",")
}()

// FigmaLink is a Figma frame: its file and node.
type FigmaLink struct {
	URL     string
	FileKey string
	NodeID  string // 1:2
}

var (
	figmaPath = regexp.MustCompile(`^/(?:design|file|proto)/([A-Za-z0-9]{10,64})(?:/[^/]*)?/?$`)
	figmaNode = regexp.MustCompile(`^[0-9]+[-:][0-9]+$`)
)

// ParseFigmaLink reads a link to a frame in a Figma file (Copy link to
// selection): https://www.figma.com/design/<file>/<name>?node-id=1-2.
func ParseFigmaLink(s string) (FigmaLink, error) {
	u, err := url.Parse(strings.TrimSpace(s))
	if err != nil || u.Scheme != "https" || (u.Host != "www.figma.com" && u.Host != "figma.com") || u.User != nil {
		return FigmaLink{}, errors.New("paste a link to a Figma frame (https://www.figma.com/design/…?node-id=…)")
	}
	m := figmaPath.FindStringSubmatch(u.Path)
	if m == nil {
		return FigmaLink{}, errors.New("this is not a link to a Figma design file")
	}
	node := u.Query().Get("node-id")
	if !figmaNode.MatchString(node) {
		return FigmaLink{}, errors.New("the link names no frame: in Figma, select the frame and use Copy link to selection")
	}
	node = strings.Replace(node, "-", ":", 1)
	clean := "https://www.figma.com/design/" + m[1] + "/?node-id=" + strings.Replace(node, ":", "-", 1)
	return FigmaLink{URL: clean, FileKey: m[1], NodeID: node}, nil
}

// FigmaPrompt is the request to build a new frame from a Figma frame.
func FigmaPrompt(l FigmaLink, frameID, name string) string {
	return strings.Join([]string{
		fmt.Sprintf("Import a frame from Figma into this project as a new frame %q (id %s).", name, frameID),
		"",
		"- Figma link: " + l.URL,
		"- file key: " + l.FileKey,
		"- node id: " + l.NodeID,
		"",
		"Steps:",
		"1. Read the Figma frame with the Figma MCP tools (get_design_context for the code, get_variable_defs for its colors and type, get_screenshot to see it). If no Figma tool is available, stop and say: \"Connect Figma to Claude Code first (claude mcp add --transport http figma https://mcp.figma.com/mcp, then sign in with /mcp).\"",
		fmt.Sprintf("2. add_frame with id %s, name %q, and the Figma frame's width and height.", frameID, name),
		"3. Write the frame's page in this project's own way: React and Tailwind, the project's shared components where they fit, and its design tokens. Map Figma colors, radii and fonts to the existing tokens; add tokens to tokens.json for the ones the project lacks. Do not paste absolute positions where a flex or grid layout says the same.",
		"4. Images: you cannot download files. Use a plain placeholder (a block in the image's size and main color) and say which images are missing.",
		"5. Check the result with screenshot_frames next to Figma's screenshot, and fix what differs.",
		"Never change the Figma file. Say in two sentences what you made and what is missing.",
	}, "\n")
}

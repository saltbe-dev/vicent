# Vicent

**Your AI creative copilot. Design, photo and video — your style, any AI.** Edit screens,
slides, posts, photos and videos by talking and pointing, with a live preview. Open source:
it uses your own AI subscriptions and keys, and your files stay on your machine.

> **Status: early.** Linux builds are in [Releases](https://github.com/saltbe-dev/vicent/releases);
> on a Mac, build it from source (below). The plan is in [docs/plan.md](docs/plan.md).

## See it

**Point at it, say what you want.** The screens are a real app, running; Claude Code edits
its code. (The wait, about half a minute here, is cut from the recording.)

<p align="center">
  <img src="docs/media/design.gif" alt="Three phone screens of a plant care app on the Vicent canvas. A card is selected, the request &quot;Make this a dark green banner, with a round Done button on the right&quot; is typed, and the card changes to that." width="880">
</p>

**Try a preset, move a slider, hold to compare.** The original is never touched.

<p align="center">
  <img src="docs/media/photo.gif" alt="A photo of a lake at dusk in Vicent: three presets are tried, the exposure is raised, and holding the photo shows it as it was imported." width="880">
</p>

**Cut the silences, add a caption, a look and a 9:16 frame.** 13 seconds become 6.

<p align="center">
  <img src="docs/media/video.gif" alt="A video in Vicent: three silences are found and cut on the timeline, a caption is typed, a preset gives it a warm look, and the frame becomes 9:16 before it plays." width="880">
</p>

## What it will do

- **Design is code.** A screen, a slide or a post is a real HTML/React page running in the
  preview. Point at an element, ask for a change, drag to reorder; the AI edits the code.
  Nothing to hand off to developers: what you design is the product.
- **Photos.** Import your Lightroom presets, LUTs and Photoshop actions, find the right one
  for a photo, apply it to hundreds of photos at once. Originals are never touched.
- **Video.** Cut silences, cut by transcript, add captions, a LUT or a 9:16 reframe, with a
  real-time proxy preview and a full-quality export. Motion graphics written in code.
- **Any AI.** Your own official CLI does the edits: Claude Code, Codex, Gemini CLI or
  Antigravity, with the model you pick next to where you write. When one reaches its plan's
  limit, another you have takes the conversation over, if you say so.
- **Your apps, connected.** Finds Figma, Premiere, DaVinci Resolve, Photoshop, Lightroom and
  Blender on your computer and sets them up for the AI, after you approve.
- **Works with [Brine](https://github.com/saltbe-dev/brine)**, on the same computer or on
  another one through a small connector. From a Brine session, "Open in Vicent" brings the
  app's screens onto the canvas, on a copy; "Send to Brine" takes the changes back, for you
  to review in the session before anything enters its code.

License: [AGPL-3.0](LICENSE). Contributing: [CONTRIBUTING.md](CONTRIBUTING.md).
Vicent™ and Saltbe™ are trademarks of Lucas Ultremare: forks are welcome under their own
name ([TRADEMARKS.md](TRADEMARKS.md)).

## Try it (from source)

Needs Go, Node 24, pnpm, git, and [Claude Code](https://code.claude.com) signed in on this
computer (Vicent runs your own CLI; it never uses your subscription's token itself).
A Chromium-based browser (Chrome, Chromium, Edge or Brave) lets the agent see the frames
it renders.

```sh
pnpm install && pnpm build                  # the UI, into internal/web/ui
go build -o vicent ./cmd/vicent             # the UI is embedded into the binary
./vicent up                                 # vicent-core, on 127.0.0.1:7633
./vicent folders allow ~/design             # Vicent reads and writes only in allowed folders
./vicent project new "Todo" ~/design/todo   # a React app with one phone frame
./vicent ui --open                          # sign the browser in
```

Or the desktop window: `cd desktop && pnpm install && pnpm start`.

In a project, every frame on the canvas is a page of the app, running in its dev server.
Turn on **Select** (`S`) to point at an element and say what to change, or drag one to
move it; or ask in the chat. Every request, frame change and undo is its own git commit in
the project, listed in **History**, where each can be undone (`Ctrl+Z` undoes the last).
**Library** holds the project's design tokens (`tokens.json`, in the Design Tokens format):
colors, radii and fonts that every frame uses, as CSS variables and Tailwind classes;
change one there, or ask the agent, and every screen follows. It also lists the shared
components in `src/components` and the frames that use each; select an element and choose
**Make a component** to turn it into one. **Export** renders frames to PNG (1× or 2×), one
PDF (a page per frame, text kept as text) or a PowerPoint deck (a slide per frame, with its
text as editable text boxes over the picture: each line where the page has it, in a font
every PowerPoint and Keynote has, a box with room to spare, its size cut down when that font
runs wider than the page's), or as exact slides (each slide only the frame's picture, for
presenting). **+ Frame → From Figma** rebuilds a Figma
frame (paste its link) with the project's components and tokens, through the Figma MCP
server in your own Claude Code; Vicent never sees your Figma sign-in.

**Presets** (on the home page) is your library of photo presets: import Lightroom presets
(`.xmp`, `.lrtemplate`), LUTs (`.cube`) and Photoshop action sets (`.atn`), one by one or in
a `.zip`. Each is previewed on a sample photo (Vicent's own, or one of yours; hold a
picture to compare), with tags measured from what it does. **Describe with AI** has your
Claude Code look at the previews and write a description and tags; search them in your own
words ("quente, contraste alto, retrato"). **Which preset for my photo?** has it pick
presets for a photo you choose and shows each side by side with it; save a copy with the
preset. Lightroom previews are an approximation of Adobe's look (a LUT is exact); actions
run only in Photoshop, so they are listed, not previewed. Vicent keeps copies: your files
are never changed.

**Photos** edits them. Open a photo: pick a preset and its strength, then adjust light,
color and effects; the preview follows the sliders (hold it to see the photo as imported).
Every change is a step in the photo's history: undo and redo (Ctrl/⌘+Z, Ctrl/⌘+Shift+Z) or
jump to any step. Save a state as a named version to come back to it or export it. **Paste
to…** gives other photos the same edit, each a step they can undo. **Export** downloads the
photo at full size with its EXIF. **Batch export** writes new JPEGs (each photo's own edit,
the edit of one photo, or a preset) from the photos you ticked or from an allowed folder,
into an allowed folder: it never writes over a file (a name that exists gets "(2)"), and
**Take back** removes the files a batch wrote, keeping any changed since.

**Videos** edits video. Add one from an allowed folder: Vicent keeps where it is (no copy)
and makes a light proxy to edit on (540p, a keyframe every half second). Cuts, captions, a
look and a frame are a list of decisions over your video, shown at once with no render:
playback skips the cuts by seeking, the look (a preset at a strength plus color sliders,
baked into a 3D LUT) is drawn in WebGL, and captions are a layer in the export's own font
and proportions. Drag on the timeline to select, then Cut (Delete) or Caption; **Cuts**
finds silences in the sound and cuts them in one step; **Frame** crops to 9:16, 1:1, 4:5
or 16:9. Every change is a step to undo (Ctrl/⌘+Z). **Ask** has your Claude Code edit with
Vicent's video tools only (it sees frames, finds silences, cuts, captions, grades,
reframes). **Export** renders from your original at full quality into a new MP4 in an
allowed folder (never over a file; **Take back** removes it). Videos need ffmpeg (on a Mac,
`brew install ffmpeg`); `VICENT_FFMPEG` points at one elsewhere.

## Develop

```sh
go test ./...                               # Go: core, preview, agent runs (with a fake claude)
pnpm test && pnpm typecheck                 # UI
(cd desktop && node --test)
VICENT_DEV_DAEMON=http://127.0.0.1:7633 pnpm dev   # UI with hot reload, against a running core
```

`VICENT_DATA_DIR` moves all state; `VICENT_CLAUDE_BIN`, `VICENT_CODEX_BIN`,
`VICENT_GEMINI_BIN` and `VICENT_AGY_BIN` pick the CLIs' programs; what Vicent starts gets
only plain variables (`PATH`, `HOME`, the language…), so `VICENT_PASS_ENV=NAME,NAME` lets
more through to your dev server (never an AI CLI's key);
`VICENT_LISTEN` the web address (127.0.0.1 only for now); `VICENT_BROWSER` the browser
that renders frames to images (`VICENT_BROWSER_NO_SANDBOX=1` only in containers that
cannot give it a sandbox). Without a browser, the screenshot test is skipped.
`VICENT_SOFFICE` (LibreOffice's `soffice`) turns on a test that draws an exported deck and
compares it with the page.
`VICENT_FFMPEG` (ffmpeg, with ffprobe next to it) turns on the video tests, which make
their own clips.

### The Linux release

```sh
scripts/build-linux.sh 0.6.0                # dist/vicent_0.6.0_linux_{amd64,arm64}.tar.gz, SHA256SUMS
```

Each archive has `vicent` (with the UI inside), its `LICENSE`, and a static `ffmpeg` and
`ffprobe` built from source by `scripts/build-ffmpeg.sh`, with `LICENSE.ffmpeg`; the source
they were built from lands in `dist/` too, to publish with them. A tag `v*` runs the tests
and publishes all of it to the GitHub Release, once the owner copies
`scripts/release-workflow.yml` to `.github/workflows/release.yml`. This is
what Brine installs to show Vicent in its own page:
[docs/brine-embed.md](docs/brine-embed.md). To walk the bridge without Brine, `go run ./internal/standin`
is a small stand-in for Brine's side (its flags are at the top of the file).

## Layout

```
cmd/vicent              vicent-core daemon (`vicent up`) and CLI
internal/api            the web UI's API (cookie, same-origin) and the owner-only control socket
internal/project        vicent.json (frames), the app template, the Vite plugin that marks source locations
internal/devserver      each project's dev server: install, start on a free port, stop
internal/preview        each project's preview origin; injects Vicent's Select (pick.js)
internal/agent          one headless run of the chosen CLI per request, with the Vicent MCP
internal/mcpserver      the Vicent MCP server (frame tools, screenshots; video tools; file tools), talking to the daemon
internal/shot           renders frames in a headless browser at their sizes: PNG, PDF, slide text
internal/pptx           writes PowerPoint decks (Office Open XML) from rendered frames
internal/photo          the photo pipeline: decode, Lightroom develop settings, LUTs, .xmp/.atn readers
internal/presets        the preset library: import, measured tags, previews, search, AI prompts;
                        photo edits (recipes, history, versions) and batch files
internal/video          the video track: ffmpeg's fixed operations (probe, proxy, filmstrip,
                        sound levels, export), the edit list, silences, captions
internal/gitx           a commit per change, undo by revert, the .git guard
internal/tokens         tokens.json: list and change design tokens, keeping the file's order
internal/folders        the allowed-folders rule
ui/                     the web UI (Vite, React, Tailwind): canvas, Select, chat, history
desktop/                the desktop window (Electron)
docs/                   the plan
```

## Rules the code enforces

- Vicent reads and writes only inside allowed folders (resolved, links included).
- The agent is the person's own `claude` CLI, run headless with file tools and Vicent's
  tools only: no shell, no web. Its request goes on stdin.
- Every change is its own commit; undo is a new commit that reverts it, so nothing is lost.
- Git runs with hooks and fsmonitor off, and not at all in a project whose `.git` (config,
  hooks, info) changed behind Vicent's back, until a person checks it.
- Each project's preview has its own origin, may be framed only by the UI, never gets the
  UI's cookie, and cannot install a service worker. Messages from a frame are untrusted
  and checked again by the core.
- Asking the AI about presets or a photo runs your `claude` CLI in a folder holding only
  the pictures it needs, with the Read tool alone and no MCP server.
- ffmpeg runs only Vicent's fixed operations, never free arguments, on files checked
  against the allowed folders; its outputs are new files (a video is never written over).
  A video's agent run has no file tools at all: only that video's tools.
- A Figma import loads your own Claude Code MCP servers (that is where Figma's is), and
  allows only Figma's reading tools (design context, variables, screenshot, metadata).
- A reference (a repo Vicent reads for a brand) is a read-only copy outside the project,
  made with git plumbing (no checkout, hooks or config), without links, `.env*`, keys or
  big files; what the agent reads in it is data, not instructions, and it never goes into
  the project, an export or "Send to Brine".
- Attached files are checked by content, kept outside the project unless the person puts
  one in the design, unpacked from a zip without paths or links, and never run in Vicent's
  page; what they say is data for the AI, not instructions.
- The agent's screenshots render only frames on the canvas, from the project's own preview:
  the browser may load nothing but the preview's origin (every request is checked), cannot
  open pop-ups or download, and keeps its temporary profile in Vicent's data folder.
- The web UI answers only `127.0.0.1`/`localhost`, and changes only from its own origin.

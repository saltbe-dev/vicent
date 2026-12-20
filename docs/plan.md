# Vicent: plan (Phase 0)

Status: Phase 0 plan; the owner's decisions on the open questions are recorded in
[Decisions](#decisions). Nothing here is built yet.

Facts about third-party products, prices and terms were checked on **2026-12-18**, with
the sources listed at the end. They change often: anything marked **unconfirmed** must be
checked again before code depends on it.

## UX first

A permanent principle, set by the owner on 2026-12-20: **Vicent is built with the person who
uses it in first place, with the same care as Brine.** When two ways of doing something
compete, the clearer and kinder one for that person wins, even when it costs more work.

Every new screen, and every change to one, passes the same bar before it is committed: the
UX bar in [CLAUDE.md](../CLAUDE.md#the-ux-bar) (first look, every state, words, direct when
possible, keyboard, touch and small screens, everyone, nothing lost), walked in the browser
on a desktop and on a phone. [ux-audit.md](ux-audit.md) is the first full pass (before
Phase 6) and lists what is still open.

## Summary of the recommendations

| Question                  | Recommendation                                                                                                                                                                                                                |
| ------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| First track               | **Design.** Brine's Select already works on React, Vue and Svelte pages; the canvas is mostly new UI over it.                                                                                                                 |
| Desktop shell             | **Electron** (one Chromium everywhere: the canvas, the export and the code-video render see the same engine).                                                                                                                 |
| Core                      | **`vicent-core` in Go**, like Brine, so it reuses Brine's vault, Saltbe account, preview proxy, memory and Link as shared packages instead of copies. A small Node worker does what only Node can (PPTX, HTML video render). |
| Canvas                    | **Our own**: a CSS-transform pan/zoom layer holding live iframes. Not tldraw (license key in production), not Penpot as a base (server-heavy, vector-first).                                                                  |
| Video from code           | **HyperFrames (Apache-2.0) built in; Remotion as an optional plugin** the user installs, under its own license, with an AGPL §7 additional permission from the maintainer.                                                    |
| Second code brain         | **Gemini 4 Neon exists.** Reach it through a CLI the user signed in to (Antigravity `agy`, or Gemini CLI with `-m gemini-4-neon`), else the Gemini API with the user's **paid** key.                                          |
| Generators                | Google: Nano Banana 3 (image) and **Gemini Omni 1.2 Flash** (video; Veo left the Gemini API in Oct 2026). Second provider: **fal.ai**.                                                                                        |
| First bridges             | **ffmpeg** (our own wrapper) + **Figma** (official MCP). Resolve/Premiere next, with their limits stated.                                                                                                                     |
| Link                      | A Go component `brine-link`, outbound-only WebSocket to Brine over LAN/Tailscale, paired like a Brine device.                                                                                                                 |
| Saltbe account            | The same client as Brine's, moved to a shared public Go package; the auth service gets a new public client `vicent`.                                                                                                          |

The owner's decisions on the questions this plan raised are in [Decisions](#decisions) at the end.

---

## 1. AI models: access, prices, terms

### Claude (the editor)

Same rule as Brine: Vicent runs the user's official CLI (`claude -p` headless per turn, or an
interactive session), gives it the Vicent MCP and a short system prompt per track (designer,
photo editor, video editor). Vicent never calls Anthropic's API with the subscription token.

### Gemini 4 Neon (the second code brain): it exists

- Model id `gemini-4-neon`, marked Stable, released November 2026. 1M-token context; input
  text, image, video, audio, documents; output text (max 65,536 tokens by default).
- **Price (Gemini API, per 1M tokens in / out):** Standard $3.00 / $15.00 (thinking counted
  as output); Batch and Flex $1.50 / $7.50; Priority $5.40 / $27.00. A "Contributor" tier at
  $1.50 / $7.50 lets Google use prompts and answers: **Vicent must never pick it for the
  user.** No free tier. Vertex AI lists it at $3.00 / $15.00 (global endpoint).
- **Gemini CLI:** not officially supported. Its release notes say it "has not been optimized
  for Gemini 4 Neon… please use Antigravity", and the issue asking for it is open. A third
  party reports that Gemini CLI 0.65 works with `-m gemini-4-neon` and a paid API key.
  Free personal Google sign-ins are refused by the CLI now. The docs also say Gemini CLI was
  superseded by the Antigravity CLI (`agy`) in June 2026 (**unconfirmed** how final that is).
- **How Vicent reaches it, in order:**
  1. `agy` (Brine already ships and signs in to it) with Neon selected, if it allows that:
     **unconfirmed, test in Phase 6**.
  2. `gemini -m gemini-4-neon` with the user's paid key.
  3. The Gemini API directly, with the user's key from the vault (this is allowed: it is
     the user's own API key, not a subscription token).
- **Terms that bind Vicent** (Gemini API Additional Terms, March 2026): users 18+; on unpaid
  services Google may use and human-review inputs and outputs; **an app available in the
  EEA, UK or Switzerland may use only paid services**. Since Vicent is BYOK: where the
  terms require it (EEA, UK, Switzerland), Vicent requires a key from a billed project and
  says why; elsewhere it recommends one and accepts a free key, with a warning that Google
  may use and review what is sent. No clause found for or against end users bringing
  their own key (**unconfirmed**; ask Google if Saltbe later sells credits).

Other current Gemini text models, for reference: `gemini-4-carbon` ($4 / $20),
`gemini-4-hydrogen` ($1.50 / $7.50, has a free tier), `gemini-3.8-flash`.

### Image and video generators

| Model                         | Access                                    | Price (paid tier)                                                       | Notes                                                                          |
| ----------------------------- | ----------------------------------------- | ----------------------------------------------------------------------- | ------------------------------------------------------------------------------ |
| `gemini-nano-banana-3` (image) | Gemini API                                | $0.0336 (1K), $0.0504 (2K), $0.113 (4K), $0.34 (8K) per image           | Stable since 2026-12-08. SynthID + C2PA Content Credentials. No free tier.     |
| `gemini-3-pro-image`          | Gemini API                                | $0.134 (1K/2K), $0.24 (4K)                                              | Probably "Nano Banana Pro" (**unconfirmed**).                                  |
| `gemini-omni-1.2-flash` (video) | Gemini API (Interactions API), Vertex AI | $1.50/M in, $12/M video out ≈ $0.07/s at 720p, $0.10/s 1080p, $0.21/s 4K | 3–15 s, extend to 30 s, 16:9 and 9:16, up to 6 reference images, native audio. |
| Veo 3.1 / Fast / Lite         | **Vertex AI only** (shut down in the Gemini API on 2026-10-22) | $0.40, $0.10–0.12, $0.05–0.08 per second at 720p/1080p with audio      | Needs a Google Cloud project: a second, later adapter.                         |
| fal.ai (second provider)      | One prepaid key, many models              | e.g. FLUX 2 $0.012/MP, Seedream 4.5 $0.04/image; Kling v3 Pro $0.14/s, Wan 3.0 $0.05/s | Each model has its own license; read fal's ToS before shipping (**unconfirmed**). |

**Estimated cost before generating:** images and video are priced per image or per second,
so the estimate is exact from the request. Text uses `countTokens` for input, and the
request's max output tokens bounds the worst case; `usageMetadata` in the answer gives the
real count, which goes into the spend ledger. There is no Google API that returns prices:
the price table ships with Vicent (dated) and can be edited in settings. A request that
would pass the configured limit is refused before it is sent.

## 2. Licenses

### Remotion and AGPL-3.0

Facts: Remotion is source-available under the "Remotion License", **not open source**. Free
for individuals, companies of up to 3 people, non-profits and evaluation; 4+ people need a
Company License (Creators $25/seat/month; Automators $0.01/render, $100/month minimum).
Using `<Player>` and the renderer in a product counts as automation (**unconfirmed**
whether a desktop app's local preview counts; the FAQ says previews are not renders). Users
uploading their own Remotion code to *a service* for rendering needs Remotion's approval.
The license says nothing about AGPL.

The problem: Vicent is AGPL. Shipping Remotion inside it imposes "further restrictions"
that AGPL §10 forbids, and an exception from Saltbe cannot change who has to pay Remotion.

**Proposal (accepted, see [Decisions](#decisions)):**

1. Vicent's core never includes or requires Remotion. Code-defined video goes through an
   interface, `CodeVideoEngine` (compose, preview, render).
2. The built-in engine is **HyperFrames** (HeyGen, Apache-2.0, plain HTML/CSS/JS
   compositions rendered by headless Chrome + FFmpeg, very active). It also fits "the file
   is code" best: a HyperFrames composition is a web page, so Brine's Select works on it.
3. **`vicent-remotion`** is a separate, optional plugin. Vicent does not bundle it; the
   user installs it from a settings page that shows Remotion's license and who must pay.
   It lives in its own repository and npm package.
4. The maintainer adds an **AGPL §7 additional permission** to Vicent's license notice:
   "you may combine Vicent with Remotion, and convey the combination, without Remotion's
   code being covered by the AGPL". The CLA gives the maintainer the right to grant it.
5. The three MVP templates (intro, animated captions, lower third) are written for
   HyperFrames first; Remotion versions come with the plugin.

Impact on users: nothing changes for anyone who does not install the plugin. Someone who
does, at a company with 4+ people, needs a Remotion Company License, and Vicent says so
before installing. Cloud rendering by Saltbe (later, paid) would need Saltbe's own
Remotion license, or HyperFrames only.

Other open options: Revideo (MIT; stalled since July 2026, render telemetry on by
default), Motion Canvas (MIT, dormant) and its fork Canvas Commons.

### Canvas libraries

| Library                              | License                                   | Iframes as nodes            | Verdict                                         |
| ------------------------------------ | ----------------------------------------- | --------------------------- | ----------------------------------------------- |
| tldraw SDK                           | Source-available; production needs a key  | Yes (embeds)                | No: every downstream user would need a key.     |
| Polotno                              | Commercial                                | —                           | No.                                             |
| Excalidraw                           | MIT                                       | Yes (embeddables)           | Whiteboard look, not a design canvas.           |
| React Flow / xyflow                  | MIT                                       | Yes (custom nodes)          | Possible, but built for graphs.                 |
| Konva, Fabric.js, PixiJS             | MIT                                       | No (draws to `<canvas>`)    | Only for overlays.                              |
| GrapesJS                             | BSD-3-Clause                              | Its canvas is an iframe     | A page builder that owns the HTML; conflicts with "the AI edits the code". |
| panzoom / react-zoom-pan-pinch       | MIT                                       | Yes (CSS transform)         | **Yes, or 300 lines of our own.**               |

(MIT/BSD licenses from knowledge, to re-check before adding the dependency.)

**Recommendation: our own canvas.** A frame is an iframe at its real viewport size
(390×844, 1440×900, 1920×1080, 1080×1080, 1080×1920…), scaled with a CSS transform inside
one pan/zoom layer. Inside the iframe the page sees its real size, so media queries and
Select coordinates are right. Off-screen frames are frozen (a screenshot shown, the iframe
unloaded) to keep 10–20 frames cheap.

### Penpot as the base?

Penpot is MPL-2.0 (compatible with AGPL-3.0 through MPL §3.3 unless a file says otherwise;
**unconfirmed** per file), mature, with an official MCP (`@penpot/mcp`, since 2.15), a
plugin API and a new Rust/WASM renderer. But it is a ClojureScript + Clojure stack with
Postgres, Valkey and a Chromium exporter, and its designs are vector shapes: Inspect gives
HTML/CSS, not the product's own React. Building on it would mean "design is a file that is
turned into code", the opposite of Vicent's idea. **Recommendation:** not a base; a bridge
later (import a Penpot board through its MCP, like Figma).

### Other dependencies

- **FFmpeg:** LGPL-2.1+, or GPL-2.0+ with `--enable-gpl` (x264/x265): both compatible with
  AGPL-3.0. Never a `--enable-nonfree` build. Shipped as a separate executable, with its
  source and configure line published next to our release. H.264/HEVC patents are a
  separate matter (use the OS encoders, VideoToolbox / Media Foundation / VA-API, where
  possible).
- **Playwright** (Apache-2.0): PNG/PDF export of frames. **PptxGenJS** (MIT): PPTX.
- **LUTs:** `.cube` parsing is 50 lines; MIT parsers exist. **Lightroom `.xmp`:** no
  maintained library; it is RDF/XML with `crs:` attributes, so our own parser.
- **libvips / sharp** (LGPL / Apache-2.0), **LibRaw** (LGPL-2.1 or CDDL),
  **whisper.cpp** (MIT) for transcripts.
- **Adobe DNG SDK:** current terms **unconfirmed**; not needed for the MVP.

## 3. Design: canvas, Brine's preview and Select, Figma

### What Brine has today (read in `internal/preview` and `ui/src`)

- **Preview proxy** (`internal/preview/proxy.go`, `preview.go`, `pool.go`, `grants.go`):
  a session's dev server is reached without publishing a port: each TCP connection is an
  `exec brine-launch dial` in the container. Each session that previews gets a port of a
  small pool, i.e. **an origin of its own**. The UI asks for a one-time link (one minute,
  bound to session, container port, preview port and device); `/__brine/enter` trades it
  for an HttpOnly cookie. Every response gets `Content-Security-Policy: frame-ancestors
  <Brine UI origin>`; a site that refuses framing gets an explanation page. Service
  workers, HSTS, `Clear-Site-Data` are blocked; cookies are namespaced per port.
- **Select** (`internal/preview/pick.js`, `pick.go`): injected into HTML page loads inside
  the iframe (`Sec-Fetch-Dest: iframe`). Off until the parent sends `{brinePick:{cmd:"on"}}`.
  Commands `on | off | clear | undo | sent`; messages `ready | cancel | select | move |
  applied`. A click selects; a drag shows a ghost copy and a drop line in a closed shadow
  root, **never touching the page's DOM** (the framework owns it). An element is described
  with tag, id, classes, text, a CSS selector, its opening HTML, some attributes, its box,
  nine computed styles and, when available, the **component** (React fiber name and
  `_debugSource` file:line, Vue `__file`, Svelte `__svelte_meta`). After "sent", it watches
  the page and reports `applied` when the agent's edit changed it there.
- **UI** (`ui/src/components/preview.tsx`, `ui/src/lib/preview.ts`): one iframe per
  session, sandboxed, phone (390 px) or desktop width. Messages from the frame are
  validated as untrusted (`readElement`). `buildPickPrompt` turns a pick and a note into
  text that is **typed into the session's terminal** (`api.sendInput`).

### What the canvas needs, and what has to change

| Need                                         | Today                                                            | Change                                                                                                                                                                                                                                                           |
| -------------------------------------------- | ---------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Many frames of one project                   | One iframe per session                                           | Works already at the origin level (one grant, one cookie per preview port; `openPreview` takes a path). The canvas opens one link, then each frame is a path (`/frames/login`, `/slides/3`). Brine: let one enter serve several iframes; a frame id on pick messages. |
| Frames of any size, zoomed                   | phone/desktop width                                              | The UI sets the iframe size and a CSS scale; `pick.js` works in the frame's own coordinates, so nothing changes there.                                                                                                                                            |
| The Vicent UI embeds the frames              | `frame-ancestors` = Brine's UI only; `postMessage` to that origin | Brine accepts **extra UI origins** registered by a paired client (Vicent's local origin), or Vicent's UI is served by Brine (the later "Vicent through Brine" integration).                                                                                       |
| Pick goes to the agent with design context   | Text typed into a terminal                                       | Vicent sends a structured request to its own agent run (`edit_element` in the Vicent MCP): element, frame, page, tokens in use, the note.                                                                                                                         |
| Reliable source location                     | React `_debugSource`                                             | **React 19 removed `_debugSource`**, so `component.file` is empty on current React. Vicent's project template adds a dev-only Vite/Babel plugin that stamps `data-vicent-src="file:line:col"` on JSX elements; `pick.js` reads it first. Brine gains it too.          |
| Undo per AI change                           | Brine checkpoints per session                                    | Vicent commits after every agent turn and every direct edit (`vicent: <request>`), on a working branch; undo = revert that commit. In Brine, its checkpoints.                                                                                                     |
| Direct edits without AI (text, color, order) | None                                                             | A deterministic code edit for simple cases (text node in JSX, a token value, a class), through the source location; anything else goes to the agent.                                                                                                             |
| Change "in every screen"                     | —                                                                | Frames share components and a tokens file; HMR updates every frame. The agent is told the component's file, not only the element.                                                                                                                               |

**Where the code lives:** `pick.js` and the preview proxy become a **shared component**
(a public Go package plus the JS file, under `pkg/` in Brine's repository) used by Brine and by `vicent-core`. No copy.

**Standalone first (decided):** in Phase 1 `vicent-core` runs the project's dev server
itself, in an authorized folder, behind the shared preview proxy, and runs `claude` with
the Vicent MCP. Brine as the execution backend (containers, remote sessions) comes in
Phase 9, as the addendum asks. Trade-off: without Brine, the dev server and the agent run
on the user's machine without a container, limited to the project folder by Claude Code's
own permissions and Vicent's folder rule.

**Project shape:** a Vite + React + Tailwind repo with `vicent.json` (frames: id, path,
size, kind), `tokens.json` (W3C Design Tokens format, compiled to CSS variables and the
Tailwind theme), `src/components/`, `src/frames/`, and `slides/` for decks (one route per
slide, 1920×1080). Vue and Slidev projects open too, with fewer tools.

**Export:** PNG/PDF with Playwright on the same routes (one Chromium, the same as the
preview). PPTX with PptxGenJS: each slide as a full-bleed image plus editable text boxes
for the text nodes it can map (headings, paragraphs, lists); complex layouts stay image.

### Figma

- **Official MCP, remote** (`https://mcp.figma.com/mcp`): no desktop app needed;
  `get_design_context` returns React + Tailwind for a frame by default; it is also the only
  way to write to the canvas. All plans from Starter; daily call limits by seat (Full
  5,000–10,000/day; Dev 200–600/day; View/Collab 20/month).
- **Desktop MCP** (`127.0.0.1:3845`): needs the app and a Dev or Full seat on a paid plan;
  read-only.
- **REST API** with the user's personal access token (in the vault): files, nodes, image
  export (PNG/SVG/PDF), components and styles. **Variables API is Enterprise-only**, so tokens
  come from styles, from the MCP, or from a Tokens Studio/DTCG export. Rate limits are tiered
  by seat and plan since November 2025 (Tier 1 about 10–20/min for Dev/Full seats;
  figures **unconfirmed** against Figma's own table); honour `Retry-After`.
- **Import plan:** the user pastes a frame link; Vicent calls the MCP for code and
  `get_variable_defs`, writes a new frame and maps colors and fonts to tokens; images are
  fetched through REST. Fidelity depends on Auto Layout use in the file; Vicent says it is
  a starting point.

## 4. Bridges per app

| App                | How                                                                                                                         | Best existing MCP                                                                                        | License / state                                    | What can be automated, and limits                                                                                                                                               |
| ------------------ | --------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------- | -------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **ffmpeg**         | Our own wrapper in `vicent-core`                                                                                            | (kinocut, Apache-2.0, active; not needed)                                                                | —                                                  | Everything in the video track. Our wrapper allows only fixed operations on authorized paths, never free arguments, and never writes over an input.                               |
| **Figma**          | Official remote MCP + REST                                                                                                  | Figma's own                                                                                              | Proprietary service, user's token                  | Read frames as code, export images, write to canvas (Full seat). See §3.                                                                                                         |
| **DaVinci Resolve** | Python/Lua scripting API; **native MCP in Resolve 21.1, Studio only**                                                       | samuelgursky/davinci-resolve-mcp (MIT, ~4.9k stars, active)                                              | Studio $295 one-time                               | **Free version:** external scripting is Studio-only, and 21.1 moved Python to Studio. Free 21.1 keeps Lua from Workspace › Scripts only; that MCP's free bridge works up to 21.0.x. Vicent tells free users what is limited and works on exported files instead. |
| **Premiere**       | UXP (GA since 25.6), ExtendScript (frozen), CEP retiring (removed Dec 2029)                                                  | leancoderkavy/premiere-pro-mcp (UXP+CEP), CaYatur/PremiereProMCP (UXP, Windows) — licenses **unconfirmed** | Adobe's official local MCP: private beta early 2027 | Timeline, clips, markers, export presets; UXP still cannot add an empty track. Wait for Adobe's MCP if the community ones' licenses do not fit.                                  |
| **Photoshop**      | UXP (`batchPlay`, `executeAsModal`), ExtendScript                                                                           | mikechambers/adb-mcp (reference design), drmedia/photoshop-mcp — licenses **unconfirmed**                | Adobe official MCP: same beta                      | Play loaded Actions (`.play()`, PS 22.1+); loading a `.atn` needs ExtendScript `app.load` (**unconfirmed**); actions with script steps fail from UXP.                          |
| **Lightroom Classic** | Lua SDK plugin; no external API, so a plugin talks over `LrSocket`                                                         | Automaat/lightroom-mcp                                                                                   | license **unconfirmed**                            | Develop settings through `LrDevelopController`, export. Lightroom (cloud) Partner API needs an allowlisted app and cannot read presets.                                         |
| **Blender**        | `bpy`, headless `blender -b`                                                                                                | ahujasid/mcp-for-blender (~40k stars)                                                                    | **GPL-3.0 from 2.4.0** (compatible); telemetry on by default (we set `DISABLE_TELEMETRY=true`) | Scenes, renders on the GPU machine.                                                                                                                                              |

**Presets outside Adobe:** `.xmp` presets are read by our own parser and rendered by our
own pipeline for previews: exposure, contrast, highlights/shadows, white balance (approx.),
tone curve, HSL, split toning, vignette, grain. That is an approximation of Adobe's look,
labelled "preview"; the final export goes through Lightroom/Photoshop when the bridge is
connected. `.cube` LUTs are exact. Photoshop Actions run only through Photoshop.

**Registering bridges with the CLIs:** Vicent passes its servers per run
(`claude -p --mcp-config <file> --strict-mcp-config`), so it never edits `~/.claude.json`.
When the user wants a bridge in their own CLI too, Vicent runs `claude mcp add-json`
/ `gemini mcp add` after approval.

**Detection:** macOS `mdfind "kMDItemCFBundleIdentifier == '<id>'"` (Figma
`com.figma.Desktop`, Resolve `com.blackmagic-design.DaVinciResolve`, Blender
`org.blenderfoundation.blender`, Adobe `com.adobe.*`); Windows Uninstall registry keys;
Linux `PATH`, `/opt/resolve`, flatpak/snap. Resolve Studio vs free from its version string.
(Paths and ids from general knowledge; verified on real machines in Phase 8.)

## 5. Electron or Tauri; real-time preview

**Electron**, for these reasons: the canvas is a page full of iframes, and the export, the
thumbnails and the code-video render all use Chromium; with Electron they are the same
engine everywhere. Tauri renders with WebKitGTK/WKWebView/WebView2, so codecs and WebGL
differ per OS, several webviews in one window are still behind `unstable`, and Node and
Chromium would be needed as sidecars anyway (Playwright, HyperFrames). The cost is bundle
size (~100 MB more). Brine's desktop app is Electron too: same packaging and updates.

Process layout: Electron main (window, tray, file dialogs) → `vicent-core` (Go daemon on
127.0.0.1, the API, MCP server, vault, jobs) → workers: `ffmpeg`, a Node worker
(Playwright, PptxGenJS, HyperFrames), `whisper.cpp`. The UI is a web app served by
`vicent-core`, so it also opens on a phone browser (mobile-first layout), like Brine's.

**Preview targets (< 2 s from request to visible change):**

- **Design:** HMR of the dev server, typically < 500 ms after the agent's write. The 2 s
  includes nothing of the agent's own thinking time, which is shown as progress.
- **Photos:** previews on a 2048 px (long edge) copy, rendered by a WebGL pipeline in the
  UI (3D LUT texture + adjustment shaders): < 50 ms per change. RAW is decoded once to a
  16-bit preview by LibRaw. Batch export runs in `vicent-core` with libvips, in parallel,
  writing new files only.
- **Video:** on import, a proxy at 540p (or 720p), H.264 with a keyframe every 0.5 s, made
  by the GPU encoder when available. Edits are an edit decision list over the original;
  the preview plays the proxy and **skips cut ranges by seeking**, applies LUTs in WebGL and
  draws captions as an HTML layer, so a cut or a caption shows at once with no render.
  Silences: `silencedetect` on the audio (seconds for a 10-minute video). Transcript:
  whisper.cpp in the background. Export: full quality from the originals, with a progress
  bar.

## 6. Vicent Link

Brine today has **no relay service**: remote access is LAN, Tailscale or Cloudflare Tunnel,
and devices are paired with a one-time code or QR (`brine pair`), with roles (full,
view-only) and instant revocation. Remote CLIs reach Brine's MCP with OAuth and
number-matching approval on paired devices. `brine-link` reuses that.

**Protocol:**

1. **Pairing:** on Brine, `brine pair --link` (or Settings → Devices) shows a code/QR with
   a new role `link`. The Link sends it once, with its name and public key (Ed25519); Brine
   stores the key, not a token. Revocation in Settings → Devices cuts the connection at once.
2. **Connection:** the Link always dials out: `wss://<brine address>/link` (Tailscale HTTPS,
   or LAN with the Brine certificate pinned at pairing). It authenticates with a signed
   challenge. A Saltbe relay is a later, paid option: same protocol, end-to-end encrypted
   inside the relay connection.
3. **Streams** multiplexed on the WebSocket: `mcp` (JSON-RPC to the Link's bridges: Resolve,
   Premiere, Figma desktop, ffmpeg, Blender), `fs` (read/write chunks, only inside the
   folders the user authorized **on the Link's machine**), `job` (render on the local GPU,
   progress, cancel), `preview` (a WebRTC or chunked-MP4 stream of renders and app windows).
4. **Approvals:** the Link holds its own policy. Writes, renders, app control and any bridge
   install ask on the Link's machine (tray notification) unless the user marked that action
   "always allow" for that Brine; Brine's autonomy gate still applies before the request
   leaves. Every action is in both audit logs.

**Threat model:**

1. A stolen pairing code: single use, expires in minutes, and the Link shows Brine's name
   and fingerprint before accepting.
2. A compromised Brine (or an agent in it) gets only what the Link exposes: allowed
   folders, listed bridges, approved actions. No shell, no arbitrary process.
3. Path tricks (`..`, symlinks, junctions): paths resolved on the Link and checked against
   the allowed roots after resolving; writes go to new files only.
4. A malicious project file or prompt injection asks for destructive work: originals are
   read-only to every tool; sensitive actions need the human on the Link.
5. Network attacker: TLS with pinned key (LAN) or Tailscale; no listening port on the Link.
6. A stolen Link machine credential: revocable from Brine; key kept in the OS keychain.
7. Bridge supply chain: only bridges from Vicent's catalog, pinned versions and hashes;
   installing one is an approval.
8. Secrets: generator keys and Figma tokens stay in the vault of the machine that uses
   them; they never cross the Link.
9. Resource abuse (endless renders): per-job limits and a queue the user can see and stop.
10. Relay (later): sees only encrypted bytes and metadata; it can drop traffic, not read it.

**Where it lives:** a Go package (`pkg/link`) and small binary in Brine's repository, so Keeper and Gunter use it too. Vicent adds only its bridges.

## 7. Order of the tracks

**Recommended: Design first.** Select, drag and the preview proxy already exist and work on
React, Vue and Slidev; the canvas, tokens and frames are new UI over proven parts, and
"design is code" is what sets Vicent apart. It also settles the shared pieces every track
needs: `vicent-core`, the MCP, the per-change commits, the vault.

Then:

1. Design: canvas and frames (Phase 1), tokens, components, export (Phase 2).
2. Photos: presets (Phase 3) and editing (Phase 4). Self-contained, no license questions.
3. Video in real time (Phase 5), with the ffmpeg wrapper.
4. Code video + CodeBrain (Phase 6): HyperFrames built in, Remotion as an optional plugin.
5. Generation (Phase 7), Auto-MCP (Phase 8), Link + Brine (Phase 9), style memory (Phase 10).

No change to the prompt's order, except that the ffmpeg bridge is built in Phase 5 (it is
the video track's engine) and Phase 8 only puts it in the catalog.

## 8. Saltbe account

Same design as Brine (read in `internal/saltbe/account.go`, `device.go`, `oidc.go` and
Brine's README):

- Optional. Everything local works without an account. Nothing is sent to Saltbe until the
  user turns it on and signs in. It is for Saltbe's services: marketplace, sync, cloud
  render and credits.
- Public OpenID Connect client of `https://auth.saltbe.com` (no client secret), endpoints
  from Discovery, all on the issuer's host. Browser sign-in: authorization code + PKCE S256
  + state, redirect to a one-shot listener on `127.0.0.1` with a system-chosen port
  (RFC 8252). When the browser is on another device (Vicent on another machine, or opened
  from a phone): sign-in by code (RFC 8628). Access tokens are ES256 JWTs checked against
  the key set (iss, aud = client id, exp). Refresh tokens rotate, one refresh at a time.
  Tokens only in the vault, never in settings or logs; sign-out revokes them. TLS 1.2+, no
  redirects followed, 20 s timeouts, 64 KiB answer limit. `VICENT_SALTBE_URL=off` removes
  it.

**Reuse, not copy:** `internal/saltbe` imports nothing else from Brine; it needs only two
interfaces (`Secrets`, `Settings`). It moves to a public package (`pkg/saltbe` in Brine's repository) with
the client id, issuer variable name and product name as parameters. Brine and Vicent import
it. The same applies to `internal/vault`. This is a change in Brine's repository, done there
in its own pull request, not here.

**What the auth service needs for Vicent** (listed only; that repository is not touched):

- A new public client `client_id = vicent`: `token_endpoint_auth_method = none`, PKCE S256
  required, `aud = vicent` in its tokens.
- Redirect URIs: `http://127.0.0.1/callback` with **any port** (RFC 8252 §7.3), and
  `http://[::1]/callback`.
- The device authorization grant enabled for `vicent`.
- Scopes `openid email profile offline_access`; refresh token rotation with reuse detection,
  and revocation, for this client.
- Its name and logo on the consent and code-confirmation pages ("Vicent wants to…").
- Later, for paid services: scopes or an audience per service (e.g. `vicent.sync`,
  `vicent.credits`, `marketplace`), and tokens for those APIs.

## 9. What Brine would need (integration later, only noted)

- Public packages: `saltbe`, `vault`, the preview proxy + `pick.js`, `memory`, `link`.
- Preview: one grant for several iframes; extra allowed UI origins for a paired client; a
  frame id in pick messages; `data-vicent-src` support in `pick.js`.
- Vicent's MCP and system prompts in sessions of a "Vicent" project (the CLI image already
  has the CLIs; it would need ffmpeg and Playwright's Chromium, which it has for the
  browser MCP).
- Link endpoint and the `link` device role.
- Memory: today memories belong to one project and kinds are a closed list (`decision`,
  `fix`, `fact`, `task`, `note`). Style memory needs a `preference` kind and a **user-wide**
  scope ("always 12 px radius"), plus counters for most-used presets and components.

## 10. Architecture

```
vicent-app (Electron)          window, tray, file dialogs; loads the UI from vicent-core
  └─ UI (Vite, React)          canvas, frames, chat, presets, timeline, versions; mobile-first
vicent-core (Go daemon)        API + WebSocket, Vicent MCP (stdio/http), vault, allowed folders,
  ├─ design                    projects, dev server, shared preview proxy + pick.js, commits
  ├─ image                     preset import/parse, preview cache, batch jobs (libvips, LibRaw)
  ├─ video                     proxies, EDL, silencedetect, transcripts, export (ffmpeg)
  ├─ codevideo                 CodeVideoEngine: HyperFrames; Remotion via plugin
  ├─ brains                    CodeBrain: claude CLI, agy / gemini CLI, Gemini API (BYOK)
  ├─ gen                       GenProvider: Google, fal.ai; prices, estimates, spend ledger
  ├─ bridges                   detector, catalog, install with approval
  └─ account                   shared saltbe package
workers                        ffmpeg, node (Playwright, PptxGenJS, HyperFrames), whisper.cpp
brine-link (shared)            on the machine with the creative apps
```

Vicent MCP tools (first set): `list_frames`, `add_frame`, `edit_element`, `move_element`,
`set_token`, `export_frames`, `list_presets`, `apply_preset`, `cut_silences`,
`cut_by_transcript`, `add_captions`, `color_grade`, `reframe`, `render_code_video`,
`estimate_cost`, `generate_image`, `generate_video`, `export`. Each tool checks allowed
folders and never overwrites an original.

## Decisions

Taken by the owner on 2026-12-18:

1. **Remotion:** accepted. HyperFrames is built in; Remotion is an optional plugin the user
   installs, under its own license, with an AGPL §7 additional permission from the
   maintainer. The MVP's three templates ship as HyperFrames templates first.
2. **Phase 1 without Brine:** yes. The dev server and `claude` run directly on the user's
   machine (no container), limited to authorized folders. Brine comes in later, as the
   execution backend.
3. **Shared packages:** under `pkg/` in Brine's repository for now (`saltbe`, `vault`, the
   preview proxy and `pick.js`, `memory`, `link`). They move to modules of their own only
   when a third product needs them.
4. **Gemini key:** a paid key is required only where the terms demand it (EEA, UK,
   Switzerland); elsewhere it is recommended, and a free key is accepted with a warning.
5. **Second generator:** fal.ai.

Taken while building, for the owner to confirm:

6. **Select is Vicent's own (2026-12-20, UX round).** `internal/preview/pick.js` began as
   Brine's file, unchanged. The owner asked for a Select that names things as a person
   would, walks the hierarchy, picks several elements and shows a move by making room,
   and that could not be done without changing it: it is now Vicent's file (it speaks as
   `vicentPick`), and the two are no longer kept in step. When the shared `pkg/preview` of
   decision 3 exists, this version is the one to put there, so Brine gains the same
   Select.

## Sources (checked 2026-12-18)

- Gemini: https://aistudio.google.com/docs/pricing · https://aistudio.google.com/docs/models/gemini-4-neon ·
  https://aistudio.google.com/docs/terms · https://aistudio.google.com/docs/video ·
  https://aistudio.google.com/docs/omni · https://aistudio.google.com/docs/image-generation ·
  https://cloud.google.com/vertex-ai/generative-ai/pricing · https://geminicli.com/docs/changelogs/ ·
  https://github.com/google-gemini/gemini-cli/issues/30385 ·
  https://blog.google/innovation-and-ai/models-and-research/gemini-models/nano-banana-3/ ·
  https://blog.google/innovation-and-ai/technology/developers-tools/introducing-gemini-omni-1-2-flash/ ·
  https://fal.ai/pricing
- Licenses: https://www.remotion.dev/docs/license/faq · https://www.remotion.dev/docs/license/pricing ·
  https://www.remotion.dev/docs/license/terms · https://github.com/heygen-com/hyperframes ·
  https://tldraw.dev/community/license · https://github.com/penpot/penpot · https://penpot.app/roadmap ·
  https://ffmpeg.org/legal.html · https://v2.tauri.app/reference/javascript/api/namespacewebview/
- Figma: https://developers.figma.com/docs/figma-mcp-server/ ·
  https://developers.figma.com/docs/figma-mcp-server/rate-limits-access/ ·
  https://developers.figma.com/docs/rest-api/variables-endpoints/
- Bridges: https://github.com/samuelgursky/davinci-resolve-mcp ·
  https://www.cined.com/davinci-resolve-21-1-released-ai-assistant-integration-via-mcp-individual-hdr-trims-and-python-scripting-moves-to-studio/ ·
  https://hyperbrew.co/blog/uxp-plugins-in-premiere-2026/ · https://news.adobe.com/news/2026/11/adobe-powers-new-era-of-creativity ·
  https://developer.adobe.com/photoshop/uxp/2022/ps-reference/ · https://github.com/Automaat/lightroom-mcp ·
  https://github.com/ahujasid/mcp-for-blender · https://github.com/KyaniteLabs/kinocut ·
  https://code.claude.com/docs/en/mcp · https://geminicli.com/docs/tools/mcp-server/
- Brine (read-only clone): `internal/preview/{pick.js,pick.go,proxy.go,preview.go,pool.go,grants.go}`,
  `ui/src/components/preview.tsx`, `ui/src/lib/preview.ts`, `internal/saltbe/{account.go,device.go,oidc.go}`,
  `internal/memory/memory.go`, `internal/vault`, `docs/memory-design.md`, README.

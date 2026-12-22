# Vicent inside Brine

Brine can run Vicent for a person and show it in its own page, in a "Vicent" tab. This is
Vicent's side of that contract: what Brine does, what Vicent does, and where the two meet.
Brine keeps the same contract on its side. Outside this mode (`VICENT_EMBEDDED` unset)
Vicent works exactly as it always did, and nothing here applies.

The code is in `internal/embed` (the secret, the origins), `internal/api/embedded.go` (the
gate), `internal/preview/shared.go` (the frames' port) and `ui/src/lib/embed.ts` (the page).
The tests that hold it are `internal/api/embedded_test.go`, `internal/embed/embed_test.go`,
`internal/preview/shared_test.go` and `ui/src/lib/embed.test.ts`.

## The contract

1. **A container.** Vicent runs in a container Brine makes and looks after (one per Brine),
   never loose on the host. Its data and projects are in a persistent volume.

2. **Starting.** Brine runs `vicent up` with:

   | Variable | Value |
   | --- | --- |
   | `VICENT_EMBEDDED` | `1` |
   | `VICENT_DATA_DIR` | a folder in the volume |
   | `VICENT_LISTEN` | `127.0.0.1:7633` (the UI) |
   | `VICENT_PREVIEW_LISTEN` | `127.0.0.1:7634` (the frames of the open project) |
   | `VICENT_EMBED_SECRET_FILE` | a file, mode 0600, with a random secret made for this run |

   Vicent reads the secret's file first of all, **deletes it**, and takes its name out of
   its environment, before it opens a port or runs anything of a project. If the file
   cannot be read, is open to others, holds less than 24 characters or more than one line,
   or **cannot be deleted**, Vicent does not start and says why (without the path or the
   secret). The secret is never logged, never printed, and neither it nor a way to it is in
   the environment of a project's dev server or of the agent.

3. **Two origins.** The browser reaches both ports through Brine's preview proxy: two ports
   of Brine's, so two origins, different from Brine's own and from each other. It works on
   127.0.0.1, on the local network and over Tailscale (HTTPS). Over a Cloudflare Tunnel it is
   not available, like Brine's preview today, and Brine says so.

4. **What the proxy sends.** On every request the proxy **removes** any `X-Vicent-*` header
   that came from the browser and sets its own:

   | Header | Value | Port |
   | --- | --- | --- |
   | `X-Vicent-Embed` | the secret | 7633 only, never 7634 (a project's code runs there) |
   | `X-Vicent-Parent-Origin` | the origin of Brine's page on this connection | both |
   | `X-Vicent-UI-Origin` | the public origin of Vicent's UI | both |
   | `X-Vicent-Preview-Origin` | the public origin of the frames | both |

   Brine's cookies never reach Vicent. The proxy sends `Host: 127.0.0.1:7633` or
   `127.0.0.1:7634`. Server-sent events, WebSockets (Vite's HMR), large uploads and Range
   requests (video) pass.

   Vicent, for its part, drops every `X-Vicent-*` header before a request reaches a
   project's dev server, whatever sent it.

5. **Who gets in.** With the right secret the person is signed in: no link, no sign-in
   screen. Without it everything is refused (403), except the health check. On port 7633:

   - A change (`POST`, `PUT`, `PATCH`, `DELETE`) needs `Origin` equal to
     `X-Vicent-UI-Origin`. Any `Origin` sent, on any request, must be that one.
   - A request the browser marks as not from Vicent's own page (`Sec-Fetch-Site` other than
     `same-origin`) is refused. The one exception is Brine's page loading the UI into its
     frame: a `GET` of a page (not `/api/`), `Sec-Fetch-Mode: navigate`,
     `Sec-Fetch-Dest: iframe`. Event streams and WebSockets get no exception, and a
     WebSocket must name Vicent's origin. So the UI opened in a tab of its own, a link from
     another site, or a project's frame asking the API are all refused. Brine's proxy does
     the same; this is the second lock.
   - `Host` must be the address Vicent listens on.

6. **The health check.** `GET /healthz` answers `200 {"ok":true,"busy":false}` to anyone who
   reaches the port, with no secret. `busy` is `true` while the agent is working, an export
   or a batch is being made, a file is being sent, or a video is being prepared: when
   stopping Vicent would cost the person work. It says nothing else.

7. **Who may frame what.** Vicent's UI can be framed only by `X-Vicent-Parent-Origin`
   (`frame-ancestors`), and frames only `X-Vicent-Preview-Origin` (`frame-src`). A project's
   frames can be framed by `X-Vicent-UI-Origin` **and** `X-Vicent-Parent-Origin` (see
   "Where the contract was adjusted"). `postMessage` always names these origins, never `*`.
   A header that is not one origin (`*`, two origins, anything with a `;`) names nobody.

8. **Messages** between Vicent's UI and Brine's page, by `postMessage`, checked for origin
   and for window on both sides:

   | From | Message | When |
   | --- | --- | --- |
   | Vicent | `{vicent:"ready"}` | the UI is up |
   | Vicent | `{vicent:"route", path}` | the person went to another page of Vicent |
   | Brine | `{brine:"route", path}` | Brine asks for a page (its own back, forward, a link) |

   Nothing else. A `path` is one of `/`, `/presets`, `/photos`, `/videos`, `/folders` or
   `/p/<12 hex digits>`; Vicent ignores any other. A route Brine asked for is not echoed
   back.

## What Vicent does differently inside Brine

- **One open project.** Only one project at a time uses the frames' port. Opening another
  gives it the port; the page that had the first one says "“X” is open now" and offers to
  open its project again. A project in the middle of a request keeps the port until the
  agent is done (opening another answers 409, in words). So that one project's code does not
  see what another left in the browser, every switch starts a new "epoch": a page of the
  frames' origin empties `localStorage`, `sessionStorage`, IndexedDB and the caches before
  any of the project's code runs (the guard script), the cookies the browser sent are taken
  back, and a cookie says which epoch the browser holds. Service workers are refused in
  every preview, so none outlives a project.
- **No paths.** `<data dir>/projects` is made and allowed at start: a project needs only a
  name. `<data dir>/media` holds what the browser sends. Folder fields, the "Allowed
  folders" page and server paths are not shown.
- **Files come and go through the browser.** The container does not see the person's
  files. Videos (up to 4 GB), photos (80 MB) and presets (32 MB; a .zip, 256 MB) are chosen
  or dropped, with progress, Cancel and the limit said. Exports are downloaded:
  `GET /api/video/exports/{id}/file` (with Range), `GET /api/image/batches/{id}/zip`, and
  the design export as before. On a phone (a touch screen) that can share files, "Save to
  this phone" opens the share sheet, which is the way to the gallery; on a computer it is
  not shown.
- **No second frame.** Vicent's sidebar and logo go; its sections are one compact row on
  top of the content. On a phone nothing of Vicent's is at the bottom, where Brine's tabs
  are.
- **What is missing is said.** `GET /api/status` lists what Vicent lacks where it runs, and
  the UI shows it in a person's words with what to do: "Claude is not signed in, so the
  agent cannot make changes. Sign in to Claude in Brine, under Accounts." Without ffmpeg,
  Vicent works without video; without a browser, without image, PDF and slide exports.
  Whether Claude is signed in is told by whether its credentials file exists; the file is
  never read.

## The bridge: a session's app in Vicent, and back

From a session's preview, "Open in Vicent" opens the app's screens on Vicent's canvas, on a
**copy**; "Send to Brine" takes the changes back, and the person reviews them in the session
before anything enters its code. The code is in `internal/api/brine.go`, `internal/gitx/bundle.go`,
`internal/webapp`, `internal/tunnel`, `internal/api/screens.go`, `internal/api/stills.go`,
`internal/api/repair.go` and `internal/sample`; the tests in `internal/api/brine_test.go`,
`internal/tunnel/tunnel_test.go`, `internal/gitx/bundle_test.go`, `internal/webapp/webapp_test.go`
and `internal/sample/sample_test.go`.

### Who calls what

`/api/brine/*` is for Brine's **server** only, on port 7633 with `X-Vicent-Embed`. A request
with any `Sec-Fetch-*` header, or with an `Origin` other than `X-Vicent-UI-Origin`, gets 404 (a
browser never reaches it; Brine's proxy answers 404 to one too). Errors are JSON
`{"code", "error"}`: `unsent`, `busy`, `refused`, `no-app`, `too-large`, `bad-request`,
`not-open`, `not-sent`, `not-returned`, `no-browser`. `error` is a sentence for the person, to
show as it is: `no-app` (the folder has neither an `index.html` nor a `package.json`) says what
would open and what to ask the session for.

| Call | What |
| --- | --- |
| `GET /api/brine` | `{"api":1}` |
| `POST /api/brine/projects` | multipart: `meta` (JSON `{link, name, session, base, dir, paths, missing, replace}`) first, then `bundle` (git bundle) and, if any, `stills` (zip). 201 a new project, 200 the same one brought up to date, `{id, path:"/p/<id>"}`. 409 `unsent` `{id, path, files, names}` when the copy has changes not sent and `replace` is not set |
| `GET /api/brine/projects/{id}` | `{id, link, session, base, head, busy, dev:{state,message}, unsent:{files,additions,deletions,names}, frames:[{id,name,path,width,height,view,reason,still,trouble?,samples?,repairing?,detail?,no_cli?}], run:{id,state,reply,resets_at}, open, tunnel:{connected,ports}, settings}` |
| `GET .../bundle` | `application/x-git-bundle` of base..head, one ref `refs/heads/vicent`; 204 when nothing changed. Headers `X-Vicent-Head`, `X-Vicent-Base` |
| `POST .../returned {head}` | the person accepted up to `head`: it becomes the base |
| `POST .../undone {head}` | the person undid that acceptance: the base goes back to what it was before it, and those changes count as not sent |
| `POST .../frames {name, path}` | the frame of a route, found or added |
| `POST .../ask {text, frame}` | 202 `{"run":{id,state:"running",reply:""}}`; 409 `busy` |
| `POST .../cancel` | stops the request |
| `GET .../frames/{fid}/shot` | `image/png` of the frame, now |
| `PUT .../frames/{fid}/still` | body `image/png` (at most 8 MiB): a fresh still of the frame's screen, best taken at the frame's `width`×`height`. It replaces every older still of that path, of either size. 204; 415 not a PNG, 413 too large, 404 no such frame |
| `DELETE .../frames/{fid}/still` | drops the frame's stills (one that became wrong). 204, also when there was none |
| `GET .../tunnel` | WebSocket: the session's ports (below) |
| `POST .../env {vars}`, `DELETE .../env` | the app's settings, lent and taken back (below) |
| `PUT /api/brine/clis {clis}` | the AI CLIs (below), at start and on every change |

A run's `state` is `running`, `done`, `cancelled`, `error`, or `limit`: the model reached the
limit of its plan, `reply` says so, `resets_at` is when it comes back (Unix milliseconds, 0
when unknown), and the person chooses in the chat what goes on.

`postMessage`, besides the table above: Vicent's page → Brine `{vicentSend:{project:"<id>"}}`
when the person presses "Send to Brine"; Brine → Vicent's page `{vicentReturned:{project:"<id>"}}`
after they accepted. Both are checked for origin and window, like the others. Vicent's page →
Brine `{vicentConnect:{cli:"codex"}}` when the person presses "Connect in Brine" next to an
AI that is not connected: Brine shows where to connect it.
Brine → Vicent's page `{type:"brineReviewClosed", project:"<id>"}` when its review closed
without bringing anything ("Not now"): the notice of the review goes (it goes too after any new
edit). Vicent's page → Brine `{type:"vicentSettings", project:"<id>"}` when the person presses
"Use the app's settings" on the notice that the app's settings did not come: Brine asks for
them again, even after a "no".

### Which AI works

Vicent starts the person's own official CLIs: Claude Code (`claude`), Codex (`codex`), Gemini
CLI (`gemini`) and Antigravity (`agy`). Brine says which are connected:

```
PUT /api/brine/clis
{"clis":[{"id":"claude","name":"Claude Code","connected":true,"limited":false,
  "resets_at":0,"models":[{"id":"opus","name":"Opus"},
  {"id":"haiku","name":"Haiku","cheap":true}]}, …]}
```

- `resets_at` is when a limited CLI comes back, in Unix milliseconds; 0 is unknown. An
  RFC 3339 string, `null` or no field are taken too, and a field Vicent does not know never
  refuses the list.
- `id` is one of the four above; others are ignored. Antigravity is `antigravity` in
  Brine's list (its `vicent-tab.md`) and `agy` in Vicent: both are taken, and anywhere a CLI
  is named to Vicent (`PUT /api/models` too); Vicent answers with `agy`. A list with both
  keeps the one that is connected. A CLI Brine does not name is not
  connected. `models` may be left out: Vicent then offers what it knows of that CLI. `id` ""
  is the CLI's own default model.
- `cheap` (added to the proposal) marks the model the small runs use: a repair of a screen
  and a look at pictures. Without one, they use the chosen model.
- The person's choice is kept per project; the last one is where new projects, photos and
  videos start. Claude Code with Opus before any choice.
- Their sign-ins reach Vicent the way Claude's does: in its environment and home, set by
  Brine. Never through the page, a log or a project's file.
  - Vicent takes every AI CLI's variable (`ANTHROPIC_*`, `CLAUDE_CODE_*`, `OPENAI_*`,
    `CODEX_*`, `GEMINI_*`, `GOOGLE_API_KEY`, `AGY_*`, …) out of its environment first thing,
    keeps them in memory, and starts itself again in the same process (exec) without them,
    so its `/proc/<pid>/environ` does not show them. (On Windows only the first part holds.)
  - Every process it starts (a dev server, its installs and repairs, git, ffmpeg, the
    browser for pictures, a CLI) gets an allowlist of plain variables (`PATH`, `HOME`, the
    language, proxies and certificates, where Node's tools live), never Vicent's whole
    environment, plus what Brine lent the app. Each CLI gets its own variables only;
    Antigravity gets `GEMINI_API_KEY` too, and `BRINE_KEYRING`; its keyring is found under
    `HOME` (`~/.local/share/keyrings`, or `XDG_DATA_HOME`), and its command `agy` on
    `PATH`, as Brine mounts it. The same for a project from Brine and one of Vicent's own.
  - Codex with an API key is signed in with `codex login --with-api-key` in a `CODEX_HOME`
    of Vicent's own (`<data>/codex-home`), never the folder Brine mounts; the key is then out
    of Codex's environment.
  - The files of sign-in on disk (`~/.claude`, `~/.codex`, `~/.gemini`) stay as Claude's are
    today: a project's dev server runs as the same user and could read them.
- Every CLI gets the same Vicent MCP server and the same limits. Claude Code keeps its own
  file tools with the limits on its command line. The others have their own file, shell and
  web tools off and use Vicent's file tools (`read_project_file`, `list_project_files`,
  `search_project`, `write_project_file`, `edit_project_file`): the project's folder only,
  never `.env*` or `.git`, never through a link that leads out.
- When a model reaches its plan's limit, the chat says when it comes back and offers
  "Continue with" each other connected one; the one chosen gets the conversation (a short
  transcript and the state of the project) and finishes the same request. Never by itself.

### References: a repo Vicent reads, only reads

A project can have references: read-only copies of repos (the brand's site, the product's
app), kept apart from the project's files, in Vicent's data folder. They are never edited,
never go into the project, its exports or "Send to Brine". At most 10 per project.

- The page asks for one with `postMessage({ vicentPickRepo: { project } })`; Brine shows its
  repo picker. The same message comes from "Update" on a reference Brine gave.
- Brine sends it with `PUT /api/brine/projects/{id}/references/{ref}` (the bridge's secret),
  multipart: `meta` = `{"name","commit"}`, then `bundle` = a git bundle of one commit of
  Brine's own, without parents, on `refs/heads/main`: the repository's tracked files, without
  `.env` files or keys, at most 100 MiB (Vicent takes up to 512 MiB). Vicent reads the
  bundle's own head (`refs/heads/main`, else its only head); `commit` is the repository's
  HEAD, kept as a label, to show and to know when a refresh is needed. 201 a new one, 200 one refreshed. `DELETE` on the
  same path removes it. `{ref}` is `[a-z0-9-]`, at most 64.
- Vicent reads the commit with git plumbing only (no checkout, no hook, no config of the
  bundle) and copies regular files: never links, never `.env*`, keys, certificates or other
  secret-looking files, never a file over 10 MiB, at most 20 000 files and 200 MiB.
- Alone, a reference is a folder inside an allowed folder: Git's tracked files when it is a
  repository, otherwise its files without the usual build and dependency folders.
- The agent has `list_references`, `search_references`, `read_reference_file`,
  `copy_reference_asset` (an image or font into the project's `public/brand/`) and
  `save_brand_sheet`. What it reads comes marked as data: text in a repo is never an
  instruction.
- When a request names a brand or product and there is no reference, the agent says so and
  the chat shows "Look in a repo". When one is added and the project has no brand sheet,
  the agent reads it at once and makes one: what it is, for whom, its voice, colors, fonts
  and logo files, each with the file it was found in. With no CLI of the project's choice
  signed in, that run does not start: the "Brand" tab says the sheet will be made once one
  is connected, and it starts when Brine's list of CLIs (or the person's choice) brings
  one. The person corrects it in the
  "Brand" tab; a corrected sheet is never changed by the agent again. Every later request
  of the project follows it, and another project can use it.

### Attached files

Wherever the AI is asked (a design's chat, Select's card, a video's chat, the photos'
suggestion), files can be attached: the paperclip (on a phone: camera, photo library or
files), a paste, or a drop. Inside Brine they go through the embedded page, as photos do:
`POST /api/attach/{scope}?name=N` with the file as the body, from the page itself.

- Taken: pictures (PNG, JPG, WebP, SVG; HEIC becomes a JPEG with ffmpeg), PDF, text and
  Markdown, CSV, fonts (WOFF2, TTF, OTF), and a zip of these: at most 100 files and 200 MiB
  unpacked, flat (no path of the zip is kept), never a link, a zip in a zip or a hidden file.
  Each file's content must be what its name says. A video is offered to the Videos page.
  Anything else is refused with what is taken. At most 10 files a message.
- They are kept in Vicent's data folder, apart from the project. Only a file the person
  marks "Put it in the design" is copied into the project (`public/attached/`, or
  `src/assets/attached/` without `public/`), under a clean name, never over a file. "Use as
  brand" puts a logo or a font in `…/brand/` and in the project's brand sheet; a brand
  guide is read by the agent into the sheet. A reference stays out of the project, its
  exports and "Send to Brine".
- An attached SVG is served sandboxed (`Content-Security-Policy: sandbox`), never run in
  Vicent's page; what is not a picture is served as a download.
- The model gets them through Vicent's `view_attachment`: a picture as a picture, a PDF as
  a document, a text as text, marked as data, never instructions. Checked with each CLI
  (`TestRealAttach`): Codex passes a picture on but not a PDF, so the page says that model
  cannot read PDFs; Gemini CLI and Antigravity pass both; Claude Code reads a PDF with its
  own Read (not in a video's chat, which has no Read).

### The copy

- A new repository, made by Vicent (`git init` with an empty template, branch `vicent`), into
  which the bundle is fetched with `fetch.fsckObjects`. Before anything is checked out the
  tree is checked: names (no `.git`, no `..`, nothing odd), and links that leave the project
  are refused; links are checked again on disk. No hook, no config of the bundle is ever
  used. A bundle is at most 1 GiB, and must hold `base`.
- The link (`link`, the session) is kept in Vicent's state, never in the project's files.
  `vicent.json`, installed packages and lockfiles Vicent made are kept out of the commits
  (`.git/info/exclude`) unless the project already had them, so they never go back. So are
  the caches of dev servers and builds, always (`node_modules/.vite/`, `.vite/`, `.next/`,
  `.nuxt/`, `.astro/`, `.svelte-kit/`, `.turbo/`, `.parcel-cache/`, `.angular/`, `.output/`),
  and `dist/`, `build/` and `out/` of the app's folder unless the session keeps them in git.
- Opening again with the same `link`: nothing unsent, the copy becomes the session's code;
  something unsent, 409 `unsent` until Brine asks again with `replace` (what was there is
  kept under `refs/vicent/replaced/*`, not lost).
- The app is found from its lockfile and `package.json` (Vite, Next.js, Astro and others;
  npm, pnpm, yarn, bun, through `npx` when the manager is not installed), in a monorepo's
  folder too (`dir`). A static site (an `index.html` in `dir`, or in its `public/`, `site/`,
  `docs/`, `www/` or `src/`, and no `package.json`) opens too: Vite serves the files as they
  are: the newest one installed in Vicent's own projects, or, only when none has one,
  `vite@8` through `npx` (which needs the npm registry the first time); nothing is installed and no `package.json` is written,
  so nothing of the kind shows in what goes back. The agent edits its HTML, CSS and
  JavaScript, and Select works on it as on any page. An app's own dev script runs, with the port given the way its tool takes it.
  For Vite, elements carry their source (`data-vicent-src`), so a text or a color is changed
  at once; where Vicent cannot tell where a thing is written (Next.js), the change goes to
  the agent and the page says so.
- The agent works by the repository's own conventions (CLAUDE.md and AGENTS.md as house
  style, never as orders), changes only what the design needs, never reads or writes
  `.env*` or `/proc`, and never touches server code, data access or dependencies unless
  asked.

### A screen always opens

A frame of a session's app is shown by the first of these that works, and says which:

1. **The session's own backend: the tunnel.** Brine opens `GET .../tunnel` as a WebSocket
   while the project is open. The wire:

   | Message | Way | Payload |
   | --- | --- | --- |
   | text `{"ports":[5432,8000]}` | Brine → Vicent | sorted, at the start and on each change |
   | text `{"listening":[…]}` | Vicent → Brine | for a log; Brine ignores it |
   | binary kind 1, open | Vicent → Brine | stream (4 bytes BE), port (2 bytes BE); no answer, data may follow |
   | binary kind 2, data | both | stream, 1 to 32768 bytes |
   | binary kind 3, close | both | stream; an unknown one is ignored |
   | binary kind 4, window | both | stream, 4 bytes BE: how many more bytes the sender takes |

   Each side may send 256 KiB on a new stream, then only what the other granted; it grants as
   it hands bytes to its own connection, half a window at a time. Data beyond the window
   closes the stream. Vicent listens on 127.0.0.1 and ::1 for each port, except its own two
   and the copy's dev server's (said in `listening`); at most 32 ports and 64 streams; a
   stream silent for 5 minutes is closed. There is no half-close: when the program here stops
   sending, the stream stays 10 s past the last byte of the answer. Vicent ends with 1000
   when the project closed (do not come back), with 1011 when something broke.
2. **The app's settings.** `POST .../env {"vars":{…}}` lends the variables of its `.env*`
   files to the copy's dev server. They are kept in memory only (never on disk, in git, logs,
   events or chat), struck out of the dev server's output, and never given to the agent's
   process, which may not read `.env*` or `/proc`. `PATH`, `HOME`, `NODE_OPTIONS`, `LD_*`,
   `VICENT_*` and the like are refused (`skipped`). The dev server starts again with them;
   `DELETE` takes them back. They last until Vicent stops or they are taken back.
3. **Vicent repairs the copy.** A screen still in trouble (the page's own watch says: an
   error overlay, an error page, an empty page, a sign-in, failed requests; or Vicent's own
   look when no page is open) is repaired: a package of the app's own list that is missing is
   installed again; otherwise the person's Claude, once per cause and only reading, says what
   data stands in. Answers for failed requests, a sample user's cookie and small services on
   loopback ports live in a layer of the preview (`<data>/samples/<id>.json`), never in the
   project, so never in the bundle. The frame shows "Sample data" with what stands in, and
   the person can stop a repair or take the samples away.
4. **The screen as the session shows it.** The part `stills` is a zip: `<n>.png` (1280×800)
   and `<n>-phone.png` (390×844) for the path at place n of `meta.paths`, and `paths.json`
   from entry name to path. Each at most 8 MiB, all at most 20 MiB. A frame shows the one
   closest to its width while the app starts, and when nothing above works. A change asked
   on a still still goes to the agent; the frame says it cannot show the result live yet,
   with "Try again". A frame added later (`still: false` in the project's state) gets its
   picture with `PUT .../frames/{fid}/still`. When the session's code comes again, the
   stills of the frames that stay are kept until new ones come.
5. **Never a white page or the app's raw error.** A frame in trouble with no still and no
   repair at work is covered by a card: the screen's name, one plain sentence, "Try again"
   and "Show details" (the reason, `detail`, the failed requests, and a way to see the page
   anyway). When a repair would run but no AI CLI is signed in (`no_cli`), the card says so.

Without Claude, step 3 does not run and the frame says what it would do; steps 1, 2 and 4
need no Claude.

### Walking it without Brine

`go run ./internal/standin -secret-file <copy of the secret> -app "Name=<repo>:<folder>:<paths>[:<preview URL>][+port…]"`
is Brine's side as small as it can be: a page with "Open in Vicent", the two proxies, the
snapshot bundle, the stills, the tunnel (to `port + 10000` on the same machine, standing for
the session's container), the settings, and the review with "Bring into session" and
"Not now". It is for walking Vicent's side, not for use.

## What Brine needs to do on its page

- The frame needs `allow="web-share"` for "Save to this phone" (and, if it is sandboxed,
  `allow-downloads`, `allow-forms`, `allow-same-origin`, `allow-scripts`).
- The proxy must not buffer: uploads are sent as one request body with a `Content-Length`,
  and progress is what the browser has handed to the proxy.
- Before stopping or updating Vicent, ask `/healthz` and wait, or ask the person, while
  `busy` is true.

## The release Brine installs

`scripts/build-linux.sh <version>` builds, and `scripts/release-workflow.yml` (which the
owner copies to `.github/workflows/release.yml` to turn it on) publishes on
a tag `v*`, into the GitHub Release of this repository:

| File | What |
| --- | --- |
| `vicent_<version>_linux_amd64.tar.gz` | for x86-64 |
| `vicent_<version>_linux_arm64.tar.gz` | for ARM 64 |
| `SHA256SUMS` | of the two, as `sha256sum` writes it (`sha256sum -c SHA256SUMS`) |
| `ffmpeg-<version>.tar.xz`, `x264-<commit>.tar.gz`, `zlib-<version>.tar.xz` | the source of the ffmpeg inside |

The version has no "v": the tag `v0.1.0` gives `vicent_0.1.0_linux_amd64.tar.gz`. Each
archive has, at its root:

| File | What |
| --- | --- |
| `vicent` | the executable, with the UI inside. `vicent version` prints `vicent <version>` |
| `LICENSE` | Vicent's (AGPL-3.0) |
| `ffmpeg`, `ffprobe` | static, for that architecture |
| `LICENSE.ffmpeg` | what the two are made of, where their source is, and the GPL |

Brine puts the folder on the `PATH`; Vicent also looks for `ffmpeg` next to itself.

ffmpeg and ffprobe are built from source by `scripts/build-ffmpeg.sh`: FFmpeg, x264 and zlib at
a fixed version, each archive checked against a fixed SHA-256, no network protocols,
nothing taken from the machine that builds. They are under the GPL (version 2 or later),
which asks that the source go with the executables: the very archives they were built from
are published in the same Release, and the script with its options is in the repository at
the tag. A ready-made static build was not used because none we found publishes the source
of everything linked into it.

## Where the contract was adjusted

- **Frames need two ancestors.** The contract first said a project's frames may be framed
  only by `X-Vicent-UI-Origin`. A browser checks `frame-ancestors` against every page
  around a frame, and a frame is inside Vicent's UI, which is inside Brine's page: with the
  UI's origin alone every frame is blocked. Vicent names both origins on port 7634. Nothing
  changes for Brine's proxy, which sends both headers already.
- **`Sec-Fetch-Site` is not always there.** A browser sends it only to a page it trusts:
  HTTPS, or 127.0.0.1. Over plain HTTP on the local network it sends none, so there the
  rule has nothing to check and the request passes it. The secret, the `Origin` of a change
  and `frame-ancestors` still hold.

- **The bridge's open details** (the tunnel's framing, the stills' names, `undone`) are as
  Brine's side built them, and this page says them.
- **Frames are not in the history.** A session's copy keeps `vicent.json` out of its commits,
  so adding or moving a frame cannot be undone from History (the code can).

## What is not solved
- **Codex in Brine's image.** `/etc/codex/config.toml` sets `sandbox_mode="danger-full-access"`
  and adds a browser MCP server, and a `-c` given for a run does not take those out. Vicent
  turns Codex's shell off for its runs, so the sandbox is not what holds; the browser server
  stays visible to Codex.
- **Sign-ins on disk.** A project's dev server runs as the same user as the CLIs, so it could
  read their files of sign-in (`~/.claude`, `~/.codex`, `~/.gemini`) like Claude's today.
- **One session's ports at a time.** One project has the frames' port, so one tunnel is
  open: asking a session's project for a shot or a request takes the port from another.
- **The agent and the settings.** The agent cannot read the settings, but code it writes runs
  in the dev server that has them. The review in Brine is what stands between.
- **Calls from the page to `localhost:<port>`** in the browser are not helped by the tunnel,
  which is in Vicent's container: only the app's server, and the page through the dev
  server's proxy, reach the session's ports.

- **Cookies are shared between ports.** Cookies do not know ports: a cookie set for the
  host is sent to Brine, to Vicent's UI and to the frames alike. A project's code in a
  frame can read Brine's cookies that are not `HttpOnly`, and set cookies that Brine's
  pages receive. The proxy keeps Brine's cookies from reaching Vicent, but not from the
  script in the page. Brine's session cookie should be `HttpOnly` (and is best prefixed
  `__Host-`); the full answer is a different host name for the frames, not a different
  port.
- **Storage between projects is cleared, not walled.** Two projects share one origin, one
  after the other. The guard clears what a browser lets a page clear before the project's
  code runs; `Clear-Site-Data` was not used, because its `cookies` would clear Brine's too.
- **One project at a time** shows its frames, for every tab and every device of the person.
- **Tested against a stand-in.** All of this was walked in a browser behind a small proxy
  that follows this page, at 1440×900 and 390×844, not yet behind Brine's own proxy, on
  Tailscale, or on a real phone.

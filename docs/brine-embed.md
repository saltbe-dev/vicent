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
  the design export as before. On a phone that can share files, "Save to this phone" opens
  the share sheet, which is the way to the gallery.
- **No second frame.** Vicent's sidebar and logo go; its sections are one compact row on
  top of the content. On a phone nothing of Vicent's is at the bottom, where Brine's tabs
  are.
- **What is missing is said.** `GET /api/status` lists what Vicent lacks where it runs, and
  the UI shows it in a person's words with what to do: "Claude is not signed in, so the
  agent cannot make changes. Sign in to Claude in Brine, under Accounts." Without ffmpeg,
  Vicent works without video; without a browser, without image, PDF and slide exports.
  Whether Claude is signed in is told by whether its credentials file exists; the file is
  never read.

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

## What is not solved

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

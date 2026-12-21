# Vicent

Vicent is a design and media editor a person drives by talking and pointing. A Go daemon
(`cmd/vicent`, `internal/`) serves a React UI (`ui/`, built into `internal/web/ui`); the
desktop app (`desktop/`) is that UI in a window. The plan and the owner's decisions are in
[docs/plan.md](docs/plan.md).

## UX comes first

Vicent is made for the person using it, not for the person building it. This is a permanent
principle (docs/plan.md, "UX first"), and it decides between two ways of doing anything:
the one that is clearer and kinder to the person wins, even when it is more work.

### The UX bar

Every new screen, and every change to one, passes this before it is committed. Walk it in
the browser at 1440×900 and at 390×844, by mouse, by keyboard alone, and by touch, and look
at a screenshot of each state. [docs/ux-audit.md](docs/ux-audit.md) is the last full pass
and the list of what is still open.

1. **First look.** A person who has never seen it knows what it is for and what to do
   next. One main action per screen. Nothing on it that they do not need now.
2. **Every state.** Empty (says what goes here and has the button that adds the first
   one), loading (says what is loading), error, success. No dead ends.
3. **Words.** Short, plain, the person's own words: "Button · Create task", not
   `button.relative`. No jargon, paths or hashes unless discreet and useful. An error says
   what happened and what to do, next to what caused it.
4. **Direct when possible.** What can be done without the agent (a text, a color, a
   spacing) is done at once; the agent is for what needs thought.
5. **Keyboard.** Everything works without a pointer. Esc leaves, Enter sends, focus is
   always visible and goes back where it was. New keys go in the "?" list.
6. **Touch and small screens.** Everything to press is at least 44 px; fields are 16 px;
   panels become sheets in reach of the thumb; nothing is cut or scrolls sideways.
7. **Everyone.** AA contrast, names on icon buttons, dialogs that are dialogs
   (`components/Modal.tsx`, `lib/ask.ts`), changes announced, less motion when asked.
8. **Nothing lost.** Every change can be undone; the original file is never touched;
   anything destructive asks first, in words that say what stays.

## Rules

- Code, UI texts, docs and commit messages are in English.
- The original is sacred: user media is never overwritten. Every edit is a new version or
  non-destructive, and can be undone.
- Vicent reads and writes only in folders the person allowed.
- Secrets are never read, printed, logged or committed.
- Claude is reached only through the person's official CLI.
- Dependencies must be compatible with AGPL-3.0.
- Small commits, one subject each, with tests for new behaviour.

## Checks

```sh
go vet ./... && go test ./...          # some tests skip without ffmpeg, LibreOffice or Chrome
pnpm -C ui typecheck && pnpm -C ui test && pnpm -C ui build
(cd desktop && node --test)
```

The UI's shared pieces are in `ui/src/index.css` (`.btn`, `.input`, `.card`, `.field-box`,
the 44 px rules) and `ui/src/components` (`Modal`, `Dialogs`, `Logo`, `Markdown` for what
the agent writes, `Sending` for files sent with progress and Cancel, `Needs` for what is
missing where Vicent runs). Use them before writing new ones.

Vicent also runs inside Brine, in a frame of Brine's page:
[docs/brine-embed.md](docs/brine-embed.md) is the contract. A screen is walked there too
(`embed().embedded` in `ui/src/lib/embed.ts`): no paths shown, nothing at the bottom of a
phone. `scripts/build-linux.sh` makes the Linux release Brine installs.

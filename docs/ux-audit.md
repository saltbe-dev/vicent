# UX audit (2026-12-20)

Every screen and flow, walked in the browser at 1440×900 and at 390×844 (a phone), by
mouse, keyboard and touch-sized taps. For each: what confuses, what is extra, what is
missing; the empty, loading, error and success states; the words; the keys; and
accessibility (visible focus, AA contrast, screen readers, 44 px targets).

Worst first. **Fixed** means fixed in this round, with the commit's subject; **Later** means
still open. The bar every screen is held to is in [CLAUDE.md](../CLAUDE.md#the-ux-bar).

Not walked again this round: the photo editor and the video editor themselves (only their
lists and empty states). They were walked when built (phases 4 and 5) and get this same
pass before Phase 6 ships; see the last section.

## 1. Blocks a person

| # | Where | What was wrong | Status |
| - | ----- | -------------- | ------ |
| 1 | First open | An empty list and one button. Nothing said that a folder has to be allowed first, and allowing one meant typing its full path from memory. | **Fixed**: two steps on the home page; Vicent's own folder or a usual one in one click. |
| 2 | Select | Named things as code does (`button.relative`, `div.flex`); no way up or down the page; one element at a time; a drag covered its neighbours and did not show where it would land; every small change went through the agent. | **Fixed**: names a person would use, breadcrumb and arrows, Shift+click for several, a drag that makes room, and text, color and spacing changed directly. |
| 3 | Project on a phone | The header's six buttons squeezed the title to "Tod…" and ran off the screen; the canvas hid behind an unlabeled toggle, did not fit when shown, and had no zoom at all. | **Fixed**: tabs at the bottom (Design, Chat, History, Library), tools in a row of their own, zoom controls, pinch, fit on a new size. |
| 4 | Home on a phone | The sections scrolled sideways with "Allowed folders" cut off. | **Fixed**: a bar of five tabs under the thumb. |
| 5 | New frame, Export | Not dialogs: Escape did nothing, Tab went into the page behind, a screen reader heard nothing. | **Fixed**: one shared Modal. |
| 6 | Everywhere, by touch | Buttons were 28 to 34 px high; fields at 13 px made a phone zoom in on focus. | **Fixed**: 44 px and 16 px for fingers and narrow screens. |

## 2. Confuses or slows

| # | Where | What was wrong | Status |
| - | ----- | -------------- | ------ |
| 7 | Errors | "no such folder", lowercase, at the top of the page, far from the field. | **Fixed** on the home page and the two dialogs: beside the field, announced, saying what to do. **Later**: the same pass on Photos, Presets and Videos, whose errors still show at the top. |
| 8 | New project | The button toggled, so a second click hid the form; the fields had placeholders instead of labels; "Open an existing project" competed with the main path. | **Fixed**. |
| 9 | Chat, empty | Two example sentences in grey, nothing to press. | **Fixed**: three first requests that fill the field, and a way into Select. |
| 10 | Chat, working | "Working" said nothing about what or for how long; tool lines are raw (`Edit src/frames/home.tsx`). | Partly **fixed** (it says it can be stopped, and is announced). **Later**: say in plain words what the agent is doing ("Changing the Home screen") and how long it has been. |
| 11 | App did not start | A box with the raw error and nothing to do. | **Fixed**: what it means, the error, "Start again". |
| 12 | Presets, Photos, Videos, empty | The main button was for something that needs content (suggest, batch export). | **Fixed**: the main action adds the first file. |
| 13 | Keys | S, arrows, Esc, Ctrl+Z existed but were written nowhere; no keys for zoom. | **Fixed**: "?" lists them; +, - and 0. |
| 14 | Canvas | Nothing said a frame can be moved or zoomed to. | Partly **fixed** (click a frame's name to zoom to it; the hint says so). **Later**: move a frame and open its menu by keyboard. |
| 15 | History | Shows commit hashes and the chip "Outside Vicent" with no explanation; undoing an older step does not say what happens to the newer ones. | **Later**. |
| 16 | Library | Tokens carry their code names (`bg`, `on-primary`). | **Later**: a human name beside each ("Background", "Text on the main color"). |
| 17 | Allowed folders | The bin looked like "delete the folder". | **Fixed**: it says "Stop allowing (the folder and its files stay)". **Later**: ask first when projects live in it. |
| 18 | Desktop app | Choosing a folder still cannot use the system's folder window. | **Later**: needs a small bridge between the window and the page. |

## 3. Polish and reach

| # | Where | What was wrong | Status |
| - | ----- | -------------- | ------ |
| 19 | Motion | Nothing honoured "reduce motion". | **Fixed**, in the UI and in Select (neighbours step aside at once instead of sliding). |
| 20 | Screen readers | Icon buttons without names (Export and Undo on a phone, the canvas toggle); status changes not announced. | **Fixed** where found. **Later**: a full pass with a real screen reader; the canvas' frames are still only reachable by pointer. |
| 21 | Contrast | Text passes AA (`--t2` 7.9:1, `--t3` 5.4:1 on panels). The waiting step of the welcome was dimmed below it. | **Fixed**. |
| 22 | Brand | A letter "V" on a gradient; no icon in the tab or the dock. | **Fixed**: the cube (see [docs/brand](brand/README.md)); the final choice is the owner's. |
| 23 | Language | English only. | **Later** (decision for the owner: Portuguese next?). |
| 24 | Theme | Dark only. | **Later**. |

## Inside Brine

Vicent in a frame of Brine's page ([brine-embed.md](brine-embed.md)) was walked with the
same list at 1440×900 and 390×844, behind a stand-in for Brine's proxy: the first look with
no project, a project made with a name alone, the frames, a second project taking the
frames and the first one saying so, a video sent and exported and downloaded, photos sent
and exported as one .zip, a file of the wrong kind refused, and Vicent with Claude, its
sign-in and ffmpeg missing. Nothing scrolls sideways at 390, nothing of Vicent's is at the
bottom of the phone, and no path of the container shows.

Still open there: progress and Cancel were seen only with small files (the code is tested,
a slow connection was not tried); "Save to this phone" needs a real phone to see its share
sheet; the notice about what is missing stays on top of every section, also inside the
video editor on a phone, where it takes room.

## Before Phase 6

1. The photo editor and the video editor on a phone, with this same list: targets, sheets,
   errors beside what caused them, keys written down.
2. Touch on a real phone and tablet. This round used a narrow browser window with a mouse:
   taps and the layouts are checked; dragging an element in Select with a finger, pinch on
   the canvas, and the on-screen keyboard over the request field are not.
3. Items 10, 15 and 16: the three places where Vicent still speaks code to a person.

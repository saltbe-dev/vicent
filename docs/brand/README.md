# Vicent's logo

Three options, for the owner to choose from. Open `index.html` to see them
side by side at the sizes they have to survive (512, 64, 32 and 16 px), on
dark and on light, in color and in one color.

All three keep what makes the Saltbe family a family: the isometric cube with
three faces, a thin dark outline, clean corners, and (for the app icon) a dark
rounded square with a 22% corner. Vicent's tile is plum (`#3b1530` to
`#0e0509`) and its colors are the coral to pink of its interface (`#fb923c`,
`#f472b6`), with peach (`#ffd9bd`) for the top face.

| Option | The idea | Holds at 16 px | In one color |
| --- | --- | --- | --- |
| **A. Facet** (recommended) | The corner facing you is cut away. The cut is a V, and a cut is what every edit is. | Yes | Yes |
| B. Swatch | One face becomes three swatches, peach to pink. | The swatches blur | Loses the idea |
| C. Stroke | Saltbe's salt cube with one stroke of paint across it. | The stroke hides the cube | Reads, but busy |

**Recommended: A, Facet.** It is one simple shape that is still Vicent's own
at every size, it carries the initial without a letter, and it sits beside
Saltbe's and Brine's cubes as a sibling, not a copy. It is the one applied in
the app for now (browser tab, sidebar, sign-in page, desktop window); the
final choice is the owner's.

## Files, per option

- `icon.svg`: the app icon, the cube on its tile.
- `favicon.svg`: the browser tab, with a larger cube and heavier lines.
- `mark.svg`: the cube alone, for a page with its own background.
- `mono.svg`: one color; it takes the color of the text around it.
- `logo.svg`: the logotype, "saltbe vicent" beside the cube, as Saltbe writes
  its products. The words take the color of the text when the file is inline;
  `logo-on-dark.svg` has light words for use as an image.

The words are Inter (SIL Open Font License) as outlines, so no font is needed.

## Changing them

`node docs/brand/build.mjs` draws every file again from one cube. To apply
another option in the app: copy its `favicon.svg` to `ui/public/favicon.svg`,
copy its shapes into `ui/src/components/Logo.tsx`, and render its `icon.svg`
at 512 px to `desktop/icon.png` and at 180 px to `ui/public/icon.png`.

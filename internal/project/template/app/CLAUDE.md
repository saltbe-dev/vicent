# __NAME__ (a Vicent design project)

This project is designed in Vicent: every frame on Vicent's canvas is a page of this app,
running live. What you change in the code is what the person sees.

- `vicent.json` lists the frames (id, name, path, size, place on the canvas). Change it
  only through the Vicent tools (`add_frame`, `update_frame`, `remove_frame`).
  `screenshot_frames` shows how frames render, at their real size.
- `src/frames/<id>.tsx` is the page of frame `<id>` (shown at `/frames/<id>`).
- `src/components/` holds the shared components. A change asked for "every screen" or for
  a kind of element (all primary buttons) belongs in the component, not in each frame.
- `tokens.json` holds the design tokens (colors, radii, fonts, spacing…), in the Design
  Tokens format: groups of `{ "$value": … }`. Each token is a CSS variable named after its
  path (`color.primary` is `--color-primary`) and a Tailwind class (`bg-primary`,
  `text-muted`, `rounded-control`, `font-sans`). Use them, not raw values; a new color or
  size the design needs becomes a token. `src/tokens.css` is made from it: never edit it.
- React 19, Vite, Tailwind CSS 4. Do not add dependencies.

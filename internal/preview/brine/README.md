# Brine's preview selector

`pick.js` is Brine's Select (point at an element, drag one to move it), from
[saltbe-dev/brine](https://github.com/saltbe-dev/brine) `internal/preview/pick.js` at commit
`f54b5daf66cbcda63787e14fa39fb2f938460567`, unchanged. Same maintainer, same license
(AGPL-3.0).

It is here only until Brine publishes it as a shared package (`pkg/preview`, see
[docs/plan.md](../../../docs/plan.md), Decisions). Do not edit it here: change it in Brine,
then update this copy and the hash in `pick_test.go`.

Vicent needs nothing changed in it: the source location of an element comes from the
`data-vicent-src` attribute the project's Vite plugin adds, which reaches Vicent in the
element's opening HTML (`el.html`).

// Vicent's Select (internal/preview/pick.js) inside each frame talks to the
// UI with postMessage. Its messages come from the project's page, which the
// agent writes: they are read as untrusted, and the daemon checks them again.

export type PickWhere = "before" | "after" | "inside";

export interface PickedElement {
  tag: string;
  /** What a person would call it: "Button · Create task". */
  label?: string;
  text?: string;
  /** Its own words, whole, when it holds nothing else: they can be rewritten in place. */
  words?: string;
  html?: string;
  selector?: string;
  style?: Record<string, string>;
  [k: string]: unknown;
}

/** A place in a frame's page, in the page's own pixels. */
export interface PickRect {
  x: number;
  y: number;
  w: number;
  h: number;
}

export type PickMessage =
  | { kind: "ready" | "cancel" | "applied" | "exit" | "focus" }
  | { kind: "select"; els: PickedElement[]; path: string[]; kids: number; page: string; rect: PickRect }
  | { kind: "move"; el: PickedElement; target: PickedElement; where: PickWhere; page: string; rect: PickRect }
  | { kind: "rect"; rect: PickRect };

export type PickStep = "parent" | "child" | "prev" | "next";

export type PickCommand =
  | { cmd: "on" | "off" | "clear" | "undo" | "sent" | "first" | "leave" }
  | { cmd: "go"; to: PickStep | number }
  | { cmd: "more"; on: boolean }
  | { cmd: "drop"; index: number }
  | { cmd: "peek"; up: number | null };

export function pickCommand(c: PickCommand | PickCommand["cmd"]) {
  return { vicentPick: typeof c === "string" ? { cmd: c } : c };
}

const MAX_PICKED = 12;

function element(v: unknown): PickedElement | null {
  if (typeof v !== "object" || v === null || Array.isArray(v)) return null;
  const tag = (v as { tag?: unknown }).tag;
  if (typeof tag !== "string" || !/^[a-z][a-z0-9-]{0,40}$/.test(tag)) return null;
  return v as PickedElement;
}

function rect(v: unknown): PickRect | null {
  if (typeof v !== "object" || v === null) return null;
  const r = v as Record<string, unknown>;
  const n = (k: string) => (typeof r[k] === "number" && Number.isFinite(r[k]) ? (r[k] as number) : null);
  const [x, y, w, h] = [n("x"), n("y"), n("w"), n("h")];
  if (x === null || y === null || w === null || h === null || w < 0 || h < 0) return null;
  return { x, y, w, h };
}

const NOWHERE: PickRect = { x: 0, y: 0, w: 0, h: 0 };

/** Reads a selector message from a frame whose origin is previewOrigin. */
export function readPick(e: { origin: string; data: unknown }, previewOrigin: string | undefined): PickMessage | null {
  if (!previewOrigin || e.origin !== previewOrigin) return null;
  if (typeof e.data !== "object" || e.data === null) return null;
  const m = (e.data as { vicentPick?: unknown }).vicentPick;
  if (typeof m !== "object" || m === null) return null;
  const r = m as Record<string, unknown>;
  const page = typeof r.page === "string" ? r.page : "/";
  switch (r.kind) {
    case "ready":
    case "cancel":
    case "applied":
    case "exit":
    case "focus":
      return { kind: r.kind };
    case "rect": {
      const at = rect(r.rect);
      return at ? { kind: "rect", rect: at } : null;
    }
    case "select": {
      if (!Array.isArray(r.els) || r.els.length === 0 || r.els.length > MAX_PICKED) return null;
      const els = r.els.map(element);
      if (els.some((x) => !x)) return null;
      const path = Array.isArray(r.path) ? r.path.filter((p): p is string => typeof p === "string").slice(-12).map((p) => p.slice(0, 80)) : [];
      const kids = typeof r.kids === "number" && r.kids > 0 ? Math.floor(r.kids) : 0;
      return { kind: "select", els: els as PickedElement[], path, kids, page, rect: rect(r.rect) ?? NOWHERE };
    }
    case "move": {
      const el = element(r.el);
      const target = element(r.target);
      const where = r.where;
      if (!el || !target || (where !== "before" && where !== "after" && where !== "inside")) return null;
      return { kind: "move", el, target, where, page, rect: rect(r.rect) ?? NOWHERE };
    }
  }
  return null;
}

function short(s: string, n: number): string {
  return s.length > n ? s.slice(0, n - 1) + "…" : s;
}

/** What a person would call an element: the selector's name for it, else its tag and words. */
export function describe(el: PickedElement): string {
  const label = typeof el.label === "string" ? el.label.replace(/\s+/g, " ").trim() : "";
  if (label) return short(label, 60);
  const t = typeof el.text === "string" ? el.text.trim() : "";
  return t ? `${el.tag} “${short(t, 32)}”` : `<${el.tag}>`;
}

/** A name's two parts: "Button · Create task" is the kind "Button" and the words "Create task". */
export function nameParts(name: string): { kind: string; says: string } {
  const i = name.indexOf(" · ");
  return i < 0 ? { kind: name, says: "" } : { kind: name.slice(0, i), says: name.slice(i + 3) };
}

/** The element's source location, from the attribute Vicent's template adds. */
export function sourceOf(el: PickedElement): string | undefined {
  const html = typeof el.html === "string" ? el.html : "";
  return /data-vicent-src="([^"]+)"/.exec(html)?.[1];
}

/** A source location for reading: the file and the line, without the column. */
export function fileLine(src: string): string {
  return src.replace(/^(.*:\d+):\d+$/, "$1");
}

/** A path too long for its row: the top of it folds into one "…" step. */
export function foldPath(path: string[], keep = 4): { label: string; up: number; folded?: boolean }[] {
  const all = path.map((label, i) => ({ label, up: path.length - 1 - i }));
  if (all.length <= keep) return all;
  const tail = all.slice(all.length - (keep - 1));
  return [{ label: "…", up: tail[0].up + 1, folded: true }, ...tail];
}

/** The step along the hierarchy a key asks for. In a field with words in it
 * the arrows move the caret, so there it takes Alt. */
export function pickStep(key: string, alt: boolean, typing: boolean): PickStep | null {
  if (typing && !alt) return null;
  switch (key) {
    case "ArrowUp":
      return "parent";
    case "ArrowDown":
      return "child";
    case "ArrowLeft":
      return "prev";
    case "ArrowRight":
      return "next";
  }
  return null;
}

/** What goes to the daemon for a pick: the first element, then the others. */
export function pickBody(m: Extract<PickMessage, { kind: "select" | "move" }>) {
  if (m.kind === "move") return { kind: m.kind, el: m.el, target: m.target, where: m.where, page: m.page };
  return { kind: m.kind, el: m.els[0], more: m.els.slice(1), page: m.page };
}

export interface Box {
  x: number;
  y: number;
  width: number;
  height: number;
}

export interface Placed {
  x: number;
  y: number;
  side: "below" | "above" | "right" | "left" | "bottom" | "top";
}

/** Below this width the panel is a sheet across the canvas. */
export const SHEET = 560;

/** How far from the element the panel may sit beside its frame. */
const REACH = 380;

/**
 * Where the panel goes so that it is next to what was picked and covers as
 * little of the design as it can: beside the element's frame, level with
 * the element, when that is near; else under the element, above it or
 * beside it; on a narrow canvas a sheet at the bottom, or at the top when
 * the element is down there. All in the canvas' coordinates.
 */
export function placePanel(target: Box | null, area: { width: number; height: number }, panel: { width: number; height: number }, frame: Box | null = null, gap = 10, margin = 8): Placed {
  const maxX = Math.max(margin, area.width - panel.width - margin);
  const maxY = Math.max(margin, area.height - panel.height - margin);
  const clamp = (v: number, lo: number, hi: number) => Math.min(hi, Math.max(lo, v));
  // The part of the element that can be seen.
  let t: Box | null = null;
  if (target) {
    const x1 = Math.max(0, target.x);
    const y1 = Math.max(0, target.y);
    const x2 = Math.min(area.width, target.x + target.width);
    const y2 = Math.min(area.height, target.y + target.height);
    if (x2 > x1 && y2 > y1) t = { x: x1, y: y1, width: x2 - x1, height: y2 - y1 };
  }
  if (area.width < SHEET) {
    if (!t || t.y + t.height + gap <= maxY) return { x: margin, y: maxY, side: "bottom" };
    if (t.y - gap >= margin + panel.height) return { x: margin, y: margin, side: "top" };
    // It covers some either way: the side that covers less.
    const under = t.y + t.height - maxY;
    const over = margin + panel.height - t.y;
    return over < under ? { x: margin, y: margin, side: "top" } : { x: margin, y: maxY, side: "bottom" };
  }
  if (!t) return { x: clamp((area.width - panel.width) / 2, margin, maxX), y: maxY, side: "bottom" };
  const y = clamp(t.y, margin, maxY);
  if (frame) {
    // Beside the frame nothing of the design is covered.
    const right = frame.x + frame.width + gap;
    if (right <= maxX && right - (t.x + t.width) <= REACH) return { x: right, y, side: "right" };
    const left = frame.x - gap - panel.width;
    if (left >= margin && t.x - (left + panel.width) <= REACH) return { x: left, y, side: "left" };
  }
  const x = clamp(t.x, margin, maxX);
  if (t.y + t.height + gap + panel.height <= area.height - margin) return { x, y: t.y + t.height + gap, side: "below" };
  if (t.y - gap - panel.height >= margin) return { x, y: t.y - gap - panel.height, side: "above" };
  if (t.x + t.width + gap + panel.width <= area.width - margin) return { x: t.x + t.width + gap, y, side: "right" };
  if (t.x - gap - panel.width >= margin) return { x: t.x - gap - panel.width, y, side: "left" };
  return { x, y: maxY, side: "bottom" };
}

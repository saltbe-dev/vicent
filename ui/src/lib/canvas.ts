// The canvas' geometry: a world of frames, seen through a view that pans
// and zooms.

import type { Screen } from "./api";

export interface View {
  x: number;
  y: number;
  zoom: number;
}

export interface Rect {
  x: number;
  y: number;
  width: number;
  height: number;
}

export const MIN_ZOOM = 0.05;
export const MAX_ZOOM = 2;

export function clampZoom(z: number): number {
  return Math.min(MAX_ZOOM, Math.max(MIN_ZOOM, z));
}

/** Zooms by factor keeping the world point under (px, py) in place. */
export function zoomAt(v: View, factor: number, px: number, py: number): View {
  const zoom = clampZoom(v.zoom * factor);
  const k = zoom / v.zoom;
  return { zoom, x: px - (px - v.x) * k, y: py - (py - v.y) * k };
}

/**
 * The view that shows every rect (and their labels) inside area, the part
 * of the canvas that can be seen (in canvas coordinates).
 */
export function fit(rects: Rect[], area: Rect, pad = 48, label = 28): View {
  if (!rects.length || area.width <= 0 || area.height <= 0) return { x: area.x + pad, y: area.y + pad, zoom: 0.5 };
  const minX = Math.min(...rects.map((r) => r.x));
  const minY = Math.min(...rects.map((r) => r.y)) - label;
  const maxX = Math.max(...rects.map((r) => r.x + r.width));
  const maxY = Math.max(...rects.map((r) => r.y + r.height));
  const w = maxX - minX;
  const h = maxY - minY;
  const zoom = clampZoom(Math.min((area.width - 2 * pad) / w, (area.height - 2 * pad) / h, 1));
  return {
    zoom,
    x: area.x + (area.width - w * zoom) / 2 - minX * zoom,
    y: area.y + (area.height - h * zoom) / 2 - minY * zoom,
  };
}

export interface Point {
  x: number;
  y: number;
}

/** Two fingers that were at `from` and are now at `to`: the view zooms by
 * how far they spread and moves with the point between them. */
export function pinch(v: View, from: [Point, Point], to: [Point, Point]): View {
  const dist = (a: Point, b: Point) => Math.hypot(a.x - b.x, a.y - b.y);
  const mid = (a: Point, b: Point) => ({ x: (a.x + b.x) / 2, y: (a.y + b.y) / 2 });
  const d0 = dist(from[0], from[1]);
  const m0 = mid(from[0], from[1]);
  const m1 = mid(to[0], to[1]);
  const z = zoomAt(v, d0 > 0 ? dist(to[0], to[1]) / d0 : 1, m0.x, m0.y);
  return { zoom: z.zoom, x: z.x + m1.x - m0.x, y: z.y + m1.y - m0.y };
}

/** The room left around the frames when they are fitted: less on a phone. */
export function fitPad(area: Rect): number {
  return area.width < 560 ? 16 : 48;
}

/** Zooms by factor around the middle of area. */
export function zoomIn(v: View, factor: number, area: Rect): View {
  return zoomAt(v, factor, area.x + area.width / 2, area.y + area.height / 2);
}

/**
 * The part of box that panels docked on its left or right side leave
 * uncovered, in box coordinates. Rects are in page coordinates.
 */
export function openArea(box: Rect, covers: Rect[]): Rect {
  let left = box.x;
  let right = box.x + box.width;
  for (const c of covers) {
    if (c.width <= 0 || c.height <= 0) continue;
    // Only panels that cover most of the box's height.
    const overlapY = Math.min(c.y + c.height, box.y + box.height) - Math.max(c.y, box.y);
    if (overlapY < box.height / 2) continue;
    if (c.x < right && c.x + c.width >= right) right = Math.max(left, c.x);
    else if (c.x <= left && c.x + c.width > left) left = Math.min(right, c.x + c.width);
  }
  return { x: left - box.x, y: 0, width: right - left, height: box.height };
}

/** Whether a world rect is entirely inside area. */
export function inside(r: Rect, v: View, area: Rect): boolean {
  const x = r.x * v.zoom + v.x;
  const y = r.y * v.zoom + v.y;
  return x >= area.x && y >= area.y && x + r.width * v.zoom <= area.x + area.width && y + r.height * v.zoom <= area.y + area.height;
}

/** Whether a world rect can be seen in the viewport. */
export function visible(r: Rect, v: View, vw: number, vh: number, margin = 200): boolean {
  const x = r.x * v.zoom + v.x;
  const y = r.y * v.zoom + v.y;
  return x + r.width * v.zoom > -margin && y + r.height * v.zoom > -margin && x < vw + margin && y < vh + margin;
}

/**
 * Whether a frame's size ("390×844") fits next to its name over the frame,
 * which is `width` wide on the screen with letters of `font` px. The name
 * comes first: the size is what goes when there is no room for both.
 */
export function showsSize(name: string, size: string, width: number, font: number): boolean {
  const letter = font * 0.6;
  const menu = font * 2.4;
  return name.length * letter + size.length * letter + menu + font <= width;
}

/** What went wrong, in one plain sentence. */
export function troubleWords(sc: Pick<Screen, "trouble" | "reason">): string {
  switch (sc.trouble) {
    case "build":
      return sc.reason.startsWith("The app did not start") ? "The app did not start here." : "The app has an error, so this screen cannot be shown.";
    case "page":
      return "The app answered this screen with an error page.";
    case "blank":
      return "This screen came up empty here.";
    case "sign-in":
      return "The app asks to sign in before it shows this screen.";
    default:
      return "This screen could not get the data it shows.";
  }
}

/** A frame's name from a page's address: "/" is "Home", "/conta" is "Conta", "/my-orders/2" is "My orders 2". */
export function pageName(path: string): string {
  const words = path.split(/[?#]/)[0].split("/").filter(Boolean).join(" ").replace(/[-_]+/g, " ").trim();
  return words ? words[0].toUpperCase() + words.slice(1) : "Home";
}

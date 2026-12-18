// The canvas' geometry: a world of frames, seen through a view that pans
// and zooms.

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

/** The view that shows every rect (and their labels) inside the viewport. */
export function fit(rects: Rect[], vw: number, vh: number, pad = 48, label = 28): View {
  if (!rects.length || vw <= 0 || vh <= 0) return { x: pad, y: pad, zoom: 0.5 };
  const minX = Math.min(...rects.map((r) => r.x));
  const minY = Math.min(...rects.map((r) => r.y)) - label;
  const maxX = Math.max(...rects.map((r) => r.x + r.width));
  const maxY = Math.max(...rects.map((r) => r.y + r.height));
  const w = maxX - minX;
  const h = maxY - minY;
  const zoom = clampZoom(Math.min((vw - 2 * pad) / w, (vh - 2 * pad) / h, 1));
  return { zoom, x: (vw - w * zoom) / 2 - minX * zoom, y: (vh - h * zoom) / 2 - minY * zoom };
}

/** Whether a world rect can be seen in the viewport. */
export function visible(r: Rect, v: View, vw: number, vh: number, margin = 200): boolean {
  const x = r.x * v.zoom + v.x;
  const y = r.y * v.zoom + v.y;
  return x + r.width * v.zoom > -margin && y + r.height * v.zoom > -margin && x < vw + margin && y < vh + margin;
}

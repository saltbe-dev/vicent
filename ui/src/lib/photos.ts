// Editing photos (internal/presets/edit.go, internal/api/edit.go): a recipe
// per photo (a preset at some strength, then adjustments), its history to
// undo along, versions saved by name, and batches that write new files.
import { ApiError } from "./api";

export interface Adjust {
  exposure?: number;
  contrast?: number;
  highlights?: number;
  shadows?: number;
  whites?: number;
  blacks?: number;
  temp?: number;
  tint?: number;
  vibrance?: number;
  saturation?: number;
  clarity?: number;
  texture?: number;
  dehaze?: number;
  vignette?: number;
  grain?: number;
}

export type AdjustKey = keyof Adjust;

export interface Recipe {
  preset?: string;
  amount: number;
  adjust: Adjust;
}

export interface State {
  recipe: Recipe;
  label: string;
  at: string;
}

export interface Version {
  id: string;
  name: string;
  recipe: Recipe;
  created: string;
}

export interface EditView {
  states: State[];
  pos: number;
  versions: Version[];
  recipe: Recipe;
  presetName?: string;
  missing?: boolean;
}

export interface Written {
  path: string;
  sha256: string;
}

export interface Batch {
  id: string;
  label: string;
  out: string;
  started: string;
  finished?: string;
  running: boolean;
  total: number;
  done: number;
  files: Written[];
  failed: { file: string; reason: string }[];
  stopped?: boolean;
  made?: boolean;
  undone?: string;
  kept?: string[];
}

export interface BatchRequest {
  photos?: string[];
  folder?: string;
  recipe?: Recipe | null;
  out: string;
  edge: number;
  quality: number;
}

export interface Slider {
  key: AdjustKey;
  name: string;
  min: number;
  max: number;
  step: number;
}

/** The adjustments, in groups, as the editor shows them. */
export const GROUPS: { name: string; sliders: Slider[] }[] = [
  {
    name: "Light",
    sliders: [
      { key: "exposure", name: "Exposure", min: -5, max: 5, step: 0.05 },
      { key: "contrast", name: "Contrast", min: -100, max: 100, step: 1 },
      { key: "highlights", name: "Highlights", min: -100, max: 100, step: 1 },
      { key: "shadows", name: "Shadows", min: -100, max: 100, step: 1 },
      { key: "whites", name: "Whites", min: -100, max: 100, step: 1 },
      { key: "blacks", name: "Blacks", min: -100, max: 100, step: 1 },
    ],
  },
  {
    name: "Color",
    sliders: [
      { key: "temp", name: "Temperature", min: -100, max: 100, step: 1 },
      { key: "tint", name: "Tint", min: -100, max: 100, step: 1 },
      { key: "vibrance", name: "Vibrance", min: -100, max: 100, step: 1 },
      { key: "saturation", name: "Saturation", min: -100, max: 100, step: 1 },
    ],
  },
  {
    name: "Effects",
    sliders: [
      { key: "clarity", name: "Clarity", min: -100, max: 100, step: 1 },
      { key: "texture", name: "Texture", min: -100, max: 100, step: 1 },
      { key: "dehaze", name: "Dehaze", min: -100, max: 100, step: 1 },
      { key: "vignette", name: "Vignette", min: -100, max: 100, step: 1 },
      { key: "grain", name: "Grain", min: 0, max: 100, step: 1 },
    ],
  },
];

export const PLAIN: Recipe = { amount: 100, adjust: {} };

/** A recipe in one form: no zero adjustments, no preset key when none, so
 * two recipes that do the same compare (and cache) the same. */
export function normal(r: Recipe): Recipe {
  const adjust: Adjust = {};
  for (const g of GROUPS)
    for (const s of g.sliders) {
      const v = r.adjust?.[s.key];
      if (v) adjust[s.key] = v;
    }
  return r.preset ? { preset: r.preset, amount: r.amount, adjust } : { amount: 100, adjust };
}

export function sameRecipe(a: Recipe, b: Recipe): boolean {
  return JSON.stringify(normal(a)) === JSON.stringify(normal(b));
}

export function withAdjust(r: Recipe, key: AdjustKey, v: number): Recipe {
  return normal({ ...r, adjust: { ...r.adjust, [key]: v } });
}

/** A slider's value as it reads: signed, exposure with two decimals. */
export function formatValue(key: AdjustKey, v: number | undefined): string {
  const n = v ?? 0;
  if (n === 0) return "0";
  const s = key === "exposure" ? n.toFixed(2) : String(Math.round(n));
  return n > 0 ? `+${s}` : s;
}

/** How many adjustments a recipe makes, for a short summary. */
export function adjustCount(r: Recipe): number {
  return Object.values(normal(r).adjust).length;
}

/** A preview of a photo with a recipe not saved yet. The same recipe is the
 * same address, so the browser reuses what it has (undo is instant). */
export function renderURL(photo: string, r: Recipe, edge: number): string {
  return `/api/image/photos/${encodeURIComponent(photo)}/render?edge=${edge}&r=${encodeURIComponent(JSON.stringify(normal(r)))}`;
}

export function exportURL(photo: string, version?: string): string {
  const v = version ? `?version=${encodeURIComponent(version)}` : "";
  return `/api/image/photos/${encodeURIComponent(photo)}/export${v}`;
}

/** Where a batch writes when the person has not said: a "Vicent" folder
 * next to the photos, or in the first allowed folder. */
export function defaultOut(folder: string, allowed: string[]): string {
  const f = folder.trim().replace(/[/\\]+$/, "");
  if (f) return `${f}/Vicent`;
  return allowed[0] ? `${allowed[0].replace(/[/\\]+$/, "")}/Vicent export` : "";
}

/** Whether an undo or redo is there. */
export function canUndo(v: EditView | null): boolean {
  return !!v && v.pos > 0;
}
export function canRedo(v: EditView | null): boolean {
  return !!v && v.pos < v.states.length - 1;
}

/** Ctrl/⌘+Z is undo; with Shift, or Ctrl+Y, redo. */
export function undoKey(e: { key: string; metaKey: boolean; ctrlKey: boolean; shiftKey: boolean }): "undo" | "redo" | null {
  if (!(e.metaKey || e.ctrlKey)) return null;
  const k = e.key.toLowerCase();
  if (k === "z") return e.shiftKey ? "redo" : "undo";
  if (k === "y" && !e.metaKey) return "redo";
  return null;
}

/** A batch as the server sent it, its lists always there. */
export function batchOf(b: Batch): Batch {
  return { ...b, files: b.files ?? [], failed: b.failed ?? [], kept: b.kept ?? [] };
}

export function batchProgress(b: Batch): string {
  if (b.undone) return `Taken back${b.kept?.length ? ` (${b.kept.length} kept: changed since)` : ""}`;
  if (b.running) return `${b.done} of ${b.total}`;
  const n = b.files.length;
  const made = n === 1 ? "1 photo written" : `${n} photos written`;
  const failed = b.failed.length ? `, ${b.failed.length} failed` : "";
  return (b.stopped ? `Stopped: ${made}` : made) + failed;
}

async function call<T>(method: string, path: string, body?: unknown): Promise<T> {
  const res = await fetch(path, {
    method,
    credentials: "same-origin",
    headers: body === undefined ? undefined : { "Content-Type": "application/json" },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  const text = await res.text();
  let data: unknown;
  try {
    data = text ? JSON.parse(text) : undefined;
  } catch {
    /* not JSON */
  }
  if (!res.ok) throw new ApiError((data as { error?: string } | undefined)?.error ?? `${res.status} ${res.statusText}`, res.status);
  return data as T;
}

const base = (id: string) => `/api/image/photos/${encodeURIComponent(id)}`;

export const photosApi = {
  rename: (id: string, name: string) => call<unknown>("PATCH", base(id), { name }),
  edit: (id: string) => call<EditView>("GET", `${base(id)}/edit`),
  setEdit: (id: string, recipe: Recipe) => call<EditView>("PUT", `${base(id)}/edit`, { recipe: normal(recipe) }),
  goto: (id: string, pos: number) => call<EditView>("POST", `${base(id)}/edit/goto`, { pos }),
  saveVersion: (id: string, name: string) => call<EditView>("POST", `${base(id)}/versions`, { name }),
  useVersion: (id: string, vid: string) => call<EditView>("POST", `${base(id)}/versions/${vid}/use`),
  renameVersion: (id: string, vid: string, name: string) => call<EditView>("PATCH", `${base(id)}/versions/${vid}`, { name }),
  removeVersion: (id: string, vid: string) => call<EditView>("DELETE", `${base(id)}/versions/${vid}`),
  apply: (photos: string[], recipe: Recipe) => call<{ applied: number }>("POST", "/api/image/apply", { photos, recipe: normal(recipe) }),
  folder: (path: string) => call<{ path: string; files: string[] }>("GET", `/api/image/folder?path=${encodeURIComponent(path)}`),
  batches: () => call<{ batches: Batch[] }>("GET", "/api/image/batches").then((r) => ({ batches: (r.batches ?? []).map(batchOf) })),
  startBatch: (b: BatchRequest) => call<Batch>("POST", "/api/image/batches", b),
  stopBatch: (id: string) => call<{ ok: boolean }>("DELETE", `/api/image/batches/${id}`),
  undoBatch: (id: string) => call<{ removed: number; kept: string[] }>("POST", `/api/image/batches/${id}/undo`),
};

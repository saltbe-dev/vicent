// The photo preset library (internal/presets, /api/image).
import { ApiError } from "./api";

export type PresetKind = "lightroom" | "lut" | "action";

export interface Action {
  Name: string;
  Steps: string[];
}

export interface Preset {
  id: string;
  name: string;
  kind: PresetKind;
  group?: string;
  file: string;
  hash: string;
  added: string;
  description?: string;
  tags: string[];
  auto: string[];
  described?: string;
  settings: string[];
  unsupported?: string[];
  actions?: Action[];
  partial?: boolean;
  preview: boolean;
  matched?: string[];
}

export interface Photo {
  id: string;
  name: string;
  width: number;
  height: number;
  added: string;
}

export interface Skipped {
  file: string;
  reason: string;
}

export interface DescribeStatus {
  running: boolean;
  done: number;
  total: number;
  error?: string;
}

export interface Suggestion {
  photo: string;
  picks: { id: string; why: string }[];
}

export const SAMPLE = "sample";

/** Files the library imports. */
export const ACCEPT = [".xmp", ".lrtemplate", ".cube", ".atn", ".zip"];

export function accepted(name: string): boolean {
  const n = name.toLowerCase();
  return ACCEPT.some((e) => n.endsWith(e));
}

export function kindLabel(k: PresetKind): string {
  return k === "lightroom" ? "Lightroom" : k === "lut" ? "LUT" : "Photoshop action";
}

/** The AI's (or the person's) tags first, then the measured ones it lacks. */
export function allTags(p: Pick<Preset, "tags" | "auto">): { tag: string; auto: boolean }[] {
  const seen = new Set<string>();
  const out: { tag: string; auto: boolean }[] = [];
  for (const t of p.tags ?? []) if (!seen.has(t)) (seen.add(t), out.push({ tag: t, auto: false }));
  for (const t of p.auto ?? []) if (!seen.has(t)) (seen.add(t), out.push({ tag: t, auto: true }));
  return out;
}

/** A preset's picture on a photo. The hash changes the address when the
 * preset's file does, so the browser never shows an old one. */
export function previewURL(p: Pick<Preset, "id" | "hash">, photo: string, edge: number): string {
  return `/api/image/presets/${p.id}/preview?photo=${encodeURIComponent(photo)}&edge=${edge}&v=${p.hash.slice(0, 8)}`;
}

export function photoURL(photo: string, edge: number): string {
  return `/api/image/photos/${encodeURIComponent(photo)}/image?edge=${edge}`;
}

export function downloadURL(photo: string, preset: string): string {
  return `/api/image/photos/${encodeURIComponent(photo)}/download?preset=${encodeURIComponent(preset)}`;
}

/** Tags typed as text: commas between them. */
export function parseTags(text: string): string[] {
  return text
    .split(",")
    .map((t) => t.trim().toLowerCase())
    .filter((t, i, a) => t && a.indexOf(t) === i);
}

async function call<T>(method: string, path: string, body?: unknown, raw?: Blob): Promise<T> {
  const res = await fetch(path, {
    method,
    credentials: "same-origin",
    headers: raw ? { "Content-Type": "application/octet-stream" } : body === undefined ? undefined : { "Content-Type": "application/json" },
    body: raw ?? (body === undefined ? undefined : JSON.stringify(body)),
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

export const presetsApi = {
  list: (q = "") => call<{ presets: Preset[]; terms: string[]; sample: string }>("GET", `/api/image/presets?q=${encodeURIComponent(q)}`),
  import: (file: File) => call<{ added: Preset[]; skipped: Skipped[] }>("POST", `/api/image/presets?name=${encodeURIComponent(file.name)}`, undefined, file),
  edit: (id: string, e: { name?: string; description?: string; tags?: string[] }) => call<Preset>("PATCH", `/api/image/presets/${id}`, e),
  remove: (id: string) => call<{ ok: boolean }>("DELETE", `/api/image/presets/${id}`),
  describeStatus: () => call<DescribeStatus>("GET", "/api/image/describe"),
  describe: (ids?: string[]) => call<DescribeStatus>("POST", "/api/image/describe", { ids: ids ?? [] }),
  stopDescribe: () => call<{ ok: boolean }>("DELETE", "/api/image/describe"),
  photos: () => call<{ photos: Photo[]; sample: string }>("GET", "/api/image/photos"),
  addPhoto: (file: File) => call<Photo>("POST", `/api/image/photos?name=${encodeURIComponent(file.name)}`, undefined, file),
  removePhoto: (id: string) => call<{ ok: boolean }>("DELETE", `/api/image/photos/${encodeURIComponent(id)}`),
  setSample: (photo: string) => call<{ sample: string }>("PUT", "/api/image/sample", { photo }),
  suggest: (photo: string, note: string, files?: { id: string }[]) => call<Suggestion>("POST", "/api/image/suggest", { photo, note, files }),
};

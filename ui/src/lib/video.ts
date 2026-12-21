// Editing videos (internal/video, internal/api/video.go): an edit decision
// list over the original (cuts, captions, a look, a frame), previewed live
// on a proxy: cuts are skipped by seeking, the look is a 3D LUT in WebGL,
// captions are an HTML layer. Nothing is rendered until the export.
import { ApiError, type Message, type RunInfo } from "./api";
import { normal, type Recipe } from "./photos";

export interface Info {
  duration: number;
  width: number;
  height: number;
  fps: number;
  codec: string;
  audio: boolean;
}

export interface Video {
  id: string;
  name: string;
  path: string;
  info: Info;
  added: string;
  state: "preparing" | "ready" | "failed";
  progress: number;
  error?: string;
  strip: { count: number; w: number; h: number };
  proxyW: number;
  proxyH: number;
}

export interface Range {
  start: number;
  end: number;
}

export interface Caption extends Range {
  id: string;
  text: string;
  /** Where it shows: the bottom when left out. */
  position?: "top" | "middle";
  /** "title": larger letters. A caption when left out. */
  style?: "title";
}

export type Aspect = "" | "16:9" | "9:16" | "1:1" | "4:5";

export interface Frame {
  aspect?: Aspect;
  x: number;
  y: number;
}

export interface Edit {
  cuts: Range[];
  captions: Caption[];
  look: Recipe;
  frame: Frame;
}

export interface EditView {
  states: { edit: Edit; label: string; at: string }[];
  pos: number;
  edit: Edit;
  presetName?: string;
  length: number;
}

export interface VideoExport {
  id: string;
  video: string;
  name: string;
  out: string;
  short: number;
  started: string;
  finished?: string;
  running: boolean;
  progress: number;
  error?: string;
  stopped?: boolean;
  file?: { path: string; sha256: string };
  undone?: string;
  kept?: boolean;
}

export interface Status {
  ffmpeg: boolean;
  version?: string;
  encoder?: string;
  hint?: string;
  exts: string[];
  sizes: number[];
}

export interface Browse {
  path: string;
  parent?: string;
  dirs: { name: string; path: string }[];
  files: { name: string; path: string; size: number }[];
}

export const ASPECTS: { id: Aspect; name: string; hint: string }[] = [
  { id: "", name: "Original", hint: "The video's own shape" },
  { id: "16:9", name: "16:9", hint: "Wide: YouTube, screens" },
  { id: "9:16", name: "9:16", hint: "Tall: stories, reels, shorts" },
  { id: "1:1", name: "1:1", hint: "Square" },
  { id: "4:5", name: "4:5", hint: "Portrait post" },
];

const RATIOS: Record<string, [number, number]> = { "16:9": [16, 9], "9:16": [9, 16], "1:1": [1, 1], "4:5": [4, 5] };

/** A time as the timeline shows it: 1:05.3 (as internal/video's Clock). */
export function clock(t: number): string {
  t = Math.max(0, t);
  const m = Math.floor(t / 60);
  const s = (t - m * 60).toFixed(1).padStart(4, "0");
  if (m >= 60) return `${Math.floor(m / 60)}:${String(m % 60).padStart(2, "0")}:${s}`;
  return `${m}:${s}`;
}

/** The stretches that stay. */
export function kept(cuts: Range[], dur: number): Range[] {
  const out: Range[] = [];
  let at = 0;
  for (const c of cuts) {
    if (c.start - at >= 0.001) out.push({ start: at, end: c.start });
    at = Math.max(at, c.end);
  }
  if (dur - at >= 0.001) out.push({ start: at, end: dur });
  return out;
}

/** Where t of the original lands in the edited video. */
export function outTime(cuts: Range[], t: number): number {
  let out = t;
  for (const c of cuts) {
    if (t >= c.end) out -= c.end - c.start;
    else if (t >= c.start) return out - (t - c.start);
  }
  return out;
}

/** The edited video's length. */
export function editedLength(cuts: Range[], dur: number): number {
  return cuts.reduce((d, c) => d - (c.end - c.start), dur);
}

/** Where playback at t goes instead, when t is in a cut: the cut's end
 * (null when t plays). A cut reaching the end stops playback (dur). */
export function skipTo(cuts: Range[], t: number): number | null {
  for (const c of cuts) {
    if (t >= c.start - 0.015 && t < c.end - 0.01) return c.end;
  }
  return null;
}

/** The caption on screen at t of the original: the latest to start. */
export function captionAt(e: Edit, t: number): Caption | null {
  if (skipTo(e.cuts, t) !== null) return null;
  let shown: Caption | null = null;
  for (const c of e.captions) if (c.start <= t && t < c.end && (!shown || c.start >= shown.start)) shown = c;
  return shown;
}

/** The edit with a stretch cut (the server merges and sorts). */
export function withCut(e: Edit, r: Range): Edit {
  return { ...e, cuts: [...e.cuts, { start: Math.min(r.start, r.end), end: Math.max(r.start, r.end) }] };
}

/** The edit with a stretch put back. */
export function withRestored(e: Edit, r: Range): Edit {
  const cuts: Range[] = [];
  for (const c of e.cuts) {
    if (c.end <= r.start || c.start >= r.end) cuts.push(c);
    else {
      if (c.start < r.start) cuts.push({ start: c.start, end: r.start });
      if (c.end > r.end) cuts.push({ start: r.end, end: c.end });
    }
  }
  return { ...e, cuts };
}

/** The cut at t, if any. */
export function cutAt(cuts: Range[], t: number): Range | null {
  return cuts.find((c) => t >= c.start && t < c.end) ?? null;
}

/** The part of the picture a frame keeps, as fractions (as CropRect). */
export function cropBox(w: number, h: number, f: Frame): { x: number; y: number; w: number; h: number } {
  const r = f.aspect ? RATIOS[f.aspect] : undefined;
  if (!r) return { x: 0, y: 0, w: 1, h: 1 };
  const ratio = r[0] / r[1];
  let cw = w;
  let ch = h;
  if (w / h > ratio) cw = h * ratio;
  else ch = w / ratio;
  const fw = cw / w;
  const fh = ch / h;
  const place = (c: number, size: number) => Math.max(0, Math.min(1 - size, c - size / 2));
  return { x: place(f.x, fw), y: place(f.y, fh), w: fw, h: fh };
}

// The captions' look: the same numbers as internal/video/captions.go, so
// the preview is the export.
export const CAPTION = { size: 0.052, title: 0.095, bottom: 0.08, width: 0.86, line: 1.25, padX: 0.45, padY: 0.22, radius: 0.28, alpha: 0.62, lines: 3 };

/** The caption layer's style for a picture shown at w×h pixels: the box
 * (`text`) and where it sits in the picture (`place`). */
export function captionStyle(w: number, h: number, c?: Pick<Caption, "position" | "style">) {
  const size = Math.min(w, h) * (c?.style === "title" ? CAPTION.title : CAPTION.size);
  const edge = h * CAPTION.bottom;
  const place = c?.position === "top" ? { alignItems: "flex-start", paddingTop: edge } : c?.position === "middle" ? { alignItems: "center" } : { alignItems: "flex-end", paddingBottom: edge };
  return {
    fontSize: size,
    lineHeight: CAPTION.line,
    padding: `${size * CAPTION.padY}px ${size * CAPTION.padX}px`,
    borderRadius: size * CAPTION.radius,
    maxWidth: w * CAPTION.width + 2 * size * CAPTION.padX,
    bottom: edge,
    background: `rgba(0,0,0,${CAPTION.alpha})`,
    place,
  };
}

/** The same caption somewhere else or in another style; the usual ones (bottom, caption) are left out. */
export function restyled(c: Caption, to: { position?: "top" | "middle" | "bottom"; style?: "title" | "caption" }): Caption {
  const out: Caption = { ...c };
  if (to.position) {
    if (to.position === "bottom") delete out.position;
    else out.position = to.position;
  }
  if (to.style) {
    if (to.style === "caption") delete out.style;
    else out.style = to.style;
  }
  return out;
}

export function sameEdit(a: Edit, b: Edit): boolean {
  return JSON.stringify({ ...a, look: normal(a.look) }) === JSON.stringify({ ...b, look: normal(b.look) });
}

/** The edit as sent: the look in its one form. */
export function sendable(e: Edit): Edit {
  return { ...e, look: normal(e.look) };
}

/** Whether a look changes anything. */
export function hasLook(r: Recipe): boolean {
  const n = normal(r);
  return !!n.preset || Object.keys(n.adjust).length > 0;
}

export function lutURL(r: Recipe): string {
  return `/api/video/lut?r=${encodeURIComponent(JSON.stringify(normal(r)))}`;
}

export function exportLabel(x: VideoExport): string {
  if (x.undone) return x.kept ? "Kept: changed since" : "Taken back";
  if (x.running) return `${Math.round(x.progress * 100)}%`;
  if (x.error) return "Failed";
  if (x.stopped) return "Stopped";
  return "Done";
}

/** From a measurement of this machine (never a guess): "notice" is set only when exporting it here is slow. */
export interface Estimate {
  measuring?: boolean;
  seconds?: number;
  words?: string;
  heavy?: boolean;
  notice?: string;
  smaller?: { short: number; seconds: number; words: string }[];
  disk?: string;
}

export const SIZES: { short: number; name: string }[] = [
  { short: 0, name: "Original size" },
  { short: 2160, name: "4K (2160p)" },
  { short: 1080, name: "1080p" },
  { short: 720, name: "720p" },
];

/** Where an export goes when the person has not said: "Vicent" next to
 * the video. */
export function defaultExportDir(path: string): string {
  const i = Math.max(path.lastIndexOf("/"), path.lastIndexOf("\\"));
  return i > 0 ? `${path.slice(0, i)}/Vicent` : "";
}

/** The sound levels as heights 0 to 1, a value per column of a timeline
 * `cols` wide (the loudest in each). */
export function waveform(levels: Uint8Array, cols: number): Float32Array {
  const out = new Float32Array(Math.max(0, cols));
  if (!levels.length || cols <= 0) return out;
  const per = levels.length / cols;
  for (let i = 0; i < cols; i++) {
    let m = 0;
    const a = Math.floor(i * per);
    const b = Math.max(a + 1, Math.floor((i + 1) * per));
    for (let j = a; j < b && j < levels.length; j++) m = Math.max(m, levels[j]);
    // A byte is -96 to 0 dBFS; show -60 to 0.
    const db = -96 + (m / 255) * 96;
    out[i] = Math.max(0, Math.min(1, (db + 60) / 60));
  }
  return out;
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

const base = (id: string) => `/api/video/videos/${encodeURIComponent(id)}`;

export const videoApi = {
  rename: (id: string, name: string) => call<unknown>("PATCH", base(id), { name }),
  status: () => call<Status>("GET", "/api/video/status"),
  browse: (path: string) => call<Browse>("GET", `/api/video/browse?path=${encodeURIComponent(path)}`),
  list: () => call<{ videos: Video[] }>("GET", "/api/video/videos"),
  add: (path: string) => call<Video>("POST", "/api/video/videos", { path }),
  get: (id: string) => call<Video>("GET", base(id)),
  remove: (id: string) => call<{ ok: boolean }>("DELETE", base(id)),
  retry: (id: string) => call<Video>("POST", `${base(id)}/retry`),
  edit: (id: string) => call<EditView>("GET", `${base(id)}/edit`),
  setEdit: (id: string, edit: Edit, label = "") => call<EditView>("PUT", `${base(id)}/edit`, { edit: sendable(edit), label }),
  goto: (id: string, pos: number) => call<EditView>("POST", `${base(id)}/edit/goto`, { pos }),
  silences: (id: string, db: number, min: number, pad: number) =>
    call<{ silences: Range[]; total: number }>("GET", `${base(id)}/silences?db=${db}&min=${min}&pad=${pad}`),
  cutSilences: (id: string, db: number, min: number, pad: number) =>
    call<EditView>("POST", `${base(id)}/cut-silences`, { threshold_db: db, min_seconds: min, pad_seconds: pad }),
  levels: async (id: string) => {
    const res = await fetch(`${base(id)}/levels`, { credentials: "same-origin" });
    if (!res.ok) throw new ApiError(res.statusText, res.status);
    return new Uint8Array(await res.arrayBuffer());
  },
  lut: async (r: Recipe) => {
    const res = await fetch(lutURL(r), { credentials: "same-origin" });
    if (!res.ok) throw new ApiError(((await res.json().catch(() => ({}))) as { error?: string }).error ?? res.statusText, res.status);
    return { size: Number(res.headers.get("X-LUT-Size")), data: new Uint8Array(await res.arrayBuffer()) };
  },
  exports: () => call<{ exports: VideoExport[] }>("GET", "/api/video/exports"),
  startExport: (id: string, out: string, short: number) => call<VideoExport>("POST", `${base(id)}/exports`, { out, short }),
  /** How long exporting it at this size takes on this machine, and what to say about it. */
  estimate: (id: string, short: number) => call<Estimate>("GET", `${base(id)}/estimate?short=${short}`),
  stopExport: (eid: string) => call<{ ok: boolean }>("DELETE", `/api/video/exports/${eid}`),
  undoExport: (eid: string) => call<{ removed: number }>("POST", `/api/video/exports/${eid}/undo`),
  chat: (id: string) => call<{ messages: Message[]; run?: RunInfo }>("GET", `${base(id)}/chat`),
  ask: (id: string, text: string, files?: { id: string }[]) => call<RunInfo>("POST", `${base(id)}/ask`, { text, files }),
  cancel: (id: string) => call<{ ok: boolean }>("POST", `${base(id)}/cancel`),
};

export const proxyURL = (id: string) => `${base(id)}/proxy`;
export const stripURL = (id: string) => `${base(id)}/strip`;

// The look in WebGL: the video as a texture, its color through the LUT (a
// 3D texture), the frame's crop in the texture coordinates.

const VERT = `#version 300 es
in vec2 p;
out vec2 uv;
void main() { uv = vec2((p.x + 1.0) / 2.0, (1.0 - p.y) / 2.0); gl_Position = vec4(p, 0.0, 1.0); }`;

const FRAG = `#version 300 es
precision highp float;
precision highp sampler3D;
uniform sampler2D video;
uniform sampler3D lut;
uniform float n;
uniform vec4 crop;
in vec2 uv;
out vec4 color;
void main() {
  vec3 c = texture(video, crop.xy + uv * crop.zw).rgb;
  color = vec4(texture(lut, (c * (n - 1.0) + 0.5) / n).rgb, 1.0);
}`;

export interface LookRenderer {
  setLUT(size: number, data: Uint8Array): void;
  draw(source: TexImageSource, crop: { x: number; y: number; w: number; h: number }): void;
  dispose(): void;
}

/** A WebGL2 renderer of the look on a canvas; null without WebGL2. */
export function lookRenderer(canvas: HTMLCanvasElement): LookRenderer | null {
  const gl = canvas.getContext("webgl2", { alpha: false, antialias: false, preserveDrawingBuffer: false });
  if (!gl) return null;
  const shader = (type: number, src: string) => {
    const s = gl.createShader(type)!;
    gl.shaderSource(s, src);
    gl.compileShader(s);
    if (!gl.getShaderParameter(s, gl.COMPILE_STATUS)) throw new Error(gl.getShaderInfoLog(s) ?? "shader");
    return s;
  };
  const prog = gl.createProgram()!;
  gl.attachShader(prog, shader(gl.VERTEX_SHADER, VERT));
  gl.attachShader(prog, shader(gl.FRAGMENT_SHADER, FRAG));
  gl.linkProgram(prog);
  if (!gl.getProgramParameter(prog, gl.LINK_STATUS)) return null;
  gl.useProgram(prog);
  const buf = gl.createBuffer();
  gl.bindBuffer(gl.ARRAY_BUFFER, buf);
  gl.bufferData(gl.ARRAY_BUFFER, new Float32Array([-1, -1, 1, -1, -1, 1, 1, 1]), gl.STATIC_DRAW);
  const loc = gl.getAttribLocation(prog, "p");
  gl.enableVertexAttribArray(loc);
  gl.vertexAttribPointer(loc, 2, gl.FLOAT, false, 0, 0);
  const vtex = gl.createTexture();
  gl.activeTexture(gl.TEXTURE0);
  gl.bindTexture(gl.TEXTURE_2D, vtex);
  for (const [k, v] of [
    [gl.TEXTURE_MIN_FILTER, gl.LINEAR],
    [gl.TEXTURE_MAG_FILTER, gl.LINEAR],
    [gl.TEXTURE_WRAP_S, gl.CLAMP_TO_EDGE],
    [gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE],
  ])
    gl.texParameteri(gl.TEXTURE_2D, k, v);
  const ltex = gl.createTexture();
  gl.activeTexture(gl.TEXTURE1);
  gl.bindTexture(gl.TEXTURE_3D, ltex);
  for (const [k, v] of [
    [gl.TEXTURE_MIN_FILTER, gl.LINEAR],
    [gl.TEXTURE_MAG_FILTER, gl.LINEAR],
    [gl.TEXTURE_WRAP_S, gl.CLAMP_TO_EDGE],
    [gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE],
    [gl.TEXTURE_WRAP_R, gl.CLAMP_TO_EDGE],
  ])
    gl.texParameteri(gl.TEXTURE_3D, k, v);
  gl.uniform1i(gl.getUniformLocation(prog, "video"), 0);
  gl.uniform1i(gl.getUniformLocation(prog, "lut"), 1);
  const uN = gl.getUniformLocation(prog, "n");
  const uCrop = gl.getUniformLocation(prog, "crop");
  gl.pixelStorei(gl.UNPACK_ALIGNMENT, 1);
  // The identity until a look comes.
  const identity = (size: number) => {
    const d = new Uint8Array(size * size * size * 3);
    for (let b = 0; b < size; b++)
      for (let g = 0; g < size; g++)
        for (let r = 0; r < size; r++) {
          const i = ((b * size + g) * size + r) * 3;
          d[i] = Math.round((r * 255) / (size - 1));
          d[i + 1] = Math.round((g * 255) / (size - 1));
          d[i + 2] = Math.round((b * 255) / (size - 1));
        }
    return d;
  };
  const setLUT = (size: number, data: Uint8Array) => {
    gl.activeTexture(gl.TEXTURE1);
    gl.texImage3D(gl.TEXTURE_3D, 0, gl.RGB8, size, size, size, 0, gl.RGB, gl.UNSIGNED_BYTE, data);
    gl.uniform1f(uN, size);
  };
  setLUT(2, identity(2));
  return {
    setLUT,
    draw(source, crop) {
      gl.viewport(0, 0, canvas.width, canvas.height);
      gl.activeTexture(gl.TEXTURE0);
      gl.texImage2D(gl.TEXTURE_2D, 0, gl.RGBA, gl.RGBA, gl.UNSIGNED_BYTE, source);
      gl.uniform4f(uCrop, crop.x, crop.y, crop.w, crop.h);
      gl.drawArrays(gl.TRIANGLE_STRIP, 0, 4);
    },
    dispose() {
      gl.deleteTexture(vtex);
      gl.deleteTexture(ltex);
      gl.deleteBuffer(buf);
      gl.deleteProgram(prog);
    },
  };
}

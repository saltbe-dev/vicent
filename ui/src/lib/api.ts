// The daemon's API (internal/api). Same origin, signed in with a cookie.

export interface Frame {
  id: string;
  name: string;
  path: string;
  width: number;
  height: number;
  x: number;
  y: number;
}

export interface Preset {
  id: string;
  name: string;
  width: number;
  height: number;
}

/** A deleted project, in Vicent's trash until "until". */
export interface Trashed {
  id: string;
  name: string;
  deleted: string;
  until: string;
  size: number;
  files: boolean;
  session?: string;
}

export interface ProjectInfo {
  id: string;
  name: string;
  dir: string;
  created: string;
  allowed?: boolean;
  /** The Brine session the project is a copy from. */
  from?: string;
}

/** What changed in a project since the session last had it. */
export interface Unsent {
  files: number;
  additions: number;
  deletions: number;
  names: string[];
}

/** Where a project came from, when it is the copy of a Brine session's app. */
export interface SessionLink {
  session: string;
  unsent: Unsent;
  /** Names of settings files the app expects that did not come. */
  missing: string[];
  returned?: string;
  /** What serves the app ("Next.js"). */
  app?: string;
  /** Elements say where they are written, so small edits are made at once. */
  direct: boolean;
  /** The way to the session's own ports (its API, its database). */
  tunnel: { connected: boolean; ports: { port: number; ok: boolean; reason?: string }[] };
  /** How many of the app's settings Vicent holds now. */
  settings: number;
}

/** How one frame is shown: the live page, the same with sample data, or a picture from the session. */
export interface Screen {
  id: string;
  name: string;
  path: string;
  view: "live" | "sample" | "still";
  reason: string;
  /** There is a picture of this screen from the session. */
  still: boolean;
  trouble?: "build" | "page" | "blank" | "sign-in" | "requests";
  samples?: string[];
  failed?: { method: string; url: string; status: number }[];
  /** Vicent is working on showing this screen live. */
  repairing?: boolean;
  /** What the app itself said of the trouble. */
  detail?: string;
  /** Vicent would look for what this screen needs, but no AI is signed in. */
  no_cli?: boolean;
}

export interface DevStatus {
  state: "stopped" | "installing" | "starting" | "running" | "failed";
  port?: number;
  error?: string;
  log?: string[];
}

export interface RunInfo {
  id: string;
  title: string;
  started: string;
}

export interface ProjectView {
  project: ProjectInfo;
  config: { name: string; frames: Frame[]; framesDir?: string };
  dev: DevStatus;
  preview?: string;
  run?: RunInfo;
  presets: Preset[];
  tampered?: boolean;
  brine?: SessionLink;
  screens?: Screen[];
}

export interface Message {
  kind: "user" | "text" | "tool" | "done" | "error" | "limit" | "offer" | "brand";
  text: string;
  /** A tool's technical side: the tool and the file. */
  detail?: string;
  /** Who wrote a reply: "Claude Code · Opus". */
  model?: string;
  /** For a "limit": when the model comes back. */
  resets?: string;
  /** What the person attached to a "user" message. */
  files?: { id: string; name: string; kind: string; use?: string }[];
  at: string;
}

/** An AI CLI Vicent can start, and its models ("" is the CLI's own default). */
export interface CLI {
  id: string;
  name: string;
  connected: boolean;
  limited?: boolean;
  resets_at?: string;
  models: { id: string; name: string; cheap?: boolean }[];
}

export interface Choice {
  cli: string;
  model: string;
}

export interface Models {
  clis: CLI[];
  choice: Choice;
  name: string;
  embedded: boolean;
}

export interface HistoryEntry {
  commit: string;
  subject: string;
  when: string;
  vicent: boolean;
  undone: boolean;
  of?: string;
}

export interface Token {
  path: string;
  type?: string;
  value: string;
  var: string;
  description?: string;
}

export interface Component {
  name: string;
  file: string;
  frames: string[];
}

/** Something Vicent needs and does not have: what is missing and what to do. */
export interface Need {
  id: string;
  what: string;
  do: string;
}

export interface Status {
  embedded: boolean;
  needs: Need[];
  /** Inside Brine: the largest video the browser may send, in bytes. */
  maxVideo?: number;
}

export class ApiError extends Error {
  constructor(
    message: string,
    readonly status: number,
  ) {
    super(message);
  }
}

/** A folder to allow with one click: Vicent's own (made on request) or a usual one that exists. */
export interface SuggestedFolder {
  path: string;
  name: string;
  exists: boolean;
}

export interface Folders {
  folders: string[];
  suggested?: SuggestedFolder[];
}

async function call<T>(method: string, path: string, body?: unknown): Promise<T> {
  const res = await fetch(path, {
    method,
    credentials: "same-origin",
    headers: body === undefined ? undefined : { "Content-Type": "application/json" },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  const text = await res.text();
  let data: unknown = undefined;
  try {
    data = text ? JSON.parse(text) : undefined;
  } catch {
    /* not JSON */
  }
  if (!res.ok) {
    const msg = (data as { error?: string } | undefined)?.error ?? `${res.status} ${res.statusText}`;
    throw new ApiError(msg, res.status);
  }
  return data as T;
}

export const api = {
  models: (project?: string) => call<Models>("GET", `/api/models${project ? `?project=${project}` : ""}`),
  setModel: (project: string | undefined, c: Choice) => call<{ choice: Choice; name: string }>("PUT", "/api/models", { project, ...c }),
  continueWith: (id: string, c: Choice) => call<RunInfo>("POST", `/api/projects/${id}/continue`, c),
  signIn: (token: string) => call<{ ok: boolean }>("POST", "/api/auth", { token }),
  me: () => call<{ ok: boolean; embedded?: boolean; parent?: string; preview?: string }>("GET", "/api/me"),
  status: () => call<Status>("GET", "/api/status"),
  folders: () => call<Folders>("GET", "/api/folders"),
  /** make: the folder is Vicent's own, to be made first. */
  allowFolder: (path: string, make = false) => call<Folders>("POST", "/api/folders", { path, make }),
  removeFolder: (path: string) => call<Folders>("DELETE", "/api/folders", { path }),
  projects: () => call<{ projects: ProjectInfo[] }>("GET", "/api/projects"),
  /** dir is left out inside Brine: the project goes into Vicent's own folder. */
  newProject: (name: string, dir?: string) => call<ProjectInfo>("POST", "/api/projects", { name, dir }),
  importProject: (dir: string) => call<ProjectInfo>("POST", "/api/projects/import", { dir }),
  project: (id: string) => call<ProjectView>("GET", `/api/projects/${id}`),
  renameProject: (id: string, name: string) => call<{ name: string }>("PATCH", `/api/projects/${id}`, { name }),
  /** Into Vicent's trash; files: its folder goes there too (always inside Brine). */
  deleteProject: (id: string, files: boolean) => call<Trashed>("DELETE", `/api/projects/${id}${files ? "?files=1" : ""}`),
  trash: () => call<{ trash: Trashed[]; days: number }>("GET", "/api/trash"),
  restore: (id: string) => call<{ id: string; linked: boolean }>("POST", `/api/trash/${id}/restore`),
  deleteForGood: (id: string) => call<{ ok: boolean }>("DELETE", `/api/trash/${id}`),
  open: (id: string) => call<ProjectView>("POST", `/api/projects/${id}/open`),
  trust: (id: string) => call<{ ok: boolean }>("POST", `/api/projects/${id}/trust`),
  routes: (id: string) => call<{ routes: string[] }>("GET", `/api/projects/${id}/routes`),
  addFrame: (id: string, f: { id: string; name: string; preset?: string; width?: number; height?: number; path?: string }) =>
    call<{ frames: Frame[] }>("POST", `/api/projects/${id}/frames`, f),
  updateFrame: (id: string, fid: string, f: Partial<Omit<Frame, "id">> & { preset?: string }) =>
    call<{ frames: Frame[] }>("PATCH", `/api/projects/${id}/frames/${fid}`, f),
  removeFrame: (id: string, fid: string) => call<{ frames: Frame[] }>("DELETE", `/api/projects/${id}/frames/${fid}`),
  ask: (id: string, body: { text: string; frame?: string; pick?: unknown; files?: { id: string; use?: string }[] }) =>
    call<RunInfo>("POST", `/api/projects/${id}/ask`, body),
  quick: (id: string, body: { frame: string; pick: unknown; op: unknown }) =>
    call<{ how: "direct" | "agent"; title?: string }>("POST", `/api/projects/${id}/quick`, body),
  importFigma: (id: string, url: string, name: string) => call<RunInfo>("POST", `/api/projects/${id}/figma`, { url, name }),
  cancel: (id: string) => call<{ ok: boolean }>("POST", `/api/projects/${id}/cancel`),
  chat: (id: string) => call<{ messages: Message[]; run?: RunInfo }>("GET", `/api/projects/${id}/chat`),
  history: (id: string) => call<{ history: HistoryEntry[] }>("GET", `/api/projects/${id}/history`),
  tokens: (id: string) => call<{ tokens: Token[] }>("GET", `/api/projects/${id}/tokens`),
  setToken: (id: string, path: string, value: string) => call<Token>("PATCH", `/api/projects/${id}/tokens`, { path, value }),
  components: (id: string) => call<{ components: Component[] }>("GET", `/api/projects/${id}/components`),
  /** What the watch in a frame's page said: the daemon decides how the frame is shown. */
  health: (id: string, fid: string, report: unknown) => call<{ screen?: Screen }>("POST", `/api/projects/${id}/frames/${fid}/health`, report),
  /** Lets Vicent look for sample data again, for screens it already tried. */
  repair: (id: string) => call<{ ok: boolean }>("POST", `/api/projects/${id}/repair`),
  stopRepair: (id: string) => call<{ ok: boolean }>("POST", `/api/projects/${id}/repair/cancel`),
  removeSamples: (id: string) => call<{ ok: boolean }>("DELETE", `/api/projects/${id}/samples`),
  screens: (id: string) => call<{ screens: Screen[] }>("GET", `/api/projects/${id}/screens`),
  undo: (id: string, commit: string) => call<{ commit: string }>("POST", `/api/projects/${id}/undo`, { commit }),
};

/** A server event (internal/events). */
export interface ServerEvent {
  type: string;
  project?: string;
  data?: unknown;
}

/** Listens to the daemon's events; the browser reconnects by itself. */
export function listen(on: (e: ServerEvent) => void): () => void {
  const es = new EventSource("/api/events");
  es.onmessage = (m) => {
    try {
      on(JSON.parse(m.data) as ServerEvent);
    } catch {
      /* ignore */
    }
  };
  return () => es.close();
}

/** One event stream shared by every part of the page that listens (a browser keeps few open at once). */
const sharedOn = new Set<(e: ServerEvent) => void>();
let sharedStop: (() => void) | null = null;
export function onEvent(on: (e: ServerEvent) => void): () => void {
  sharedOn.add(on);
  sharedStop ??= listen((e) => sharedOn.forEach((f) => f(e)));
  return () => {
    sharedOn.delete(on);
    if (sharedOn.size === 0 && sharedStop) {
      sharedStop();
      sharedStop = null;
    }
  };
}

export interface Reference {
  id: string;
  name: string;
  commit?: string;
  source: string;
  added: string;
  files: number;
  size: number;
  left?: number;
}

export interface SheetItem {
  value: string;
  name?: string;
  file?: string;
}

export interface BrandSheet {
  id: string;
  name: string;
  what: SheetItem;
  audience: SheetItem;
  voice: SheetItem;
  colors: SheetItem[] | null;
  fonts: SheetItem[] | null;
  logos: SheetItem[] | null;
  ref?: string;
  project?: string;
  edited?: boolean;
}

export const refsApi = {
  list: (id: string) => call<{ references: Reference[]; brand?: BrandSheet; brands: BrandSheet[] | null; waiting?: boolean }>("GET", `/api/projects/${id}/references`),
  add: (id: string, path: string) => call<Reference>("POST", `/api/projects/${id}/references`, { path }),
  refresh: (id: string, ref: string) => call<Reference>("POST", `/api/projects/${id}/references/${ref}/refresh`),
  remove: (id: string, ref: string) => call<{ ok: boolean }>("DELETE", `/api/projects/${id}/references/${ref}`),
  saveSheet: (s: BrandSheet) => call<BrandSheet>("PUT", `/api/brands/${s.id}`, s),
  useSheet: (id: string, brand: string) => call<{ ok: boolean }>("PUT", `/api/projects/${id}/brand`, { brand }),
};

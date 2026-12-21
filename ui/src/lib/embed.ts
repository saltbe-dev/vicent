// Vicent inside Brine (docs/brine-embed.md): the UI is shown in a tab of
// Brine's own page, which has its own frame around it. The daemon says so
// (and which origins this connection has) when the page asks who it is.

export interface Embed {
  embedded: boolean;
  /** Brine's page on this connection: the only one Vicent talks to. */
  parent?: string;
  /** Where the frames come from. */
  preview?: string;
}

let env: Embed = { embedded: false };

export function setEmbed(e: Embed) {
  env = e.embedded ? e : { embedded: false };
  document.documentElement.toggleAttribute("data-embedded", env.embedded);
}

export function embed(): Embed {
  return env;
}

/** A path of Vicent's own router, or null: what comes from outside is not trusted to be one. */
export function safePath(p: unknown): string | null {
  if (typeof p !== "string" || p.length > 200) return null;
  return /^\/(presets|photos|videos|folders|p\/[0-9a-f]{12})?\/?$/.test(p) ? p : null;
}

export type ToBrine = { vicent: "ready" } | { vicent: "route"; path: string } | { vicentSend: { project: string } } | { vicentConnect: { cli: string } } | { vicentPickRepo: { project: string } } | { type: "vicentSettings"; project: string };

/** Says something to Brine's page, and to no other. */
export function tellBrine(m: ToBrine, win: Pick<Window, "parent"> = window) {
  if (!env.embedded || !env.parent || win.parent === win) return;
  win.parent.postMessage(m, env.parent);
}

/** The path Brine's page asks for, when the message is from it: its window and its origin. */
export function fromBrine(e: Pick<MessageEvent, "origin" | "source" | "data">, win: Pick<Window, "parent"> = window): string | null {
  if (!env.embedded || !env.parent || e.origin !== env.parent || e.source !== win.parent || win.parent === win) return null;
  const d = e.data as { brine?: unknown; path?: unknown } | null;
  if (typeof d !== "object" || d === null || d.brine !== "route") return null;
  return safePath(d.path);
}

/** The project Brine says the person accepted changes of, when the message is from it. */
export function returnedFromBrine(e: Pick<MessageEvent, "origin" | "source" | "data">, win: Pick<Window, "parent"> = window): string | null {
  if (!env.embedded || !env.parent || e.origin !== env.parent || e.source !== win.parent || win.parent === win) return null;
  const d = e.data as { vicentReturned?: { project?: unknown } } | null;
  if (typeof d !== "object" || d === null || typeof d.vicentReturned !== "object" || d.vicentReturned === null) return null;
  const id = d.vicentReturned.project;
  return typeof id === "string" && /^[0-9a-f]{12}$/.test(id) ? id : null;
}

/** The project whose review Brine closed without bringing anything ("Not now"), when the message is from it. */
export function reviewClosedFromBrine(e: Pick<MessageEvent, "origin" | "source" | "data">, win: Pick<Window, "parent"> = window): string | null {
  if (!env.embedded || !env.parent || e.origin !== env.parent || e.source !== win.parent || win.parent === win) return null;
  const d = e.data as { type?: unknown; project?: unknown } | null;
  if (typeof d !== "object" || d === null || d.type !== "brineReviewClosed") return null;
  return typeof d.project === "string" && /^[0-9a-f]{12}$/.test(d.project) ? d.project : null;
}

/** What the watch in a frame's page said (preview/watch.js), when the message is from the frames' origin. */
export function readWatch(e: Pick<MessageEvent, "origin" | "data">, previewOrigin: string | undefined): object | null {
  if (!previewOrigin || e.origin !== previewOrigin) return null;
  const d = e.data as { vicentWatch?: unknown } | null;
  if (typeof d !== "object" || d === null || typeof d.vicentWatch !== "object" || d.vicentWatch === null) return null;
  return d.vicentWatch;
}

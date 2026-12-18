// Brine's selector (pick.js) inside each frame talks to the UI with
// postMessage. Its messages come from the project's page, which the agent
// writes: they are read as untrusted, and the daemon checks them again.

export type PickWhere = "before" | "after" | "inside";

export interface PickedElement {
  tag: string;
  text?: string;
  html?: string;
  selector?: string;
  [k: string]: unknown;
}

export type PickMessage =
  | { kind: "ready" }
  | { kind: "cancel" }
  | { kind: "applied" }
  | { kind: "select"; el: PickedElement; page: string }
  | { kind: "move"; el: PickedElement; target: PickedElement; where: PickWhere; page: string };

export type PickCommand = "on" | "off" | "clear" | "undo" | "sent";

export function pickCommand(cmd: PickCommand) {
  return { brinePick: { cmd } };
}

function element(v: unknown): PickedElement | null {
  if (typeof v !== "object" || v === null || Array.isArray(v)) return null;
  const tag = (v as { tag?: unknown }).tag;
  if (typeof tag !== "string" || !/^[a-z][a-z0-9-]{0,40}$/.test(tag)) return null;
  return v as PickedElement;
}

/** Reads a selector message from a frame whose origin is previewOrigin. */
export function readPick(e: { origin: string; data: unknown }, previewOrigin: string | undefined): PickMessage | null {
  if (!previewOrigin || e.origin !== previewOrigin) return null;
  if (typeof e.data !== "object" || e.data === null) return null;
  const m = (e.data as { brinePick?: unknown }).brinePick;
  if (typeof m !== "object" || m === null) return null;
  const kind = (m as { kind?: unknown }).kind;
  const page = (m as { page?: unknown }).page;
  switch (kind) {
    case "ready":
    case "cancel":
    case "applied":
      return { kind };
    case "select": {
      const el = element((m as { el?: unknown }).el);
      return el ? { kind, el, page: typeof page === "string" ? page : "/" } : null;
    }
    case "move": {
      const el = element((m as { el?: unknown }).el);
      const target = element((m as { target?: unknown }).target);
      const where = (m as { where?: unknown }).where;
      if (!el || !target || (where !== "before" && where !== "after" && where !== "inside")) return null;
      return { kind, el, target, where, page: typeof page === "string" ? page : "/" };
    }
  }
  return null;
}

/** A short name for an element: tag and some of its text. */
export function describe(el: PickedElement): string {
  const t = typeof el.text === "string" ? el.text.trim() : "";
  return t ? `${el.tag} “${t.length > 32 ? t.slice(0, 31) + "…" : t}”` : `<${el.tag}>`;
}

/** The element's source location, from the attribute Vicent's template adds. */
export function sourceOf(el: PickedElement): string | undefined {
  const html = typeof el.html === "string" ? el.html : "";
  return /data-vicent-src="([^"]+)"/.exec(html)?.[1];
}

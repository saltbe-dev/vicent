import type { Token } from "./api";

/** Tokens grouped by their first name (color, radius, font…), in order. */
export function groups(tokens: Token[]): [string, Token[]][] {
  const out = new Map<string, Token[]>();
  for (const t of tokens) {
    const g = t.path.split(".")[0];
    out.set(g, [...(out.get(g) ?? []), t]);
  }
  return [...out];
}

/** A color token's value as #rrggbb for a color input, or null. */
export function hex(value: string): string | null {
  const v = value.trim().toLowerCase();
  if (/^#[0-9a-f]{6}$/.test(v)) return v;
  if (/^#[0-9a-f]{3}$/.test(v)) return "#" + [...v.slice(1)].map((c) => c + c).join("");
  const m = /^rgba?\(\s*(\d+)[\s,]+(\d+)[\s,]+(\d+)\s*(?:[,/]\s*[\d.]+%?\s*)?\)$/.exec(v);
  if (m) return "#" + m.slice(1, 4).map((n) => Math.min(255, +n).toString(16).padStart(2, "0")).join("");
  return null;
}

/** The token's name without its group (color.on-primary: on-primary). */
export function shortName(t: Token): string {
  return t.path.split(".").slice(1).join(".");
}

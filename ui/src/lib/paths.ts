// Paths as a person reads them.

/** The end of a path, which tells folders apart: "…/Clients/site" for a long one. */
export function shortPath(path: string, keep = 2): string {
  const sep = path.includes("\\") && !path.includes("/") ? "\\" : "/";
  const parts = path.split(sep).filter(Boolean);
  if (parts.length <= keep + 1) return path;
  return "…" + sep + parts.slice(-keep).join(sep);
}

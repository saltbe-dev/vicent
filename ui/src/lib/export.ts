export type ExportFormat = "png" | "pdf" | "pptx" | "pptx-images";

/** The daemon's export of these frames (all when every frame is chosen). */
export function exportURL(project: string, format: ExportFormat, frames: string[], scale: 1 | 2 = 1): string {
  const q = new URLSearchParams({ format });
  if (frames.length) q.set("frames", frames.join(","));
  if (format === "png" && scale === 2) q.set("scale", "2");
  return `/api/projects/${encodeURIComponent(project)}/export?${q}`;
}

export type ExportFormat = "png" | "pdf" | "pptx" | "pptx-images" | "mp4" | "gif";

/** Formats that record the frame playing. */
export const MOVING: ExportFormat[] = ["mp4", "gif"];

/** The daemon's export of these frames (all when every frame is chosen). */
export function exportURL(project: string, format: ExportFormat, frames: string[], scale: 1 | 2 = 1, seconds = 5): string {
  const q = new URLSearchParams({ format });
  if (frames.length) q.set("frames", frames.join(","));
  if ((format === "png" || format === "mp4") && scale === 2) q.set("scale", "2");
  if (MOVING.includes(format)) q.set("seconds", String(seconds));
  return `/api/projects/${encodeURIComponent(project)}/export?${q}`;
}

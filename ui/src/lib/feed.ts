import type { Frame } from "./api";

/** The Instagram sizes: a post 4:5 or 1:1, a story or reel 9:16. */
export const INSTAGRAM = [
  { width: 1080, height: 1350, name: "Post 4:5" },
  { width: 1080, height: 1080, name: "Post 1:1" },
  { width: 1080, height: 1920, name: "Story 9:16" },
];

/** Whether a frame is the size of an Instagram post, story or reel. */
export function isPost(f: Pick<Frame, "width" | "height">): boolean {
  return INSTAGRAM.some((s) => s.width === f.width && s.height === f.height);
}

/** The posts in the order they are posted: the frames' order. */
export function posts<T extends Pick<Frame, "width" | "height">>(frames: T[]): T[] {
  return frames.filter(isPost);
}

/** The profile grid: the last post first, as Instagram shows it. */
export function gridOrder<T>(list: T[]): T[] {
  return [...list].reverse();
}

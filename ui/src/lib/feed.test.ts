import { describe, expect, it } from "vitest";
import { gridOrder, isPost, posts } from "./feed";

describe("feed", () => {
  it("knows Instagram's sizes", () => {
    expect(isPost({ width: 1080, height: 1350 })).toBe(true);
    expect(isPost({ width: 1080, height: 1920 })).toBe(true);
    expect(isPost({ width: 1440, height: 900 })).toBe(false);
  });
  it("keeps the posts in posting order, and shows the last first", () => {
    const f = [
      { id: "a", width: 1080, height: 1350 },
      { id: "web", width: 1440, height: 900 },
      { id: "b", width: 1080, height: 1080 },
    ];
    expect(posts(f).map((x) => x.id)).toEqual(["a", "b"]);
    expect(gridOrder(posts(f)).map((x) => x.id)).toEqual(["b", "a"]);
  });
});

import { describe, expect, it } from "vitest";
import { fit, visible, zoomAt } from "./canvas";
import { actionOf, lastUndoable } from "./history";
import { readPick, sourceOf } from "./pick";
import type { HistoryEntry } from "./api";

describe("canvas", () => {
  it("zooms around the pointer", () => {
    const v = zoomAt({ x: 0, y: 0, zoom: 1 }, 2, 100, 50);
    expect(v).toEqual({ zoom: 2, x: -100, y: -50 });
    // The world point under the pointer stays there.
    expect((100 - v.x) / v.zoom).toBe(100);
  });
  it("fits every frame", () => {
    const v = fit(
      [
        { x: 0, y: 0, width: 390, height: 844 },
        { x: 470, y: 0, width: 390, height: 844 },
      ],
      1000,
      800,
    );
    expect(v.zoom).toBeLessThan(1);
    expect(visible({ x: 470, y: 0, width: 390, height: 844 }, v, 1000, 800, 0)).toBe(true);
    expect(visible({ x: 99999, y: 0, width: 10, height: 10 }, v, 1000, 800)).toBe(false);
  });
});

describe("pick", () => {
  const origin = "http://127.0.0.1:41000";
  it("reads only the preview's messages", () => {
    const data = { brinePick: { kind: "select", el: { tag: "button" }, page: "/frames/home" } };
    expect(readPick({ origin, data }, origin)?.kind).toBe("select");
    expect(readPick({ origin: "http://evil", data }, origin)).toBeNull();
    expect(readPick({ origin, data: { brinePick: { kind: "select", el: { tag: "<x>" } } } }, origin)).toBeNull();
    expect(readPick({ origin, data: { brinePick: { kind: "move", el: { tag: "li" }, target: { tag: "li" }, where: "up" } } }, origin)).toBeNull();
  });
  it("finds the source", () => {
    expect(sourceOf({ tag: "b", html: '<b data-vicent-src="src/a.tsx:1:2">' })).toBe("src/a.tsx:1:2");
  });
});

describe("history", () => {
  const e = (commit: string, extra: Partial<HistoryEntry> = {}): HistoryEntry => ({
    commit,
    subject: "vicent: x",
    when: "",
    vicent: true,
    undone: false,
    ...extra,
  });
  it("offers undo and redo", () => {
    const all = [e("u", { of: "b" }), e("b", { undone: true }), e("a"), e("root")];
    expect(actionOf(all[0]!, all, 0)).toBeNull();
    expect(actionOf(all[1]!, all, 1)).toEqual({ label: "Redo", commit: "u" });
    expect(actionOf(all[2]!, all, 2)).toEqual({ label: "Undo", commit: "a" });
    expect(actionOf(all[3]!, all, 3)).toBeNull();
    expect(lastUndoable(all)?.commit).toBe("a");
  });
});

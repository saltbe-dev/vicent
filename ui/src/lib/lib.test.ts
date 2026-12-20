import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { describe, expect, it } from "vitest";
import { ask, dialogKey, listen, type Asked } from "./ask";
import { fit, inside, openArea, visible, zoomAt, zoomIn } from "./canvas";
import { actionOf, lastUndoable } from "./history";
import { readPick, sourceOf } from "./pick";
import type { HistoryEntry } from "./api";
import { accepted, allTags, kindLabel, parseTags, previewURL } from "./presets";
import { batchOf, batchProgress, canRedo, canUndo, defaultOut, exportURL, formatValue, normal, renderURL, sameRecipe, undoKey, withAdjust, type Batch } from "./photos";

describe("canvas", () => {
  it("zooms around the pointer", () => {
    const v = zoomAt({ x: 0, y: 0, zoom: 1 }, 2, 100, 50);
    expect(v).toEqual({ zoom: 2, x: -100, y: -50 });
    // The world point under the pointer stays there.
    expect((100 - v.x) / v.zoom).toBe(100);
  });
  it("fits every frame", () => {
    const area = { x: 0, y: 0, width: 1000, height: 800 };
    const v = fit(
      [
        { x: 0, y: 0, width: 390, height: 844 },
        { x: 470, y: 0, width: 390, height: 844 },
      ],
      area,
    );
    expect(v.zoom).toBeLessThan(1);
    expect(visible({ x: 470, y: 0, width: 390, height: 844 }, v, 1000, 800, 0)).toBe(true);
    expect(visible({ x: 99999, y: 0, width: 10, height: 10 }, v, 1000, 800)).toBe(false);
  });
  const five = [0, 1, 2, 3, 4].map((i) => ({ x: i * 470, y: 0, width: 390, height: 844 }));
  it("fits and zooms in the part of the canvas a panel leaves open", () => {
    // A 1400×900 canvas with the 380px chat panel over its right side.
    const box = { x: 0, y: 50, width: 1400, height: 900 };
    const area = openArea(box, [{ x: 1020, y: 50, width: 380, height: 900 }]);
    expect(area).toEqual({ x: 0, y: 0, width: 1020, height: 900 });
    let v = fit(five, area);
    for (const f of five) expect(inside(f, v, area)).toBe(true);
    // The fifth screen is not under the panel.
    expect(inside(five[4], v, { x: 0, y: 0, width: 1400, height: 900 })).toBe(true);
    // Zooming keeps the middle of the open area where it was.
    const mid = { x: (510 - v.x) / v.zoom, y: (450 - v.y) / v.zoom };
    v = zoomIn(v, 1.25, area);
    expect((510 - v.x) / v.zoom).toBeCloseTo(mid.x);
    expect((450 - v.y) / v.zoom).toBeCloseTo(mid.y);
    v = zoomIn(v, 1 / 1.25, area);
    for (const f of five) expect(inside(f, v, area)).toBe(true);
  });
  it("finds the open area", () => {
    const box = { x: 100, y: 0, width: 1000, height: 800 };
    // A panel beside the canvas covers nothing.
    expect(openArea(box, [{ x: 1100, y: 0, width: 380, height: 800 }])).toEqual({ x: 0, y: 0, width: 1000, height: 800 });
    // Left and right panels; a small popup is ignored.
    expect(
      openArea(box, [
        { x: 0, y: 0, width: 300, height: 800 },
        { x: 900, y: 0, width: 400, height: 800 },
        { x: 500, y: 600, width: 300, height: 100 },
      ]),
    ).toEqual({ x: 200, y: 0, width: 600, height: 800 });
    // Hidden panels count for nothing.
    expect(openArea(box, [{ x: 0, y: 0, width: 0, height: 0 }]).width).toBe(1000);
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

describe("tokens", () => {
  it("groups and reads colors", async () => {
    const { groups, hex, shortName } = await import("./tokens");
    const t = (path: string, value: string) => ({ path, value, var: "--" + path.replace(/\./g, "-") });
    const g = groups([t("color.bg", "#fff"), t("radius.control", "8px"), t("color.on-primary", "rgb(255, 0, 16)")]);
    expect(g.map(([k, l]) => [k, l.length])).toEqual([
      ["color", 2],
      ["radius", 1],
    ]);
    expect(hex("#fff")).toBe("#ffffff");
    expect(hex("rgb(255 0 16 / 50%)")).toBe("#ff0010");
    expect(hex("var(--x)")).toBeNull();
    expect(shortName(t("color.on-primary", ""))).toBe("on-primary");
  });
});

describe("export", () => {
  it("builds the export address", async () => {
    const { exportURL } = await import("./export");
    expect(exportURL("p1", "pdf", ["home", "slide-1"])).toBe("/api/projects/p1/export?format=pdf&frames=home%2Cslide-1");
    expect(exportURL("p1", "png", ["home"], 2)).toBe("/api/projects/p1/export?format=png&frames=home&scale=2");
    expect(exportURL("p1", "pptx", [], 2)).toBe("/api/projects/p1/export?format=pptx");
    expect(exportURL("p1", "pptx-images", ["a"])).toBe("/api/projects/p1/export?format=pptx-images&frames=a");
  });
});

describe("figma", () => {
  it("knows a link to a frame", async () => {
    const { figmaLink } = await import("../components/AddFrame");
    expect(figmaLink("https://www.figma.com/design/AbCdEf1234567890/App?node-id=4-20&t=x")).toBe(true);
    expect(figmaLink("https://www.figma.com/design/AbCdEf1234567890/App")).toBe(false);
    expect(figmaLink("https://evil.com/design/AbCdEf1234567890/App?node-id=4-20")).toBe(false);
    expect(figmaLink("not a link")).toBe(false);
  });
});

describe("presets", () => {
  it("takes only preset files", () => {
    expect(accepted("Warm.XMP")).toBe(true);
    expect(accepted("pack.zip")).toBe(true);
    expect(accepted("look.cube")).toBe(true);
    expect(accepted("photo.jpg")).toBe(false);
  });
  it("lists the AI's tags, then the measured ones it lacks", () => {
    expect(allTags({ tags: ["warm", "portrait"], auto: ["warm", "grain"] })).toEqual([
      { tag: "warm", auto: false },
      { tag: "portrait", auto: false },
      { tag: "grain", auto: true },
    ]);
  });
  it("reads typed tags", () => {
    expect(parseTags(" Warm, film,, warm , Golden hour")).toEqual(["warm", "film", "golden hour"]);
  });
  it("changes a preview's address when the preset changes", () => {
    expect(previewURL({ id: "abc", hash: "0123456789" }, "sample", 640)).toBe("/api/image/presets/abc/preview?photo=sample&edge=640&v=01234567");
    expect(kindLabel("lut")).toBe("LUT");
  });
});

describe("photo editing", () => {
  it("keeps recipes in one form", () => {
    expect(normal({ amount: 40, adjust: { exposure: 0, grain: 10 } })).toEqual({ amount: 100, adjust: { grain: 10 } });
    expect(normal({ preset: "p", amount: 40, adjust: { grain: 10, contrast: 5 } })).toEqual({ preset: "p", amount: 40, adjust: { contrast: 5, grain: 10 } });
    expect(sameRecipe({ amount: 100, adjust: { exposure: 0 } }, { amount: 30, adjust: {} })).toBe(true);
    expect(sameRecipe({ preset: "a", amount: 100, adjust: {} }, { preset: "a", amount: 90, adjust: {} })).toBe(false);
    expect(withAdjust({ amount: 100, adjust: { grain: 5 } }, "grain", 0)).toEqual({ amount: 100, adjust: {} });
  });
  it("names the same picture with the same address", () => {
    const a = renderURL("p1", { amount: 100, adjust: { grain: 5, exposure: 0.5 } }, 1024);
    const b = renderURL("p1", { amount: 100, adjust: { exposure: 0.5, grain: 5, tint: 0 } }, 1024);
    expect(a).toBe(b);
    expect(decodeURIComponent(a)).toContain('r={"amount":100,"adjust":{"exposure":0.5,"grain":5}}');
    expect(exportURL("p1", "v 1")).toBe("/api/image/photos/p1/export?version=v%201");
  });
  it("reads values and keys", () => {
    expect(formatValue("exposure", 0.5)).toBe("+0.50");
    expect(formatValue("contrast", -12)).toBe("-12");
    expect(formatValue("grain", undefined)).toBe("0");
    const k = (key: string, o: Partial<{ metaKey: boolean; ctrlKey: boolean; shiftKey: boolean }> = {}) => undoKey({ key, metaKey: false, ctrlKey: false, shiftKey: false, ...o });
    expect(k("z", { ctrlKey: true })).toBe("undo");
    expect(k("Z", { metaKey: true, shiftKey: true })).toBe("redo");
    expect(k("y", { ctrlKey: true })).toBe("redo");
    expect(k("z")).toBe(null);
    const v = { states: [{}, {}, {}], pos: 1 } as never;
    expect(canUndo(v) && canRedo(v)).toBe(true);
    expect(canUndo(null)).toBe(false);
  });
  it("writes batches next to the photos", () => {
    expect(defaultOut("/home/a/shoot/", ["/home/a"])).toBe("/home/a/shoot/Vicent");
    expect(defaultOut("", ["/home/a/"])).toBe("/home/a/Vicent export");
    expect(defaultOut("", [])).toBe("");
    const b: Batch = { id: "1", label: "x", out: "/o", started: "", running: false, total: 3, done: 3, files: [{ path: "a", sha256: "" }, { path: "b", sha256: "" }], failed: [{ file: "c", reason: "bad" }] };
    expect(batchProgress(b)).toBe("2 photos written, 1 failed");
    expect(batchProgress({ ...b, running: true, done: 1 })).toBe("1 of 3");
    expect(batchOf({ ...b, files: null, failed: null } as unknown as Batch).files).toEqual([]);
    expect(batchProgress({ ...b, undone: "t", kept: ["b"] })).toBe("Taken back (1 kept: changed since)");
  });
});

describe("dialogs", () => {
  it("answers keys like a dialog", () => {
    // Two controls: Cancel (0) and the confirm button (1).
    expect(dialogKey("Escape", false, 1, 2, 0)).toEqual({ do: "cancel" });
    expect(dialogKey("Enter", false, 1, 2, 0)).toEqual({ do: "confirm" });
    expect(dialogKey("Enter", false, -1, 2, 0)).toEqual({ do: "confirm" });
    expect(dialogKey("Enter", false, 0, 2, 0)).toEqual({ do: "cancel" });
    // Tab goes round inside, either way.
    expect(dialogKey("Tab", false, 1, 2, 0)).toEqual({ do: "focus", at: 0 });
    expect(dialogKey("Tab", true, 0, 2, 0)).toEqual({ do: "focus", at: 1 });
    expect(dialogKey("Tab", false, -1, 2, 0)).toEqual({ do: "focus", at: 0 });
    expect(dialogKey("Tab", true, -1, 2, 0)).toEqual({ do: "focus", at: 1 });
    expect(dialogKey("a", false, 1, 2, 0)).toBeNull();
  });
  it("asks one question at a time and resolves with the answer", async () => {
    let seen: Asked[] = [];
    const stop = listen((q) => (seen = q));
    const first = ask({ title: "One", confirm: "Remove", danger: true });
    const second = ask({ title: "Two", confirm: "Take back" });
    expect(seen.map((q) => q.title)).toEqual(["One", "Two"]);
    seen[0].answer(true);
    expect(await first).toBe(true);
    expect(seen.map((q) => q.title)).toEqual(["Two"]);
    seen[0].answer(false);
    expect(await second).toBe(false);
    expect(seen).toEqual([]);
    stop();
  });
  it("leaves no native alert, confirm or prompt in the interface", () => {
    const dir = fileURLToPath(new URL("..", import.meta.url));
    const files = readdirSync(dir, { recursive: true, encoding: "utf8" }).filter((f) => /\.tsx?$/.test(f) && !f.endsWith(".test.ts"));
    expect(files.length).toBeGreaterThan(10);
    const native = /(^|[^\w.]|window\.|globalThis\.)(alert|confirm|prompt)\s*\(/;
    const found = files.filter((f) =>
      readFileSync(join(dir, f), "utf8")
        .split("\n")
        .some((l) => native.test(l) && !/^\s*(\/\/|\*)/.test(l)),
    );
    expect(found).toEqual([]);
  });
});

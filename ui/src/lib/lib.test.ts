import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { describe, expect, it } from "vitest";
import { ask, dialogKey, listen, tabWraps, type Asked } from "./ask";
import { CAPTION, captionAt, captionStyle, restyled, clock, cropBox, cutAt, defaultExportDir, editedLength, exportLabel, kept, outTime, skipTo, waveform, withCut, withRestored, type VideoExport } from "./video";
import { shortPath } from "./paths";
import { starters } from "./starters";
import { fit, fitPad, inside, openArea, pinch, pageName, showsSize, troubleWords, visible, zoomAt, zoomIn } from "./canvas";
import { actionOf, lastUndoable } from "./history";
import { describe as describeEl, fileLine, foldPath, nameParts, pickBody, pickStep, placePanel, readPick, sourceOf } from "./pick";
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
    const data = { vicentPick: { kind: "select", els: [{ tag: "button", label: "Button · Save" }], path: ["Page", "Button · Save"], kids: 0, page: "/frames/home", rect: { x: 1, y: 2, w: 3, h: 4 } } };
    const m = readPick({ origin, data }, origin);
    expect(m?.kind === "select" && m.rect).toEqual({ x: 1, y: 2, w: 3, h: 4 });
    expect(readPick({ origin: "http://evil", data }, origin)).toBeNull();
    expect(readPick({ origin, data: { brinePick: data.vicentPick } }, origin)).toBeNull();
    expect(readPick({ origin, data: { vicentPick: { kind: "select", els: [{ tag: "<x>" }] } } }, origin)).toBeNull();
    expect(readPick({ origin, data: { vicentPick: { kind: "select", els: [] } } }, origin)).toBeNull();
    expect(readPick({ origin, data: { vicentPick: { kind: "select", els: Array(13).fill({ tag: "p" }) } } }, origin)).toBeNull();
    expect(readPick({ origin, data: { vicentPick: { kind: "move", el: { tag: "li" }, target: { tag: "li" }, where: "up" } } }, origin)).toBeNull();
    expect(readPick({ origin, data: { vicentPick: { kind: "rect", rect: { x: 0, y: 0, w: -1, h: 2 } } } }, origin)).toBeNull();
    expect(readPick({ origin, data: { vicentPick: { kind: "exit" } } }, origin)).toEqual({ kind: "exit" });
    // A path that is not words, a count that is not a number: dropped, not trusted.
    const odd = readPick({ origin, data: { vicentPick: { kind: "select", els: [{ tag: "p" }], path: ["Page", 7, { a: 1 }], kids: "many" } } }, origin);
    expect(odd?.kind === "select" && [odd.path, odd.kids, odd.rect]).toEqual([["Page"], 0, { x: 0, y: 0, w: 0, h: 0 }]);
  });
  it("names elements for a person", () => {
    expect(describeEl({ tag: "button", label: "Button · Create task" })).toBe("Button · Create task");
    expect(describeEl({ tag: "button", text: "Create task" })).toBe("button “Create task”"); // a page without the selector's names
    expect(describeEl({ tag: "div" })).toBe("<div>");
    expect(nameParts("Button · Create task")).toEqual({ kind: "Button", says: "Create task" });
    expect(nameParts("Card")).toEqual({ kind: "Card", says: "" });
    expect(fileLine("src/components/Button.tsx:12:5")).toBe("src/components/Button.tsx:12");
  });
  it("folds a long path and keeps the steps up right", () => {
    expect(foldPath(["Page", "Card", "Button · Save"]).map((s) => [s.label, s.up])).toEqual([["Page", 2], ["Card", 1], ["Button · Save", 0]]);
    const long = foldPath(["Page", "Group", "Main area", "List", "Card", "Button · Save"]);
    expect(long.map((s) => [s.label, s.up])).toEqual([["…", 3], ["List", 2], ["Card", 1], ["Button · Save", 0]]);
    expect(long[0].folded).toBe(true);
  });
  it("walks the hierarchy with the arrows, and with Alt where arrows move the caret", () => {
    expect(pickStep("ArrowUp", false, false)).toBe("parent");
    expect(pickStep("ArrowDown", false, false)).toBe("child");
    expect(pickStep("ArrowLeft", false, false)).toBe("prev");
    expect(pickStep("ArrowRight", false, false)).toBe("next");
    expect(pickStep("ArrowUp", false, true)).toBeNull();
    expect(pickStep("ArrowUp", true, true)).toBe("parent");
    expect(pickStep("a", true, false)).toBeNull();
  });
  it("sends several elements as one pick", () => {
    const rect = { x: 0, y: 0, w: 1, h: 1 };
    const els = [{ tag: "a" }, { tag: "b" }, { tag: "i" }];
    expect(pickBody({ kind: "select", els, path: [], kids: 0, page: "/", rect })).toEqual({ kind: "select", el: els[0], more: [els[1], els[2]], page: "/" });
    expect(pickBody({ kind: "move", el: els[0], target: els[1], where: "after", page: "/", rect })).toEqual({ kind: "move", el: els[0], target: els[1], where: "after", page: "/" });
  });
  it("puts the panel next to the element, not over it", () => {
    const area = { width: 1000, height: 800 };
    const panel = { width: 420, height: 200 };
    const over = (p: { x: number; y: number }, t: { x: number; y: number; width: number; height: number }) =>
      p.x < t.x + t.width && p.x + panel.width > t.x && p.y < t.y + t.height && p.y + panel.height > t.y;
    const frame = { x: 300, y: 50, width: 330, height: 700 };
    // Beside its frame, level with it: nothing of the design is covered.
    let t = { x: 320, y: 400, width: 100, height: 40 };
    let p = placePanel(t, { width: 1200, height: 800 }, panel, frame);
    expect(p).toMatchObject({ side: "right", x: 640, y: 400 });
    expect(over(p, frame)).toBe(false);
    // No room on the right: on the left.
    p = placePanel(t, { width: 760, height: 800 }, { width: 280, height: 200 }, frame);
    expect(p).toMatchObject({ side: "left", x: 10 });
    // A wide frame, the element far from its sides: under the element.
    const wide = { x: 20, y: 50, width: 960, height: 700 };
    t = { x: 450, y: 100, width: 100, height: 40 };
    p = placePanel(t, area, panel, wide);
    expect(p).toMatchObject({ side: "below", x: 450, y: 150 });
    expect(over(p, t)).toBe(false);
    // Near the bottom: above it. Never off the canvas.
    t = { x: 900, y: 700, width: 80, height: 40 };
    p = placePanel(t, area, panel, wide);
    expect(p).toMatchObject({ side: "above", y: 490 });
    expect(p.x + panel.width).toBeLessThanOrEqual(area.width);
    expect(over(p, t)).toBe(false);
    // Out of sight (panned away), or nothing to stand by: at the bottom.
    expect(placePanel({ x: -500, y: -500, width: 10, height: 10 }, area, panel, wide).side).toBe("bottom");
    expect(placePanel(null, area, panel).side).toBe("bottom");
  });
  it("on a phone the panel is a sheet that moves out of the element's way", () => {
    const area = { width: 374, height: 780 };
    const panel = { width: 358, height: 230 };
    expect(placePanel({ x: 40, y: 100, width: 200, height: 40 }, area, panel)).toEqual({ x: 8, y: 542, side: "bottom" });
    // The element is where the sheet would be: the sheet goes to the top.
    expect(placePanel({ x: 40, y: 600, width: 200, height: 40 }, area, panel)).toEqual({ x: 8, y: 8, side: "top" });
    // Too tall to avoid: the side that covers less of it.
    expect(placePanel({ x: 0, y: 100, width: 374, height: 600 }, area, panel).side).toBe("top");
    expect(placePanel({ x: 0, y: 100, width: 374, height: 440 }, area, panel).side).toBe("bottom");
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
    expect(exportURL("p1", "mp4", ["chip"], 2, 10)).toBe("/api/projects/p1/export?format=mp4&frames=chip&scale=2&seconds=10");
    expect(exportURL("p1", "gif", ["chip"], 2)).toBe("/api/projects/p1/export?format=gif&frames=chip&seconds=5");
  });
});

describe("full screen", () => {
  it("shows a frame as large as fits, never cut", async () => {
    const { presentScale } = await import("../components/Present");
    expect(presentScale({ width: 640, height: 640 }, 1440, 900)).toBeCloseTo(900 / 640);
    expect(presentScale({ width: 390, height: 844 }, 1440, 900)).toBeCloseTo(900 / 844);
    expect(presentScale({ width: 1920, height: 1080 }, 1440, 900)).toBeCloseTo(0.75);
    expect(presentScale({ width: 0, height: 10 }, 100, 100)).toBe(1);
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

describe("video", () => {
  const cuts = [
    { start: 1, end: 3 },
    { start: 5, end: 6 },
  ];
  it("reads times as the timeline does", () => {
    expect(clock(0)).toBe("0:00.0");
    expect(clock(65.34)).toBe("1:05.3");
    expect(clock(3725)).toBe("1:02:05.0");
  });
  it("skips cuts while playing, and maps times to the edit", () => {
    expect(skipTo(cuts, 0.5)).toBeNull();
    expect(skipTo(cuts, 1)).toBe(3);
    expect(skipTo(cuts, 0.99)).toBe(3); // a frame early is in it
    expect(skipTo(cuts, 2.995)).toBeNull(); // at its end, it plays
    expect(skipTo(cuts, 5.5)).toBe(6);
    expect(outTime(cuts, 4)).toBe(2);
    expect(outTime(cuts, 2)).toBe(1);
    expect(outTime(cuts, 7)).toBe(4);
    expect(editedLength(cuts, 10)).toBe(7);
    expect(kept(cuts, 10)).toEqual([
      { start: 0, end: 1 },
      { start: 3, end: 5 },
      { start: 6, end: 10 },
    ]);
    expect(cutAt(cuts, 5.2)).toEqual({ start: 5, end: 6 });
  });
  it("cuts and restores", () => {
    const e = { cuts, captions: [], look: { amount: 100, adjust: {} }, frame: { x: 0.5, y: 0.5 } };
    expect(withCut(e, { start: 8, end: 7 }).cuts.at(-1)).toEqual({ start: 7, end: 8 });
    expect(withRestored(e, { start: 2, end: 5.5 }).cuts).toEqual([
      { start: 1, end: 2 },
      { start: 5.5, end: 6 },
    ]);
  });
  it("shows the caption on screen, not over a cut", () => {
    const e = {
      cuts,
      captions: [
        { id: "a", start: 0, end: 4, text: "one" },
        { id: "b", start: 3.5, end: 8, text: "two" },
      ],
      look: { amount: 100, adjust: {} },
      frame: { x: 0.5, y: 0.5 },
    };
    expect(captionAt(e, 0.5)?.text).toBe("one");
    expect(captionAt(e, 2)).toBeNull();
    expect(captionAt(e, 3.7)?.text).toBe("two");
    expect(captionAt(e, 9)).toBeNull();
  });
  it("crops as the export does", () => {
    const b = cropBox(1920, 1080, { aspect: "9:16", x: 0.5, y: 0.5 });
    expect(b.w).toBeCloseTo(0.3164, 3);
    expect(b.x).toBeCloseTo(0.3418, 3);
    expect(cropBox(1920, 1080, { aspect: "9:16", x: 0, y: 0.5 }).x).toBe(0);
    expect(cropBox(1920, 1080, { aspect: "", x: 0.2, y: 0.5 })).toEqual({ x: 0, y: 0, w: 1, h: 1 });
    expect(cropBox(1080, 1920, { aspect: "16:9", x: 0.5, y: 1 }).y).toBeCloseTo(1 - 0.3164, 3);
  });
  it("sizes captions as the export draws them", () => {
    const s = captionStyle(1920, 1080);
    expect(s.fontSize).toBeCloseTo(56.16, 2);
    expect(s.bottom).toBeCloseTo(86.4, 1);
  });
  it("draws the sound", () => {
    const loud = Math.round(((-6 + 96) / 96) * 255);
    const w = waveform(new Uint8Array([0, 0, loud, 0]), 2);
    expect(w[0]).toBe(0);
    expect(w[1]).toBeGreaterThan(0.85);
    expect(defaultExportDir("/Users/a/Movies/x.mov")).toBe("/Users/a/Movies/Vicent");
    expect(exportLabel({ running: true, progress: 0.42 } as VideoExport)).toBe("42%");
    expect(exportLabel({ running: false, progress: 1, undone: "x", kept: true } as VideoExport)).toBe("Kept: changed since");
  });
});

describe("a window keeps the focus", () => {
  it("wraps Tab at its ends and leaves the middle to the browser", () => {
    expect(tabWraps(2, 3, false)).toBe(0);
    expect(tabWraps(0, 3, true)).toBe(2);
    expect(tabWraps(1, 3, false)).toBeNull();
    expect(tabWraps(1, 3, true)).toBeNull();
    // Focus on the window itself, or lost: to the first, or the last going back.
    expect(tabWraps(-1, 3, false)).toBe(0);
    expect(tabWraps(-1, 3, true)).toBe(2);
    expect(tabWraps(-1, 0, false)).toBeNull();
  });
});

describe("first requests in an empty chat", () => {
  it("offers a new project things to make", () => {
    expect(starters([{ name: "Home" }], 1)[0]).toMatch(/^Make this a to-do app/);
  });
  it("offers a project with screens changes to them, by name", () => {
    const s = starters([{ name: "Home" }, { name: "Carrinho" }, { name: "Checkout" }], 7);
    expect(s).toHaveLength(3);
    expect(s.join(" ")).not.toMatch(/to-do app/);
    expect(s[0]).toContain("“Home”");
    expect(s[1]).toContain("“Checkout”");
    expect(s[2]).toContain("after “Checkout”");
  });
  it("counts one screen that was changed as a project with screens", () => {
    expect(starters([{ name: "Home" }], 4)[0]).toContain("“Home”");
  });
});

describe("where a caption shows, and a title", () => {
  it("places it at the top, the middle or the bottom, as far from the edge as the export does", () => {
    expect(captionStyle(1000, 500).place).toEqual({ alignItems: "flex-end", paddingBottom: 500 * CAPTION.bottom });
    expect(captionStyle(1000, 500, { position: "top" }).place).toEqual({ alignItems: "flex-start", paddingTop: 500 * CAPTION.bottom });
    expect(captionStyle(1000, 500, { position: "middle" }).place).toEqual({ alignItems: "center" });
  });
  it("gives a title larger letters, by the export's numbers", () => {
    expect(captionStyle(1000, 500).fontSize).toBeCloseTo(500 * 0.052);
    expect(captionStyle(1000, 500, { style: "title" }).fontSize).toBeCloseTo(500 * 0.095);
  });
  it("writes the usual place and style as nothing", () => {
    const c = { id: "a", start: 0, end: 1, text: "Hi" };
    expect(restyled(c, { position: "top", style: "title" })).toEqual({ ...c, position: "top", style: "title" });
    expect(restyled({ ...c, position: "top", style: "title" }, { position: "bottom", style: "caption" })).toEqual(c);
  });
});

describe("a path on a card", () => {
  it("shows the end of a long path, which tells folders apart", () => {
    expect(shortPath("/Users/ana/Documents/Clients 2026/Shoe shop/site")).toBe("…/Shoe shop/site");
    expect(shortPath("/home/ana/Vicent")).toBe("/home/ana/Vicent");
    expect(shortPath("C:\\Users\\ana\\Documents\\Design\\site")).toBe("…\\Design\\site");
  });
});

describe("a frame's label", () => {
  it("keeps the name and drops the size when both do not fit", () => {
    expect(showsSize("Carrinho", "390×844", 390 * 0.86, 12)).toBe(true);
    expect(showsSize("Carrinho", "390×844", 390 * 0.3, 12)).toBe(false); // zoomed out: "Carrinho", not "C 390×844"
    expect(showsSize("A long name for a screen", "1440×900", 200, 12)).toBe(false);
  });
});

describe("two fingers on the canvas", () => {
  const v = { x: 100, y: 50, zoom: 0.5 };
  it("zooms by how far they spread, around the point between them", () => {
    const out = pinch(v, [{ x: 100, y: 200 }, { x: 200, y: 200 }], [{ x: 50, y: 200 }, { x: 250, y: 200 }]);
    expect(out.zoom).toBeCloseTo(1);
    // The world point under the middle (150, 200) stays there.
    expect((150 - out.x) / out.zoom).toBeCloseTo((150 - v.x) / v.zoom);
    expect((200 - out.y) / out.zoom).toBeCloseTo((200 - v.y) / v.zoom);
  });
  it("moves with them when they move together", () => {
    const out = pinch(v, [{ x: 100, y: 200 }, { x: 200, y: 200 }], [{ x: 130, y: 240 }, { x: 230, y: 240 }]);
    expect(out).toEqual({ zoom: 0.5, x: 130, y: 90 });
  });
  it("leaves less room around the frames on a phone", () => {
    expect(fitPad({ x: 0, y: 0, width: 374, height: 600 })).toBe(16);
    expect(fitPad({ x: 0, y: 0, width: 1000, height: 600 })).toBe(48);
  });
});

describe("a frame in trouble", () => {
  it("says what happened in one plain sentence, never the app's own words", () => {
    const raw = "[plugin:vite:import-analysis] Failed to resolve import \"./x\" from \"src/App.tsx\"";
    expect(troubleWords({ trouble: "build", reason: "The app has an error on this screen: " + raw })).toBe("The app has an error, so this screen cannot be shown.");
    expect(troubleWords({ trouble: "build", reason: "The app did not start here: npm ERR!" })).toBe("The app did not start here.");
    expect(troubleWords({ trouble: "blank", reason: "" })).toBe("This screen came up empty here.");
    expect(troubleWords({ trouble: "requests", reason: "" })).toBe("This screen could not get the data it shows.");
    for (const t of ["build", "page", "blank", "sign-in", "requests"] as const) expect(troubleWords({ trouble: t, reason: raw })).not.toContain("vite");
  });
});

describe("a page of the app", () => {
  it("is named after its address", () => {
    expect(pageName("/")).toBe("Home");
    expect(pageName("/conta")).toBe("Conta");
    expect(pageName("/my-orders/recent_ones")).toBe("My orders recent ones");
    expect(pageName("/cart?x=1")).toBe("Cart");
  });
});

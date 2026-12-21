// @vitest-environment jsdom
//
// Vicent's Select (internal/preview/pick.js), run in a page as it runs in a
// frame: what it calls things, how it walks the hierarchy, how several
// elements are picked, and how a drag makes room.
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";

// Tests run in ui/.
const source = readFileSync(join(process.cwd(), "..", "internal", "preview", "pick.js"), "utf8");

type Msg = { kind: string; [k: string]: any };

interface Page {
  sent: Msg[];
  cmd(c: Record<string, unknown>): void;
  last(kind?: string): Msg;
  moves: Map<Element, string>;
  cancelled: number;
  /** How long each slide took, in ms. */
  took: number[];
  /** The selector's own overlay. */
  root: ShadowRoot | null;
}

/** A layout for jsdom, which has none: data-r="x,y,w,h", else a small box. */
function rectOf(el: Element) {
  const r = el.getAttribute("data-r");
  const [x, y, w, h] = r ? r.split(",").map(Number) : [0, 0, 100, 20];
  return { left: x, top: y, width: w, height: h, right: x + w, bottom: y + h, x, y, toJSON() {} };
}

let running: Page | null = null;

function boot(html: string): Page {
  running?.cmd({ cmd: "off" }); // the selector of the test before lets go of the window
  document.body.innerHTML = html;
  const page: Page = {
    sent: [],
    cmd: () => {},
    last(kind) {
      const all = kind ? page.sent.filter((m) => m.kind === kind) : page.sent;
      return all[all.length - 1];
    },
    moves: new Map(),
    cancelled: 0,
    took: [],
    root: null,
  };
  const attach = Element.prototype.attachShadow;
  Element.prototype.attachShadow = function (init) {
    const root = attach.call(this, init);
    if (this.localName === "vicent-pick") page.root = root;
    return root;
  };
  const parent = { postMessage: (m: { vicentPick: Msg }) => page.sent.push(m.vicentPick) };
  const onMessage: ((e: unknown) => void)[] = [];
  const own: Record<string, unknown> = {};
  Element.prototype.getBoundingClientRect = function () {
    return rectOf(this) as DOMRect;
  };
  // What a neighbour is slid by, as the selector animates it.
  (Element.prototype as any).animate = function (frames: Record<string, string>[], opts: { duration: number }) {
    const to = frames[frames.length - 1];
    if (to.transform) {
      page.moves.set(this, to.transform);
      page.took.push(opts.duration);
    }
    return { cancel: () => page.cancelled++ };
  };
  document.elementFromPoint = (x: number, y: number) => {
    let hit: Element | null = null;
    document.body.querySelectorAll("[data-r]").forEach((el) => {
      const r = rectOf(el);
      if (x >= r.left && x < r.right && y >= r.top && y < r.bottom) hit = el; // the last in the page is the deepest
    });
    return hit ?? document.body;
  };
  const win = new Proxy(window, {
    get(t, k: string) {
      if (k === "parent") return parent;
      if (k in own) return own[k];
      if (k === "addEventListener")
        return (type: string, f: (e: unknown) => void, o?: unknown) => (type === "message" ? onMessage.push(f) : t.addEventListener(type, f as EventListener, o as AddEventListenerOptions));
      const v = (t as any)[k];
      return typeof v === "function" && !/^[A-Z]/.test(k) ? v.bind(t) : v;
    },
    defineProperty(_t, k: string, d) {
      own[k] = d.value;
      return true;
    },
  });
  new Function("window", source)(win);
  page.cmd = (c) => onMessage.forEach((f) => f({ source: parent, origin: "http://ui", data: { vicentPick: c } }));
  page.cmd({ cmd: "on" });
  running = page;
  return page;
}

const click = (el: Element | null, shiftKey = false) => el!.dispatchEvent(new MouseEvent("click", { bubbles: true, cancelable: true, shiftKey }));
const key = (k: string) => window.dispatchEvent(new KeyboardEvent("keydown", { key: k, bubbles: true, cancelable: true }));
const pointer = (type: string, x: number, y: number) =>
  window.dispatchEvent(Object.assign(new MouseEvent(type, { bubbles: true, cancelable: true, clientX: x, clientY: y, button: 0 }), { pointerType: "mouse", isPrimary: true }));
const $ = (sel: string) => document.querySelector(sel);
const frame = () => new Promise((r) => requestAnimationFrame(() => r(null)));

describe("names", () => {
  it("calls elements what a person would", () => {
    const p = boot(`
      <button id="b" class="relative rounded-control">Create task</button>
      <h1 id="t">My tasks</h1>
      <img id="i" alt="Team photo" src="x.png">
      <a id="a" href="#">See all</a>
      <input id="s" placeholder="Search tasks">
      <input id="c" type="checkbox">
      <label for="e">Email</label><input id="e" type="email">
      <div id="card" class="task-card"><h3>Buy milk</h3><p>Today</p></div>
      <div id="row" class="flex" style="display:flex"><span>a</span><span>b</span></div>
      <div id="txt" class="text-sm">3 tasks left</div>
      <div id="grp"><p>x</p></div>
      <ul id="l"><li id="li">Milk</li></ul>
      <div id="rb" role="button" aria-label="Close"></div>
      <svg id="v" data-r="0,0,16,16"></svg>
      <nav id="n"><a href="#">Home</a></nav>`);
    const name = (sel: string) => {
      click($(sel));
      return p.last("select").els[0].label;
    };
    expect(name("#b")).toBe("Button · Create task");
    expect(name("#t")).toBe("Title · My tasks");
    expect(name("#i")).toBe("Image · Team photo");
    expect(name("#a")).toBe("Link · See all");
    expect(name("#s")).toBe("Text field · Search tasks");
    expect(name("#c")).toBe("Checkbox");
    expect(name("#e")).toBe("Email field · Email");
    expect(name("#card")).toBe("Card · Buy milk");
    expect(name("#row")).toBe("Row");
    expect(name("#txt")).toBe("Text · 3 tasks left");
    expect(name("#grp")).toBe("Group");
    expect(name("#l")).toBe("List");
    expect(name("#li")).toBe("List item · Milk");
    expect(name("#rb")).toBe("Button · Close");
    expect(name("#v")).toBe("Icon");
    expect(name("#n")).toBe("Navigation");
    // Never the tag and its classes.
    for (const m of p.sent.filter((x) => x.kind === "select")) expect(m.els[0].label).not.toMatch(/[.#<]|rounded|flex/);
  });

  it("names a component's outermost element after the component", () => {
    const p = boot(`<ul><li id="x"><div id="in"><h3>Buy milk</h3></div></li></ul>`);
    const li = $("#x") as any;
    function TaskCard() {}
    li.__reactFiber$abc = { type: "li", return: { type: TaskCard, return: { type: "ul" } } };
    (li.firstElementChild as any).__reactFiber$abc = { type: "div", return: li.__reactFiber$abc };
    click(li);
    expect(p.last("select").els[0].label).toBe("Task card · Buy milk");
    // What is inside it is not the component.
    click($("#in"));
    expect(p.last("select").els[0].label).toBe("Group");
  });

  it("gives the words of an element that holds only words", () => {
    const p = boot(`<p id="a">Hello   there</p><p id="b">Hello <b>you</b></p>`);
    click($("#a"));
    expect(p.last("select").els[0].words).toBe("Hello there");
    click($("#b"));
    expect(p.last("select").els[0].words).toBeUndefined();
  });
});

describe("what the pointer is on", () => {
  const html = `<main id="m" data-r="0,0,400,400"><h1 id="t" data-r="20,40,200,30">Tasks</h1><p id="p" data-r="20,100,200,30">Medium</p></main>`;
  const shown = (p: Page, cls: string) => (p.root!.querySelector(cls) as HTMLElement).style.display !== "none";
  const out = () => window.dispatchEvent(Object.assign(new MouseEvent("pointerout", { bubbles: true, relatedTarget: null }), { pointerType: "mouse" }));

  it("is outlined and named, until the pointer leaves the frame", () => {
    const p = boot(html);
    pointer("pointermove", 30, 110);
    expect(shown(p, ".h")).toBe(true);
    expect(p.root!.querySelector(".lh")!.textContent).toBe("Text · Medium");
    out();
    expect(shown(p, ".h")).toBe(false);
    expect(shown(p, ".lh")).toBe(false);
  });

  it("does not come back when the page changes after the pointer left", async () => {
    const p = boot(html);
    pointer("pointermove", 30, 110);
    out();
    $("#p")!.textContent = "Large"; // a change applied from the panel
    await frame();
    await frame();
    expect(shown(p, ".h")).toBe(false);
    expect(shown(p, ".lh")).toBe(false);
  });

  it("goes when the UI says the pointer is elsewhere, and what is picked stays", () => {
    const p = boot(html);
    click($("#t"));
    pointer("pointermove", 30, 110);
    expect(shown(p, ".lh")).toBe(true);
    p.cmd({ cmd: "leave" });
    expect(shown(p, ".h")).toBe(false);
    expect(shown(p, ".lh")).toBe(false);
    expect(shown(p, ".ls")).toBe(true);
    expect(p.root!.querySelector(".ls")!.textContent).toBe("Title · Tasks");
  });

  it("is not named over the name of what is picked", () => {
    const p = boot(`<section id="s" data-r="20,40,300,200"><div id="d" data-r="20,40,300,60">Inside</div></section>`);
    click($("#s"));
    pointer("pointermove", 30, 50); // its first child, at the same corner
    expect(shown(p, ".h")).toBe(true);
    expect(shown(p, ".lh")).toBe(false);
    expect(shown(p, ".ls")).toBe(true);
  });

  it("is gone when Select is turned off", () => {
    const p = boot(html);
    pointer("pointermove", 30, 110);
    p.cmd({ cmd: "off" });
    expect(document.querySelector("vicent-pick")).toBeNull();
  });
});

describe("the hierarchy", () => {
  const html = `<main id="m"><header id="h"><h1 id="t">Tasks</h1><img id="i" alt="Me"></header><ul id="l"><li id="one">One</li><li id="two">Two</li></ul></main>`;

  it("tells the path and walks it, coming back down the way it went up", () => {
    const p = boot(html);
    click($("#t"));
    let m = p.last("select");
    expect(m.path).toEqual(["Page", "Main area", "Header", "Title · Tasks"]);
    expect(m.kids).toBe(0);
    p.cmd({ cmd: "go", to: "next" });
    expect(p.last("select").els[0].label).toBe("Image · Me");
    p.cmd({ cmd: "go", to: "parent" });
    m = p.last("select");
    expect(m.els[0].label).toBe("Header");
    expect(m.kids).toBe(2);
    p.cmd({ cmd: "go", to: "child" }); // back to the image it came from, not the first child
    expect(p.last("select").els[0].label).toBe("Image · Me");
    p.cmd({ cmd: "go", to: 2 }); // two levels up, as a click in the path
    expect(p.last("select").els[0].label).toBe("Main area");
    p.cmd({ cmd: "go", to: "child" });
    p.cmd({ cmd: "go", to: "child" });
    expect(p.last("select").els[0].label).toBe("Image · Me");
    p.cmd({ cmd: "go", to: "prev" });
    p.cmd({ cmd: "go", to: "parent" });
    p.cmd({ cmd: "go", to: "next" });
    p.cmd({ cmd: "go", to: "child" }); // a new branch: its first child
    expect(p.last("select").els[0].label).toBe("List item · One");
    const n = p.sent.length;
    p.cmd({ cmd: "go", to: "prev" }); // there is none: nothing changes
    expect(p.sent.length).toBe(n);
  });

  it("works from the keyboard", () => {
    const p = boot(html);
    key("ArrowDown"); // nothing picked yet: the first thing worth picking
    expect(p.last("select").els[0].label).toBe("Main area");
    key("ArrowDown");
    key("ArrowRight");
    expect(p.last("select").els[0].label).toBe("List");
    key("ArrowUp");
    expect(p.last("select").els[0].label).toBe("Main area");
    key("Enter");
    expect(p.last().kind).toBe("focus");
    key("Escape");
    expect(p.last().kind).toBe("cancel");
    key("Escape"); // with nothing picked, Esc leaves Select
    expect(p.last().kind).toBe("exit");
  });
});

describe("several elements", () => {
  it("adds and removes with Shift+click, and with taps in add mode", () => {
    const p = boot(`<button id="a">A</button><button id="b">B</button><button id="c">C</button>`);
    click($("#a"));
    click($("#b"), true);
    click($("#c"), true);
    let m = p.last("select");
    expect(m.els.map((e: any) => e.label)).toEqual(["Button · A", "Button · B", "Button · C"]);
    expect(m.path).toEqual([]);
    click($("#b"), true); // again: it leaves the selection
    expect(p.last("select").els.map((e: any) => e.label)).toEqual(["Button · A", "Button · C"]);
    p.cmd({ cmd: "drop", index: 0 });
    m = p.last("select");
    expect(m.els.map((e: any) => e.label)).toEqual(["Button · C"]);
    expect(m.path.length).toBeGreaterThan(0);
    p.cmd({ cmd: "more", on: true }); // touch has no Shift
    click($("#a"));
    expect(p.last("select").els.length).toBe(2);
    p.cmd({ cmd: "more", on: false });
    click($("#b"));
    expect(p.last("select").els.map((e: any) => e.label)).toEqual(["Button · B"]);
    p.cmd({ cmd: "clear" });
    click($("#b"), true);
    click($("#b"), true); // the last one out: nothing is picked
    expect(p.last().kind).toBe("cancel");
  });
});

describe("a move", () => {
  // Three cards, 30 tall, 10 apart, and a row of two buttons under them.
  const html = `
    <ul id="list" data-r="0,0,200,110">
      <li id="one" data-r="0,0,200,30"><h3 id="h1" data-r="10,5,100,20">One</h3></li>
      <li id="two" data-r="0,40,200,30"><h3 id="h2" data-r="10,45,100,20">Two</h3></li>
      <li id="three" data-r="0,80,200,30"><h3 id="h3" data-r="10,85,100,20">Three</h3></li>
    </ul>
    <div id="row" data-r="0,120,200,30" style="display:flex">
      <button id="save" data-r="0,120,80,30">Save</button><button id="cancel" data-r="90,120,80,30">Cancel</button>
    </div>`;

  it("moves the card grabbed by its title, and its neighbours make room", async () => {
    const p = boot(html);
    pointer("pointerdown", 20, 90); // on the third card's title
    pointer("pointermove", 20, 70);
    pointer("pointermove", 20, 8); // over the first card
    // The two cards in the way slide down by a card and a gap; nothing else moves.
    expect(p.moves.get($("#one")!)).toBe("translate(0px,40px)");
    expect(p.moves.get($("#two")!)).toBe("translate(0px,40px)");
    expect(p.moves.has($("#h1")!)).toBe(false);
    pointer("pointermove", 20, 50); // back down, between the first and the second
    expect(p.moves.get($("#one")!)).toBe("translate(0px,0px)");
    expect(p.moves.get($("#two")!)).toBe("translate(0px,40px)");
    pointer("pointerup", 20, 50);
    const m = p.last("move");
    expect(m.el.label).toBe("List item · Three");
    expect(m.target.label).toBe("List item · Two");
    expect(m.where).toBe("before");
    expect(m.rect).toEqual({ x: 0, y: 40, w: 200, h: 30 }); // the slot it settles in
    // The page's own elements were never touched.
    expect($("#list")!.children[2].id).toBe("three");
    expect($("#two")!.getAttribute("style")).toBeNull();
    // Sent, then applied or dropped: the room made is given back.
    p.cmd({ cmd: "sent" });
    p.cmd({ cmd: "clear" });
    expect(p.cancelled).toBeGreaterThan(0);
    await frame();
  });

  it("makes room at once for a person who asked for less motion", () => {
    const calm = (on: boolean) => ((window as any).matchMedia = () => ({ matches: on }));
    try {
      calm(false);
      let p = boot(html);
      pointer("pointerdown", 20, 90);
      pointer("pointermove", 20, 70);
      pointer("pointermove", 20, 8);
      expect(p.took.some((ms) => ms > 0)).toBe(true);
      pointer("pointerup", 20, 8);
      calm(true);
      p = boot(html);
      pointer("pointerdown", 20, 90);
      pointer("pointermove", 20, 70);
      pointer("pointermove", 20, 8);
      expect(p.moves.get($("#one")!)).toBe("translate(0px,40px)");
      expect(p.took.every((ms) => ms === 0)).toBe(true);
      pointer("pointerup", 20, 8);
    } finally {
      delete (window as any).matchMedia;
    }
  });

  it("moves along a row, and to the end", () => {
    const p = boot(html);
    pointer("pointerdown", 20, 130); // Save
    pointer("pointermove", 60, 130);
    pointer("pointermove", 160, 130); // past the middle of Cancel
    expect(p.moves.get($("#cancel")!)).toBe("translate(-90px,0px)");
    pointer("pointerup", 160, 130);
    const m = p.last("move");
    expect([m.el.label, m.where, m.target.label]).toEqual(["Button · Save", "after", "Button · Cancel"]);
    expect(m.rect).toEqual({ x: 90, y: 120, w: 80, h: 30 });
  });

  it("takes a selected element out of its container, among things like it", () => {
    const p = boot(html);
    click($("#h3")); // the title itself is picked: it is what moves
    pointer("pointerdown", 20, 90);
    pointer("pointermove", 20, 70);
    pointer("pointermove", 20, 50); // over the second card's title
    pointer("pointerup", 20, 50);
    const m = p.last("move");
    expect(m.el.label).toBe("Heading · Three");
    expect([m.where, m.target.label]).toEqual(["before", "Heading · Two"]);
  });

  it("put back where it was, it is only selected", () => {
    const p = boot(html);
    pointer("pointerdown", 20, 50);
    pointer("pointermove", 20, 60);
    pointer("pointerup", 20, 60);
    expect(p.last().kind).toBe("select");
    expect(p.last().els[0].label).toBe("List item · Two");
    expect(p.sent.some((m) => m.kind === "move")).toBe(false);
  });
});

// Vicent's Select (internal/preview/preview.go puts it into every page shown
// in a frame). It does nothing until the UI sends "on": then a click selects
// an element, Shift+click selects several, the arrow keys walk the page's
// hierarchy, and a drag moves an element. What was picked goes to the UI,
// which asks the person what to change. It answers only the frame's parent
// (frame-ancestors makes that Vicent's UI).
//
// It began as Brine's selector (saltbe-dev/brine, internal/preview/pick.js at
// f54b5da, same maintainer, AGPL-3.0) and grew what a design tool needs:
// names a person reads ("Button · Create task"), the hierarchy, several
// elements at once, and a move that shows where things would end up.
//
// It never changes the site's own elements: the page belongs to its framework
// (React, Vue, Svelte…), which would reconcile against a DOM it did not make
// and show the wrong thing after the next update. Everything it draws is in
// an overlay of its own. A move is shown the same way: a copy of the element
// follows the pointer, and the neighbours make room through animations
// (Element.animate), which change no attribute and end without a trace.
(function () {
  "use strict";
  var me = document.currentScript;
  if (me && me.parentNode) me.parentNode.removeChild(me); // out of the way of hydration
  var win = window;
  if (win.parent === win) return;
  try {
    if (win.__vicentPick) return;
    Object.defineProperty(win, "__vicentPick", { value: true });
  } catch (e) {
    return;
  }

  var MAX = 2147483647;
  var DRAG_PX = 6;
  var HOLD_MS = 350;
  var TOUCH_SLOP = 10;
  var GHOST_NODES = 150; // a larger element is shown as a plain box
  var MAX_PICKED = 12;
  var MAX_PATH = 12;
  var EDGE = 10; // this close to a container's edge, a drop goes next to it, not into it
  var EASE = "cubic-bezier(.2,0,0,1)";
  var VOID =
    /^(area|base|br|col|embed|hr|img|input|link|meta|source|track|wbr|textarea|select|svg|video|audio|canvas|iframe)$/;
  var SKIP = /^(script|style|link|meta|base|template|noscript|slot|title|head)$/;
  var ATTRS = ["href", "src", "alt", "aria-label", "role", "data-testid", "name", "type", "placeholder"];
  var STYLES = ["color", "background-color", "font-size", "font-weight", "padding", "margin", "border-radius", "display", "gap"]; // prettier-ignore

  var on = false;
  var uiOrigin = null;
  var host, ui; // overlay: a shadow root of our own
  var hover = null;
  var picked = []; // [{el, sel}]: sel finds it again after the framework replaces it
  var trail = []; // the children left behind going up, to come back down the same way
  var more = false; // a tap adds to the selection (touch has no Shift)
  var peek = null; // an ancestor pointed at in the UI's path
  var press = null; // {x, y, el, touch, armed, dragging, timer, ghost, dx, dy}
  var drop = null; // {parent, index, target, where}: where the dragged element would go
  var justDragged = false;
  var pending = null; // a move shown: {el, sel, target, tsel, where, ghost, stale, sent}
  var waiting = null; // a move sent: {el, parent, places, was}, until the page changes there
  var lay = null; // the room made for the move shown: {natural, shifts, hide, slot, bar}
  var point = null; // the pointer's last place, to find what is under it after a change
  var observer = null; // MutationObserver: the page changed
  var sizes = null; // ResizeObserver: what is drawn changed size
  var sized = [];
  var frame = 0; // a redraw is scheduled
  var lastRect = "";
  var lastTold = ""; // the names of what the UI was told is picked

  function send(m) {
    if (!uiOrigin) return;
    try {
      win.parent.postMessage({ vicentPick: m }, uiOrigin);
    } catch (e) {
      /* the parent went away */
    }
  }

  win.addEventListener("message", function (e) {
    if (e.source !== win.parent || !e.data || typeof e.data !== "object") return;
    var c = e.data.vicentPick;
    if (!c || typeof c !== "object" || typeof c.cmd !== "string") return;
    uiOrigin = e.origin;
    if (c.cmd === "on") {
      start();
      send({ kind: "ready" });
    } else if (c.cmd === "off") stop();
    else if (!on) return;
    else if (c.cmd === "clear") clearSelection();
    else if (c.cmd === "undo") clearSelection();
    else if (c.cmd === "sent") sent();
    else if (c.cmd === "go") go(c.to);
    else if (c.cmd === "first") first();
    else if (c.cmd === "more") more = !!c.on;
    else if (c.cmd === "drop") unpick(c.index);
    else if (c.cmd === "leave") leave();
    else if (c.cmd === "peek") {
      peek = typeof c.up === "number" && primary() ? above(primary(), c.up) : null;
      draw();
    }
  });

  // --- turning on and off

  var listeners = [
    ["pointermove", onMove, { capture: true, passive: true }],
    ["pointerdown", onDown, true],
    ["pointerup", onUp, true],
    ["pointercancel", cancelPress, true],
    ["pointerout", onOut, { capture: true, passive: true }],
    ["mouseout", onOut, { capture: true, passive: true }],
    ["blur", onBlur, false],
    ["mousedown", block, true],
    ["mouseup", block, true],
    ["click", onClick, true],
    ["dblclick", block, true],
    ["auxclick", block, true],
    ["contextmenu", block, true],
    ["submit", block, true],
    ["dragstart", block, true],
    ["touchstart", onTouchStart, { capture: true, passive: true }],
    ["touchmove", onTouchMove, { capture: true, passive: false }],
    ["touchend", onTouchEnd, { capture: true, passive: false }],
    ["touchcancel", cancelPress, true],
    ["keydown", onKey, true],
    ["scroll", later, { capture: true, passive: true }],
    ["resize", later, { passive: true }],
    ["transitionend", later, { capture: true, passive: true }],
    ["animationend", later, { capture: true, passive: true }],
    ["load", later, { capture: true, passive: true }], // images and fonts take their size
    ["pagehide", stop, false],
  ];

  function start() {
    if (on) return;
    on = true;
    for (var i = 0; i < listeners.length; i++) win.addEventListener(listeners[i][0], listeners[i][1], listeners[i][2]);
    try {
      observer = new MutationObserver(changed);
      observer.observe(document.documentElement, { childList: true, subtree: true, attributes: true, characterData: true }); // prettier-ignore
    } catch (e) {
      observer = null;
    }
    try {
      sizes = new ResizeObserver(later);
    } catch (e) {
      sizes = null;
    }
    draw();
  }

  function stop() {
    if (!on) return;
    on = false;
    for (var i = 0; i < listeners.length; i++)
      win.removeEventListener(listeners[i][0], listeners[i][1], listeners[i][2]);
    if (observer) observer.disconnect();
    if (sizes) sizes.disconnect();
    observer = sizes = null;
    sized = [];
    if (frame) cancelAnimationFrame(frame);
    frame = 0;
    cancelPress();
    endLayout();
    hover = drop = pending = waiting = point = peek = null;
    picked = [];
    trail = [];
    more = false;
    lastRect = "";
    if (host && host.parentNode) host.parentNode.removeChild(host);
  }

  // clearSelection: nothing is picked and no move is shown. The page itself
  // was never changed.
  function clearSelection() {
    picked = [];
    trail = [];
    drop = pending = waiting = peek = null;
    cancelPress();
    endLayout();
    draw();
  }

  // sent: the move went to the agent. It stays shown, and "applied" goes to
  // the UI when the page changes around the element (the agent's edit
  // reached it): then the page itself shows the new order.
  function sent() {
    var p = pending;
    picked = [];
    trail = [];
    waiting = null;
    if (!p) {
      draw();
      return;
    }
    var el = alive(p.el, p.sel);
    if (!el) {
      pending = null;
      endLayout();
      draw();
      return;
    }
    p.sent = true;
    var t = alive(p.target, p.tsel);
    var places = [el.parentNode];
    if (t && t.parentNode !== el.parentNode && p.where !== "inside") places.push(t.parentNode);
    if (t && p.where === "inside") places.push(t);
    waiting = { el: el, parent: el.parentNode, places: places, was: signature(places) };
    draw();
  }

  // --- following the page as it changes (an update of the dev server, a
  // state change, a font that loads)

  function changed(records) {
    if (pending && pending.el && !pending.stale) {
      for (var i = 0; i < records.length; i++) {
        if (pending.el.contains(records[i].target)) {
          pending.stale = true; // the copy no longer looks like it
          break;
        }
      }
    }
    later();
  }

  function later() {
    if (!on || frame) return;
    frame = requestAnimationFrame(function () {
      frame = 0;
      refresh();
    });
  }

  // refresh: what is drawn follows the page. An element the framework
  // replaced is found again where it can be; what is under the pointer is
  // looked up again.
  function refresh() {
    if (!on) return;
    if (waiting) {
      var w = waiting;
      if (!w.el.isConnected || w.el.parentNode !== w.parent || signature(w.places) !== w.was) {
        waiting = null;
        if (pending && pending.sent) {
          pending = null;
          endLayout();
        }
        send({ kind: "applied" });
      }
    }
    var kept = [];
    for (var i = 0; i < picked.length; i++) {
      var s = alive(picked[i].el, picked[i].sel);
      if (s) {
        picked[i].el = s;
        kept.push(picked[i]);
      }
    }
    if (kept.length !== picked.length) {
      picked = kept;
      trail = [];
      if (!picked.length && !pending) send({ kind: "cancel" });
    }
    // The page changed what is picked (new words, after an edit): the UI
    // shows it as it is now.
    if (picked.length && !pending && !press && told() !== lastTold) tell();
    if (pending) {
      var el = alive(pending.el, pending.sel);
      var t = alive(pending.target, pending.tsel);
      if (el !== pending.el) pending.stale = true;
      pending.el = el;
      pending.target = t;
      if (el && pending.stale) {
        pending.ghost = ghostOf(el);
        pending.stale = false;
      }
      // The page moved or changed: the room for the move is made again.
      endLayout();
      if (el && t) layoutPending(true);
    } else if (press && press.dragging) {
      endLayout();
      beginLayout(press.el);
      drop = dropAt(point ? point.x : press.x, point ? point.y : press.y, press.el);
      arrange(press.el, drop, true);
    }
    if (peek && !peek.isConnected) peek = null;
    if (!press && point) hover = at(point.x, point.y);
    else if (hover && !hover.isConnected) hover = null;
    draw();
  }

  // signature: what the children of the places look like. A framework may
  // apply a new order by moving elements or by rewriting them where they are
  // (React without keys does that), so it is their content that tells.
  function signature(places) {
    var s = "";
    for (var i = 0; i < places.length; i++) {
      var p = places[i];
      if (!p || !p.isConnected) return "gone" + i;
      for (var c = p.firstElementChild; c; c = c.nextElementSibling)
        s += "<" + c.tagName + ">" + cut(c.textContent, 200) + (c.getAttribute("href") || "") + "\u0000";
      s += "\u0001";
    }
    return s;
  }

  // alive: el if it is still in the page, else what sel finds now (the same
  // kind of element), else null.
  function alive(el, sel) {
    if (!el) return null;
    if (el.isConnected) return el;
    if (!sel) return null;
    try {
      var n = document.querySelector(sel);
      return n && n.tagName === el.tagName && pickable(n) ? n : null;
    } catch (e) {
      return null;
    }
  }

  // --- events

  function block(e) {
    e.preventDefault();
    e.stopPropagation();
    e.stopImmediatePropagation();
  }

  function pickable(el) {
    if (!el || el.nodeType !== 1 || el === document.documentElement || el === host) return null;
    return el;
  }

  function at(x, y) {
    return pickable(document.elementFromPoint ? document.elementFromPoint(x, y) : null);
  }

  function primary() {
    return picked.length ? picked[picked.length - 1].el : null;
  }

  function onMove(e) {
    if (e.pointerType === "touch") return; // touch has its own events
    point = { x: e.clientX, y: e.clientY };
    if (press && !press.touch) {
      if (!press.dragging && dist(press, e) > DRAG_PX) startDrag(press);
      if (press.dragging) {
        dragTo(e.clientX, e.clientY);
        return;
      }
    }
    var el = at(e.clientX, e.clientY);
    if (el !== hover) {
      hover = el;
      draw();
    }
  }

  // The pointer left the frame's page (for the canvas, another frame, the
  // panel): nothing here is pointed at any more.
  function onOut(e) {
    if (e.relatedTarget || (e.pointerType && e.pointerType === "touch")) return;
    leave();
  }

  function onBlur(e) {
    if (e.target === win && !press) leave();
  }

  // leave: nothing is under the pointer until it moves here again. What is
  // picked stays picked.
  function leave() {
    if (press && press.dragging) return;
    point = null;
    if (!hover) return;
    hover = null;
    draw();
  }

  function onDown(e) {
    block(e);
    justDragged = false;
    if (e.pointerType === "touch" || e.button !== 0 || !e.isPrimary) return;
    var el = at(e.clientX, e.clientY);
    if (el) press = { x: e.clientX, y: e.clientY, el: el, touch: false, dragging: false };
  }

  function onUp(e) {
    block(e);
    if (e.pointerType === "touch") return;
    if (press && press.dragging) {
      finishDrag();
      justDragged = true;
    }
    press = null;
  }

  function onClick(e) {
    block(e);
    if (justDragged) {
      justDragged = false;
      return;
    }
    var el = pickable(e.target) || at(e.clientX, e.clientY);
    if (el) choose(el, e.shiftKey || e.metaKey || e.ctrlKey || more);
  }

  function onTouchStart(e) {
    cancelPress();
    if (e.touches.length !== 1) return;
    var t = e.touches[0];
    var el = at(t.clientX, t.clientY);
    if (!el) return;
    var p = { x: t.clientX, y: t.clientY, el: el, touch: true, armed: false, dragging: false };
    p.timer = setTimeout(function () {
      if (press !== p) return;
      p.armed = true;
      p.el = unit(el);
      hover = p.el; // held: it shows what would move
      draw();
    }, HOLD_MS);
    press = p;
  }

  function onTouchMove(e) {
    if (!press || !press.touch) return;
    var t = e.touches[0];
    if (!t) return;
    if (!press.armed) {
      // Moving before the hold: the page scrolls as usual.
      if (dist(press, t) > TOUCH_SLOP) cancelPress();
      return;
    }
    e.preventDefault();
    point = { x: t.clientX, y: t.clientY };
    if (!press.dragging && dist(press, t) > DRAG_PX) startDrag(press);
    if (press.dragging) dragTo(t.clientX, t.clientY);
  }

  function onTouchEnd(e) {
    if (!press || !press.touch) return;
    var p = press;
    if (p.timer) clearTimeout(p.timer);
    if (!p.armed) {
      press = null; // a tap: the click that follows selects
      return;
    }
    e.preventDefault(); // no click after a hold
    hover = null;
    if (p.dragging) finishDrag();
    else choose(p.el, more);
    press = null;
  }

  function cancelPress() {
    var dragging = press && press.dragging;
    if (press && press.timer) clearTimeout(press.timer);
    press = null;
    if (dragging) {
      drop = null;
      if (!pending) endLayout();
      draw();
    }
  }

  // Keys, when the frame has the focus: Esc drops what is picked (then leaves
  // Select), the arrows walk the hierarchy, Enter goes to the request.
  function onKey(e) {
    if (e.metaKey || e.ctrlKey) return;
    var k = e.key;
    if (k === "Escape") {
      block(e);
      if (press) {
        cancelPress();
        return;
      }
      if (picked.length || pending) {
        clearSelection();
        send({ kind: "cancel" });
      } else send({ kind: "exit" });
      return;
    }
    var to = { ArrowUp: "parent", ArrowDown: "child", ArrowLeft: "prev", ArrowRight: "next" }[k];
    if (to) {
      block(e);
      if (primary()) go(to);
      else first();
    } else if (k === "Enter") {
      block(e);
      if (primary() || pending) send({ kind: "focus" });
      else first();
    }
  }

  function dist(a, b) {
    return Math.abs(a.x - b.clientX) + Math.abs(a.y - b.clientY);
  }

  // --- selecting

  // choose: el is the selection, or with add joins it (or leaves it).
  function choose(el, add) {
    if (pending) {
      pending = waiting = null;
      endLayout();
    }
    trail = [];
    var i = -1;
    for (var k = 0; k < picked.length; k++) if (picked[k].el === el) i = k;
    if (!add) picked = [{ el: el, sel: "" }];
    else if (i >= 0) picked.splice(i, 1);
    else if (picked.length < MAX_PICKED) picked.push({ el: el, sel: "" });
    tell();
  }

  function unpick(i) {
    if (typeof i !== "number" || i < 0 || i >= picked.length) return;
    picked.splice(i, 1);
    trail = [];
    tell();
  }

  function told() {
    var s = "";
    for (var i = 0; i < picked.length; i++) s += nameOf(picked[i].el) + "\u0000";
    return s;
  }

  // tell: the selection goes to the UI.
  function tell() {
    draw();
    lastTold = told();
    if (!picked.length) {
      send({ kind: "cancel" });
      return;
    }
    var els = [];
    for (var i = 0; i < picked.length; i++) {
      var d = describe(picked[i].el);
      picked[i].sel = d.selector || "";
      els.push(d);
    }
    var el = primary();
    var path = [];
    if (picked.length === 1) {
      for (var n = el; n && n.nodeType === 1 && n !== document.documentElement && path.length < MAX_PATH; n = n.parentElement)
        path.unshift(nameOf(n));
    }
    lastRect = key(box(el.getBoundingClientRect()));
    send({ kind: "select", els: els, path: path, kids: kids(el).length, page: page(), rect: box(el.getBoundingClientRect()) }); // prettier-ignore
  }

  function shown(el) {
    if (el === host || SKIP.test(el.localName)) return false;
    var r = el.getBoundingClientRect();
    return r.width > 0 && r.height > 0;
  }

  function kids(el) {
    var out = [];
    for (var c = el.firstElementChild; c; c = c.nextElementSibling) if (shown(c)) out.push(c);
    return out;
  }

  function above(el, up) {
    var n = el;
    for (var i = 0; i < up && n.parentElement && n.parentElement !== document.documentElement; i++) n = n.parentElement;
    return n;
  }

  // go: the selection moves along the hierarchy: to the parent, to a child
  // (the one it came up from, else the first), to the next or the previous
  // sibling, or up some levels.
  function go(to) {
    var el = primary();
    if (!el) return;
    var next = null;
    if (to === "parent" || typeof to === "number") {
      var up = to === "parent" ? 1 : Math.max(0, Math.min(to, 40));
      next = el;
      for (var i = 0; i < up; i++) {
        var p = next.parentElement;
        if (!p || p === document.documentElement) break;
        trail.push(next);
        next = p;
      }
    } else if (to === "child") {
      var back = trail.pop();
      if (back && back.isConnected && back.parentElement === el) next = back;
      else {
        trail = [];
        next = kids(el)[0] || null;
      }
    } else if (to === "prev" || to === "next") {
      var all = el.parentElement ? kids(el.parentElement) : [];
      var at = all.indexOf(el);
      next = at < 0 ? null : all[at + (to === "next" ? 1 : -1)] || null;
      if (next) trail = [];
    }
    if (!next || next === el) return;
    peek = null;
    picked = [{ el: next, sel: "" }];
    try {
      next.scrollIntoView({ block: "nearest", inline: "nearest" });
    } catch (e) {
      /* an old browser */
    }
    tell();
  }

  // first: the first element worth selecting, for someone without a pointer:
  // past the wrappers that hold one thing only.
  function first() {
    var el = document.body;
    if (!el) return;
    for (var i = 0; i < 8; i++) {
      var k = kids(el);
      if (k.length !== 1) break;
      el = k[0];
    }
    if (el === document.body && !kids(el).length) return;
    picked = [{ el: el, sel: "" }];
    trail = [];
    tell();
  }

  // --- names a person reads

  var KINDS = {
    a: "Link", button: "Button", h1: "Title", h2: "Heading", h3: "Heading", h4: "Heading", h5: "Heading", h6: "Heading",
    p: "Text", span: "Text", strong: "Text", em: "Text", b: "Text", i: "Text", small: "Text", time: "Text", mark: "Text",
    img: "Image", picture: "Image", video: "Video", audio: "Audio", canvas: "Canvas", iframe: "Embedded page",
    textarea: "Text area", select: "Dropdown", label: "Label", ul: "List", ol: "List", li: "List item",
    nav: "Navigation", header: "Header", footer: "Footer", main: "Main area", section: "Section", article: "Article",
    aside: "Sidebar", form: "Form", table: "Table", thead: "Table head", tbody: "Table body", tr: "Row", td: "Cell",
    th: "Cell", hr: "Divider", blockquote: "Quote", code: "Code", pre: "Code", figure: "Figure", figcaption: "Caption",
    dialog: "Dialog", body: "Page", details: "Details", summary: "Summary", progress: "Progress bar", meter: "Meter",
    fieldset: "Field group", legend: "Caption", dl: "List", dt: "Label", dd: "Text",
  }; // prettier-ignore
  var ROLES = {
    button: "Button", link: "Link", checkbox: "Checkbox", radio: "Radio button", switch: "Switch", tab: "Tab",
    tablist: "Tabs", tabpanel: "Tab panel", dialog: "Dialog", alertdialog: "Dialog", navigation: "Navigation",
    img: "Image", list: "List", listitem: "List item", heading: "Heading", textbox: "Text field",
    searchbox: "Search field", slider: "Slider", menu: "Menu", menuitem: "Menu item", banner: "Header",
    contentinfo: "Footer", main: "Main area", alert: "Alert", status: "Status", progressbar: "Progress bar",
    separator: "Divider", tooltip: "Tooltip", toolbar: "Toolbar", combobox: "Dropdown", option: "Option",
    search: "Search", form: "Form", article: "Article", region: "Section",
  }; // prettier-ignore
  var INPUTS = {
    checkbox: "Checkbox", radio: "Radio button", range: "Slider", file: "File field", submit: "Button",
    button: "Button", reset: "Button", image: "Button", color: "Color field", date: "Date field", time: "Time field",
    "datetime-local": "Date field", search: "Search field", password: "Password field", email: "Email field",
    number: "Number field", tel: "Phone field", url: "Link field",
  }; // prettier-ignore
  // A word at the start or the end of a class name ("task-card", "btn-primary").
  var HINTS = [
    [/^(card|tile|panel)$/, "Card"], [/^(modal|dialog|sheet|popover)$/, "Dialog"], [/^(badge|chip|tag|pill)$/, "Badge"],
    [/^avatar$/, "Avatar"], [/^(toolbar|topbar|navbar|appbar)$/, "Toolbar"], [/^(tabbar|tabs)$/, "Tabs"],
    [/^(sidebar|drawer)$/, "Sidebar"], [/^(hero|banner)$/, "Banner"], [/^(toast|snackbar|alert)$/, "Alert"],
    [/^(divider|separator)$/, "Divider"], [/^(btn|button)$/, "Button"], [/^grid$/, "Grid"],
  ]; // prettier-ignore
  // Kinds whose own words name them.
  var WORDY = /^(Button|Link|Title|Heading|Text|Label|Badge|Tab|Menu item|Option|Summary|Caption|Cell|Quote|Alert|Status)$/;
  // Kinds that are only layout: the heading inside them is not their name.
  var LAYOUT = /^(Page|Group|Row|Column|Grid|Main area|Header|Footer|Navigation|List|Table|Table head|Table body|Toolbar|Tabs|Field group|Box|Shape)$/;
  var NOT_NAMES = /^(Fragment|Suspense|StrictMode|Provider|Consumer|Router|Routes|Route|Outlet|Transition|Anonymous)$/;

  // nameOf: what a person would call el: "Button · Create task", "Title",
  // "Image · Team photo", "Card".
  function nameOf(el) {
    try {
      var k = kindOf(el);
      var n = saysOf(el, k);
      return cut(n ? k + " · " + n : k, 60);
    } catch (e) {
      return tagOf(el);
    }
  }

  function kindOf(el) {
    var tag = tagOf(el);
    var own = rootOf(el);
    if (own) return own;
    var role = el.getAttribute("role");
    if (role && ROLES[role]) return ROLES[role];
    if (tag === "input") return INPUTS[(el.getAttribute("type") || "text").toLowerCase()] || "Text field";
    if (tag === "svg") {
      var r = el.getBoundingClientRect();
      return r.width > 64 || r.height > 64 ? "Illustration" : "Icon";
    }
    if (KINDS[tag] && tag !== "span") return KINDS[tag];
    if (el.namespaceURI === "http://www.w3.org/2000/svg") return "Shape";
    // A div, a span or a custom element: its classes, then what it holds.
    for (var i = 0; el.classList && i < el.classList.length; i++) {
      var words = el.classList[i].toLowerCase().split(/[-_]+/);
      for (var h = 0; h < HINTS.length; h++) {
        if (HINTS[h][0].test(words[0]) || HINTS[h][0].test(words[words.length - 1])) return HINTS[h][1];
      }
    }
    var text = (el.textContent || "").trim();
    var cs = getComputedStyle(el);
    if (!el.firstElementChild) {
      if (text) return "Text";
      if (cs.backgroundImage && cs.backgroundImage !== "none") return "Image";
      return clear(cs.backgroundColor) ? "Box" : "Shape";
    }
    var edged = parseFloat(cs.borderTopWidth) > 0 || (cs.boxShadow && cs.boxShadow !== "none");
    if ((edged || !clear(cs.backgroundColor)) && parseFloat(cs.borderTopLeftRadius) > 0 && tag !== "body") return "Card";
    if (/grid$/.test(cs.display)) return "Grid";
    if (/flex$/.test(cs.display)) return /column/.test(cs.flexDirection) ? "Column" : "Row";
    return "Group";
  }

  function clear(color) {
    return !color || color === "transparent" || /,\s*0\)$/.test(color) || /\/\s*0\)$/.test(color);
  }

  // saysOf: the words that tell this element from the others of its kind.
  function saysOf(el, kind) {
    var tag = tagOf(el);
    var s = el.getAttribute("aria-label") || el.getAttribute("alt");
    if (!s && tag === "svg") {
      var t = el.querySelector("title");
      s = t && t.textContent;
    }
    if (!s && (tag === "input" || tag === "textarea" || tag === "select")) {
      s = el.getAttribute("placeholder");
      if (!s && el.id) {
        try {
          var l = document.querySelector('label[for="' + esc(el.id) + '"]');
          s = l && l.textContent;
        } catch (e) {
          /* not a selector */
        }
      }
      if (!s) s = el.getAttribute("name");
    }
    if (!s && (WORDY.test(kind) || !el.firstElementChild) && kind !== "Page") s = el.innerText != null ? el.innerText : el.textContent; // prettier-ignore
    if (!s && el.firstElementChild && !LAYOUT.test(kind)) {
      var h = el.querySelector("h1,h2,h3,h4,h5,h6,[role=heading],strong,label");
      s = h && h.textContent;
    }
    if (!s) s = el.getAttribute("title");
    return cut(s, 28);
  }

  // rootOf: the name of the component el is the outermost element of ("Task
  // card" for the <li> a TaskCard renders), or "".
  function rootOf(el) {
    try {
      for (var k in el) {
        if (k.indexOf("__reactFiber$") === 0 || k.indexOf("__reactInternalInstance$") === 0) {
          var f = el[k] && el[k].return;
          for (var i = 0; f && i < 12; i++, f = f.return) {
            if (typeof f.type === "string") return ""; // inside another element
            var name = typeName(f.type);
            if (name) return words(name);
          }
          return "";
        }
      }
      var v = el.__vueParentComponent;
      if (v && v.type && v.subTree && v.subTree.el === el) return words(v.type.__name || v.type.name || "");
    } catch (e) {
      /* no framework info */
    }
    return "";
  }

  // words: "TaskCard" as "Task card".
  function words(name) {
    name = String(name).replace(/^_+/, "");
    if (name.length < 3 || NOT_NAMES.test(name) || !/^[A-Z]/.test(name)) return "";
    var s = name
      .replace(/([a-z0-9])([A-Z])/g, "$1 $2")
      .replace(/([A-Z])([A-Z][a-z])/g, "$1 $2")
      .replace(/[_-]+/g, " ");
    return cut(s.charAt(0) + s.slice(1).toLowerCase(), 30);
  }

  // --- describing an element for the agent

  function cut(s, n) {
    s = String(s == null ? "" : s)
      .replace(/\s+/g, " ")
      .trim();
    return s.length > n ? s.slice(0, n - 1) + "…" : s;
  }

  function tagOf(el) {
    return el.tagName.toLowerCase();
  }

  function box(r) {
    return { x: Math.round(r.left), y: Math.round(r.top), w: Math.round(r.width), h: Math.round(r.height) };
  }

  function key(b) {
    return b.x + "," + b.y + "," + b.w + "," + b.h;
  }

  function describe(el) {
    var d = { tag: tagOf(el) };
    try {
      d.label = nameOf(el);
      if (el.id) d.id = cut(el.id, 100);
      var cl = [];
      for (var i = 0; i < el.classList.length && cl.length < 6; i++) cl.push(cut(el.classList[i], 60));
      if (cl.length) d.classes = cl;
      var raw = el.innerText != null ? el.innerText : el.textContent;
      var text = cut(raw, 80);
      if (text) d.text = text;
      // Words that are the element's own, whole: they can be rewritten in place.
      if (text && !el.firstElementChild && !VOID.test(d.tag)) {
        var whole = cut(raw, 300);
        if (whole.length < 300) d.words = whole;
      }
      d.selector = selector(el);
      d.html = opening(el, text);
      var attrs = {};
      var any = false;
      for (var j = 0; j < ATTRS.length; j++) {
        var v = el.getAttribute(ATTRS[j]);
        if (v != null) {
          attrs[ATTRS[j]] = cut(v, 200);
          any = true;
        }
      }
      if (any) d.attrs = attrs;
      var r = el.getBoundingClientRect();
      d.box = {
        x: Math.round(r.left + win.scrollX),
        y: Math.round(r.top + win.scrollY),
        w: Math.round(r.width),
        h: Math.round(r.height),
      };
      var cs = getComputedStyle(el);
      var st = {};
      for (var k = 0; k < STYLES.length; k++) st[STYLES[k]] = cut(cs.getPropertyValue(STYLES[k]), 80);
      d.style = st;
    } catch (e) {
      /* keep what we have */
    }
    try {
      var c = component(el);
      if (c) d.component = c;
    } catch (e) {
      /* no framework info */
    }
    return d;
  }

  function esc(s) {
    return win.CSS && CSS.escape ? CSS.escape(s) : String(s).replace(/[^\w-]/g, "\\$&");
  }

  function selector(el) {
    var parts = [];
    for (
      var n = el;
      n && n.nodeType === 1 && n !== document.body && n !== document.documentElement;
      n = n.parentElement
    ) {
      if (n.id) {
        parts.unshift("#" + esc(n.id));
        break;
      }
      var part = tagOf(n);
      var first = n.classList && n.classList[0];
      if (first && first.length <= 30) part += "." + esc(first);
      var p = n.parentElement;
      if (p) {
        var same = 0;
        var index = 0;
        for (var c = p.firstElementChild; c; c = c.nextElementSibling) {
          if (c.tagName === n.tagName) {
            same++;
            if (c === n) index = same;
          }
        }
        if (same > 1) part += ":nth-of-type(" + index + ")";
      }
      parts.unshift(part);
      if (parts.length >= 5) break;
    }
    return cut(parts.join(" > "), 300) || "body";
  }

  function opening(el, text) {
    var tag = tagOf(el);
    var s = "<" + tag;
    for (var i = 0; i < el.attributes.length; i++) {
      var a = el.attributes[i];
      if (a.name === "style" && a.value.length > 80) continue;
      s += a.value === "" ? " " + a.name : " " + a.name + '="' + cut(a.value, 80).replace(/"/g, "&quot;") + '"';
    }
    s += ">";
    if (!VOID.test(tag) || tag === "textarea" || tag === "select") s += cut(text, 60) + "</" + tag + ">";
    return cut(s, 300);
  }

  function component(el) {
    var c = {};
    // React: the fiber on the element, then up to the nearest component.
    var fk = null;
    for (var k in el) {
      if (k.indexOf("__reactFiber$") === 0 || k.indexOf("__reactInternalInstance$") === 0) {
        fk = k;
        break;
      }
    }
    if (fk) {
      var f = el[fk];
      var src = f && f._debugSource;
      for (var i = 0; f && i < 60; i++, f = f.return) {
        var name = typeName(f.type);
        if (name) {
          c.name = cut(name, 80);
          src = src || f._debugSource;
          break;
        }
      }
      if (src && src.fileName) c.file = cut(src.fileName, 200) + (src.lineNumber ? ":" + src.lineNumber : "");
      if (c.name || c.file) {
        c.framework = "react";
        return c;
      }
    }
    // Vue 3 and 2, on the element or the nearest above it.
    for (var n = el; n && n.nodeType === 1; n = n.parentElement) {
      var v = n.__vueParentComponent;
      if (v && v.type) {
        c.framework = "vue";
        if (v.type.__name || v.type.name) c.name = cut(v.type.__name || v.type.name, 80);
        if (v.type.__file) c.file = cut(v.type.__file, 200);
        return c;
      }
      if (n.__vue__ && n.__vue__.$options) {
        c.framework = "vue";
        if (n.__vue__.$options.name) c.name = cut(n.__vue__.$options.name, 80);
        if (n.__vue__.$options.__file) c.file = cut(n.__vue__.$options.__file, 200);
        return c;
      }
      var sv = n.__svelte_meta;
      if (sv && sv.loc) {
        c.framework = "svelte";
        if (sv.loc.file) c.file = cut(sv.loc.file, 200) + (sv.loc.line != null ? ":" + (sv.loc.line + 1) : "");
        return c;
      }
    }
    return null;
  }

  function typeName(t) {
    if (!t || typeof t === "string") return "";
    if (typeof t === "function") return t.displayName || t.name || "";
    if (typeof t === "object") return t.displayName || typeName(t.render) || typeName(t.type) || "";
    return "";
  }

  function page() {
    return cut(location.pathname + location.search + location.hash, 500);
  }

  // --- moving
  //
  // The dragged element's copy follows the pointer. Where it would land, its
  // neighbours make room, as they would in the real page: those in the way
  // slide over (animations, so the page's own DOM and styles stay as they
  // are), and a dashed slot shows the place. Dropped, the copy settles into
  // the slot and the page looks as it would after the move.

  // unit: what a press on el moves. The picked element it is in; else the
  // nearest thing around it that is one of several alike (a card among
  // cards, a button among buttons), which is what a person means to move
  // when they grab a card by its title; else el itself.
  function unit(el) {
    for (var i = picked.length - 1; i >= 0; i--) if (picked[i].el.contains(el)) return picked[i].el;
    var n = el;
    for (var up = 0; n && n !== document.body && n.parentElement && up < 6; up++, n = n.parentElement) {
      for (var c = n.parentElement.firstElementChild; c; c = c.nextElementSibling)
        if (c !== n && c.tagName === n.tagName && shown(c)) return n;
    }
    return el;
  }

  function startDrag(p) {
    p.dragging = true;
    if (p.timer) clearTimeout(p.timer);
    if (!p.touch) p.el = unit(p.el);
    pending = waiting = null;
    endLayout();
    hover = peek = null;
    picked = [{ el: p.el, sel: "" }];
    trail = [];
    var r = p.el.getBoundingClientRect();
    p.dx = p.x - r.left;
    p.dy = p.y - r.top;
    p.ghost = ghostOf(p.el);
    beginLayout(p.el);
  }

  function dragTo(x, y) {
    press.px = x;
    press.py = y;
    drop = dropAt(x, y, press.el);
    hover = null;
    arrange(press.el, drop, false);
    draw();
  }

  function finishDrag() {
    var d = drop;
    var el = press.el;
    drop = null;
    if (!d) {
      // Put back where it was: it is selected, as after a click.
      endLayout();
      picked = [{ el: el, sel: "" }];
      tell();
      return;
    }
    // Described where they are: the page is as the source says.
    var a = describe(el);
    var b = describe(d.target);
    pending = {
      el: el,
      sel: a.selector || "",
      target: d.target,
      tsel: b.selector || "",
      where: d.where,
      ghost: press.ghost || ghostOf(el),
      stale: false,
      sent: false,
    };
    picked = [{ el: el, sel: a.selector || "" }];
    draw();
    var slot = lay && lay.slot ? box(lay.slot) : box(el.getBoundingClientRect());
    lastRect = key(slot);
    send({ kind: "move", el: a, target: b, where: d.where, page: page(), rect: slot });
  }

  // layoutPending: the room for the move shown, made again from where the
  // elements are now.
  function layoutPending(instant) {
    var p = pending;
    if (!p || !p.el || !p.target) return;
    beginLayout(p.el);
    var parent = p.where === "inside" ? p.target : p.target.parentNode;
    if (!parent || parent.nodeType !== 1) return;
    var list = kids(parent).filter(function (k) {
      return k !== p.el;
    });
    var i = p.where === "inside" ? list.length : list.indexOf(p.target) + (p.where === "after" ? 1 : 0);
    arrange(p.el, { parent: parent, index: Math.max(0, i), target: p.target, where: p.where }, instant);
  }

  function rect(r, dx, dy) {
    return { left: r.left + dx, top: r.top + dy, width: r.width, height: r.height, right: r.right + dx, bottom: r.bottom + dy }; // prettier-ignore
  }

  function beginLayout(el) {
    lay = { natural: new Map(), shifts: new Map(), hide: null, slot: null, bar: null, el: el };
    natural(el);
    // The element leaves its place: its copy is what is seen.
    lay.hide = animate(el, [{ opacity: 0 }, { opacity: 0 }], { duration: 1, fill: "forwards" });
  }

  function endLayout() {
    if (!lay) return;
    lay.shifts.forEach(function (s) {
      if (s.anim) cancel(s.anim);
    });
    if (lay.hide) cancel(lay.hide);
    lay = null;
  }

  function animate(el, frames, opts) {
    if (!el.animate) return null;
    try {
      return el.animate(frames, opts);
    } catch (e) {
      try {
        delete opts.composite;
        return el.animate(frames, opts);
      } catch (e2) {
        return null;
      }
    }
  }

  function cancel(a) {
    try {
      a.cancel();
    } catch (e) {
      /* already gone */
    }
  }

  // natural: where el is in the page's own layout, without the room we made.
  function natural(el) {
    var c = lay.natural.get(el);
    if (c) return c;
    var r = rect(el.getBoundingClientRect(), 0, 0);
    for (var n = el; n && n.nodeType === 1; n = n.parentElement) {
      if (lay.shifts.has(n)) {
        // Inside something we moved: as much back as that is out of place now.
        var now = n.getBoundingClientRect();
        var was = lay.natural.get(n);
        r = rect(r, was.left - now.left, was.top - now.top);
        break;
      }
    }
    lay.natural.set(el, r);
    return r;
  }

  // aim: how far what is inside el ends up from its natural place.
  function aim(el) {
    var x = 0;
    var y = 0;
    for (var n = el; n && n.nodeType === 1; n = n.parentElement) {
      var s = lay.shifts.get(n);
      if (s) {
        x += s.x;
        y += s.y;
      }
    }
    return { x: x, y: y };
  }

  // flow: how the children of a container sit: in a "row", in a "column", or
  // in a "grid" (more than one row of more than one).
  function flow(rects, like) {
    if (rects.length < 2) return sideways(like) ? "row" : "column";
    var rows = true;
    var cols = true;
    for (var i = 1; i < rects.length; i++) {
      if (rects[i].top < rects[i - 1].bottom - 1) rows = false;
      if (rects[i].left < rects[i - 1].right - 1) cols = false;
    }
    return rows ? "column" : cols ? "row" : "grid";
  }

  // sideways: siblings of el sit left and right of each other.
  function sideways(el) {
    try {
      if (/^inline/.test(getComputedStyle(el).display)) return true;
      var ps = getComputedStyle(el.parentNode);
      if (/flex$/.test(ps.display)) return !/column/.test(ps.flexDirection);
      if (/grid$/.test(ps.display)) return true;
    } catch (e) {
      /* not an element with a style */
    }
    return false;
  }

  function emptyContainer(el) {
    if (VOID.test(tagOf(el)) || el.children.length) return false;
    return !(el.textContent || "").trim();
  }

  // dropAt: where the dragged element would go for a pointer at x, y: among
  // the children of the container under the pointer, by where they are in
  // the page's own layout (not where we slid them to, or they would flicker).
  function dropAt(x, y, dragged) {
    var t = at(x, y);
    if (!t) return null;
    var home = dragged.parentElement;
    var parent = null;
    if (t === dragged || dragged.contains(t) || (home && home.contains(t))) {
      // Over its own siblings (or what they hold): a new place among them.
      parent = home;
    } else if (t !== document.body && emptyContainer(t)) parent = t;
    else {
      // Elsewhere: the nearest container that holds things like it (a list
      // for a list item), so a card lands among cards, not inside one.
      for (var n = t; n && n.nodeType === 1 && n !== document.documentElement && !parent; n = n.parentElement) {
        for (var c = n.firstElementChild; c && !parent; c = c.nextElementSibling)
          if (c !== dragged && c.tagName === dragged.tagName && shown(c)) parent = n;
      }
      if (!parent) parent = t === document.body ? t : !kids(t).length || nearEdge(t, x, y) ? t.parentElement : t;
    }
    if (!parent || parent === document.documentElement || dragged.contains(parent)) return null;
    var list = kids(parent).filter(function (k) {
      return k !== dragged;
    });
    if (!list.length) {
      if (parent === dragged.parentElement) return null; // alone there already
      return { parent: parent, index: 0, target: parent, where: "inside" };
    }
    var off = aim(parent);
    var px = x - off.x;
    var py = y - off.y;
    var rects = list.map(natural);
    var how = flow(rects, list[0]);
    var i = 0;
    if (how === "grid") {
      var best = 0;
      var bd = Infinity;
      for (var k = 0; k < rects.length; k++) {
        var r = rects[k];
        var dx = Math.max(r.left - px, 0, px - r.right);
        var dy = Math.max(r.top - py, 0, py - r.bottom);
        if (dx * dx + dy * dy < bd) {
          bd = dx * dx + dy * dy;
          best = k;
        }
      }
      i = px < rects[best].left + rects[best].width / 2 ? best : best + 1;
    } else {
      for (var j = 0; j < rects.length; j++) {
        var mid = how === "row" ? rects[j].left + rects[j].width / 2 : rects[j].top + rects[j].height / 2;
        if ((how === "row" ? px : py) > mid) i = j + 1;
      }
    }
    if (parent === dragged.parentElement) {
      var all = kids(parent);
      if (all.indexOf(dragged) === i) return null; // where it already is
    }
    return i < list.length
      ? { parent: parent, index: i, target: list[i], where: "before" }
      : { parent: parent, index: i, target: list[list.length - 1], where: "after" };
  }

  function nearEdge(el, x, y) {
    var p = el.parentElement;
    if (!p || p === document.documentElement || el === document.body) return false;
    var r = el.getBoundingClientRect();
    var e = Math.min(EDGE, r.width / 4, r.height / 4);
    return sideways(el) ? x < r.left + e || x > r.right - e : y < r.top + e || y > r.bottom - e;
  }

  // arrange: the neighbours make room for el at d (or go back, with no d).
  function arrange(el, d, instant) {
    if (!lay) return;
    var next = new Map();
    var me = natural(el);
    lay.slot = lay.bar = null;
    var from = el.parentElement;
    var mine = from ? kids(from) : [];
    if (mine.indexOf(el) < 0) mine = insertAt(mine, el, from);
    var o = mine.indexOf(el);
    var rest = mine.filter(function (k) {
      return k !== el;
    });
    if (!d) {
      lay.slot = me; // back where it was
    } else if (d.parent === from) {
      var all = mine.map(natural);
      var how = flow(all, el);
      if (how === "grid") {
        // Each takes the place of the one that was there in the new order.
        var order = rest.slice();
        order.splice(d.index, 0, el);
        for (var k = 0; k < order.length; k++) {
          if (order[k] === el) lay.slot = { left: all[k].left, top: all[k].top, width: me.width, height: me.height };
          else next.set(order[k], { x: all[k].left - natural(order[k]).left, y: all[k].top - natural(order[k]).top });
        }
      } else {
        var row = how === "row";
        var size = (row ? me.width : me.height) + gapOf(all, row, from);
        var a = Math.min(o, d.index);
        var b = Math.max(o, d.index);
        for (var j = a; j < b; j++) next.set(rest[j], row ? { x: d.index > o ? -size : size, y: 0 } : { x: 0, y: d.index > o ? -size : size }); // prettier-ignore
        var start;
        if (d.index === o) start = row ? me.left : me.top;
        else if (d.index > o) {
          var last = natural(rest[d.index - 1]);
          start = (row ? last.right : last.bottom) - (row ? me.width : me.height);
        } else start = row ? natural(rest[d.index]).left : natural(rest[d.index]).top;
        lay.slot = row
          ? { left: start, top: me.top, width: me.width, height: me.height }
          : { left: me.left, top: start, width: me.width, height: me.height };
      }
    } else {
      // Out of one container: those after it close the gap.
      var mineRects = mine.map(natural);
      var mhow = flow(mineRects, el);
      if (mhow === "grid") {
        for (var g = 0; g < rest.length; g++)
          next.set(rest[g], { x: mineRects[g].left - natural(rest[g]).left, y: mineRects[g].top - natural(rest[g]).top });
      } else {
        var mrow = mhow === "row";
        var msize = (mrow ? me.width : me.height) + gapOf(mineRects, mrow, from);
        for (var m = o; m < rest.length; m++) next.set(rest[m], mrow ? { x: -msize, y: 0 } : { x: 0, y: -msize });
      }
      // Into another: those from the place on make room.
      var list = kids(d.parent).filter(function (c) {
        return c !== el;
      });
      var off = aim(d.parent);
      if (!list.length) {
        var pr = natural(d.parent);
        var pc = getComputedStyle(d.parent);
        lay.slot = {
          left: pr.left + (parseFloat(pc.paddingLeft) || 0) + (parseFloat(pc.borderLeftWidth) || 0) + off.x,
          top: pr.top + (parseFloat(pc.paddingTop) || 0) + (parseFloat(pc.borderTopWidth) || 0) + off.y,
          width: Math.min(me.width, pr.width),
          height: me.height,
        };
      } else {
        var rects = list.map(natural);
        var thow = flow(rects, list[0]);
        if (thow === "grid") {
          // Too much would move to guess well: a line says where.
          var t = rects[Math.min(d.index, rects.length - 1)];
          var x = d.index < rects.length ? t.left : t.right;
          lay.bar = { left: x - 2 + off.x, top: t.top + off.y, width: 4, height: t.height };
        } else {
          var trow = thow === "row";
          var tsize = (trow ? me.width : me.height) + gapOf(rects, trow, d.parent);
          for (var n = d.index; n < list.length; n++) {
            var had = next.get(list[n]) || { x: 0, y: 0 };
            next.set(list[n], trow ? { x: had.x + tsize, y: had.y } : { x: had.x, y: had.y + tsize });
          }
          var ref = d.index < rects.length ? rects[d.index] : rects[rects.length - 1];
          var gap = gapOf(rects, trow, d.parent);
          var at = d.index < rects.length ? (trow ? ref.left : ref.top) : (trow ? ref.right : ref.bottom) + gap;
          lay.slot = trow
            ? { left: at + off.x, top: ref.top + off.y, width: me.width, height: me.height }
            : { left: ref.left + off.x, top: at + off.y, width: Math.min(me.width, ref.width), height: me.height };
        }
      }
    }
    lay.shifts.forEach(function (s, k) {
      if (!next.has(k)) shift(k, 0, 0, instant);
    });
    next.forEach(function (v, k) {
      shift(k, v.x, v.y, instant);
    });
  }

  // insertAt: the children of parent with el among them, hidden as it is.
  function insertAt(list, el, parent) {
    var out = [];
    for (var c = parent.firstElementChild; c; c = c.nextElementSibling) if (c === el || list.indexOf(c) >= 0) out.push(c);
    return out;
  }

  // gapOf: the space between two neighbours in a container.
  function gapOf(rects, row, parent) {
    for (var i = 1; i < rects.length; i++) {
      var g = row ? rects[i].left - rects[i - 1].right : rects[i].top - rects[i - 1].bottom;
      if (g >= 0) return g;
    }
    try {
      var cs = getComputedStyle(parent);
      return parseFloat(row ? cs.columnGap : cs.rowGap) || 0;
    } catch (e) {
      return 0;
    }
  }

  // Whether the person asked their system for less motion: neighbours then
  // step aside at once instead of sliding.
  function calm() {
    try {
      return !!window.matchMedia && window.matchMedia("(prefers-reduced-motion: reduce)").matches;
    } catch (_) {
      return false;
    }
  }

  function shift(el, x, y, instant) {
    var s = lay.shifts.get(el);
    if (!s) {
      if (!x && !y) return;
      natural(el);
      s = { x: 0, y: 0, anim: null };
      lay.shifts.set(el, s);
    }
    if (s.x === x && s.y === y) return;
    var a = animate(
      el,
      [{ transform: "translate(" + s.x + "px," + s.y + "px)" }, { transform: "translate(" + x + "px," + y + "px)" }],
      { duration: instant || calm() ? 0 : 160, easing: EASE, fill: "forwards", composite: "add" },
    );
    if (s.anim) cancel(s.anim);
    s.anim = a;
    s.x = x;
    s.y = y;
  }

  // --- the copy of a moved element
  //
  // Built in our own shadow root, so it never touches the page. Its look comes
  // from the computed style of each original element, written inline (the
  // page's style sheets do not reach into the shadow root). Nothing in it runs
  // or loads a page: no scripts, frames or media, no custom elements (whose
  // code would run), no ids, handlers or links.

  var BLANK = /^(iframe|frame|frameset|object|embed|video|audio|canvas|portal|applet|dialog)$/;
  var KEEP = /^(src|srcset|sizes|alt|type|value|placeholder|checked|disabled|selected|width|height|colspan|rowspan|viewbox|d|points|x|y|x1|x2|y1|y2|cx|cy|r|rx|ry|fill|stroke|stroke-width|transform|preserveaspectratio)$/; // prettier-ignore
  var SVG_NS = "http://www.w3.org/2000/svg";

  function ghostOf(el) {
    var left = { n: GHOST_NODES };
    var c = null;
    try {
      c = copy(el, left, true);
    } catch (e) {
      c = null;
    }
    if (c && left.n >= 0) return c;
    // Too large or not copyable: a box with its name.
    var b = document.createElement("div");
    b.textContent = nameOf(el);
    b.style.cssText = "font:600 12px/1.4 system-ui,sans-serif;color:#7c2d12;background:rgba(255,247,237,.94);padding:8px 10px;width:100%;height:100%;box-sizing:border-box;overflow:hidden;border-radius:6px"; // prettier-ignore
    return b;
  }

  function copy(n, left, root) {
    if (n.nodeType === 3) return document.createTextNode(n.nodeValue);
    if (n.nodeType !== 1 || --left.n < 0) return null;
    var tag = n.localName;
    if (SKIP.test(tag)) return null;
    var cs = getComputedStyle(n);
    if (cs.display === "none") return null;
    var svg = n.namespaceURI === SVG_NS;
    if (svg && (tag === "foreignobject" || tag === "foreignObject" || tag === "use" || tag === "a")) return null;
    var c;
    if (svg) c = document.createElementNS(SVG_NS, tag);
    else if (n.namespaceURI !== "http://www.w3.org/1999/xhtml" || BLANK.test(tag) || tag.indexOf("-") >= 0)
      c = document.createElement(/^inline/.test(cs.display) ? "span" : "div");
    else c = document.createElement(tag);
    for (var i = 0; i < n.attributes.length; i++) {
      var a = n.attributes[i];
      if (KEEP.test(a.name.toLowerCase()) && !/^\s*javascript:/i.test(a.value)) {
        try {
          c.setAttribute(a.name, a.value);
        } catch (e) {
          /* not an attribute this element takes */
        }
      }
    }
    if (tag === "input" || tag === "textarea") c.value = n.value;
    var st = c.style;
    for (var j = 0; j < cs.length; j++) st.setProperty(cs[j], cs.getPropertyValue(cs[j]));
    st.setProperty("pointer-events", "none", "important");
    st.setProperty("transition", "none", "important");
    st.setProperty("animation", "none", "important");
    if (root) {
      var r = n.getBoundingClientRect();
      st.setProperty("position", "relative", "important");
      st.setProperty("inset", "auto", "important");
      st.setProperty("margin", "0", "important");
      st.setProperty("transform", "none", "important");
      st.setProperty("opacity", "1", "important");
      st.setProperty("float", "none", "important");
      st.setProperty("box-sizing", "border-box", "important");
      st.setProperty("width", r.width + "px", "important");
      st.setProperty("height", r.height + "px", "important");
    }
    if (!BLANK.test(tag) && tag !== "textarea" && tag !== "select") {
      for (var k = n.firstChild; k; k = k.nextSibling) {
        var kc = copy(k, left, false);
        if (left.n < 0) return null;
        if (kc) c.appendChild(kc);
      }
    }
    return c;
  }

  // --- the overlay

  var CSS_TEXT =
    ".b,.l{position:fixed;pointer-events:none;box-sizing:border-box;display:none}" +
    // Pointed at: a thin line and a light wash.
    ".h{border:1.5px solid #fb923c;background:rgba(251,146,60,.07);border-radius:4px;box-shadow:0 0 0 1px rgba(255,255,255,.55)}" +
    // Selected: a clear line and no wash, so its own colors are seen as they are.
    ".s{border:2px solid #f9735b;border-radius:5px;box-shadow:0 0 0 1px rgba(255,255,255,.9),0 0 0 5px rgba(249,115,91,.16)}" +
    ".p{border:1.5px dashed #f472b6;border-radius:5px;background:rgba(244,114,182,.06)}" +
    ".l{font:600 11px/18px system-ui,-apple-system,'Segoe UI',sans-serif;letter-spacing:.01em;padding:0 7px;border-radius:6px;white-space:nowrap;max-width:min(70vw,320px);overflow:hidden;text-overflow:ellipsis;height:18px}" +
    ".lh{color:#fff;background:#18181b;box-shadow:0 0 0 1px rgba(255,255,255,.14),0 2px 6px rgba(0,0,0,.28)}" +
    ".ls{color:#1f0a04;background:linear-gradient(135deg,#fb923c,#f472b6);box-shadow:0 0 0 1px rgba(255,255,255,.7),0 2px 6px rgba(0,0,0,.22)}" +
    // Where a moved element would land.
    ".o{border:2px dashed #f9735b;background:rgba(249,115,91,.10);border-radius:8px;transition:left .16s,top .16s,width .16s,height .16s}" +
    ".d{background:#f9735b;border-radius:2px;box-shadow:0 0 0 1px #fff}" +
    ".g{overflow:visible;border-radius:6px;box-shadow:0 0 0 2px #f9735b,0 16px 36px rgba(15,23,42,.32);opacity:.97}" +
    ".g.set{transition:left .18s cubic-bezier(.2,0,0,1),top .18s cubic-bezier(.2,0,0,1);box-shadow:0 0 0 2px #f9735b,0 0 0 6px rgba(249,115,91,.16)}" +
    ".g.gone{opacity:.8;box-shadow:0 0 0 2px rgba(249,115,91,.6)}" +
    "@media (prefers-reduced-motion:reduce){.o,.g.set{transition:none}}";

  function overlay() {
    if (host && host.isConnected) return ui;
    if (!host) {
      host = document.createElement("vicent-pick");
      host.style.cssText =
        "all:initial;position:fixed;inset:0;pointer-events:none;z-index:" + MAX + ";display:block;contain:strict";
      var root = host.attachShadow({ mode: "closed" });
      root.innerHTML =
        "<style>" + CSS_TEXT + "</style>" +
        '<div class="b o"></div><div class="b d"></div><div class="b g"></div><div class="b p"></div><div class="b h"></div>' +
        '<div class="sel"></div><div class="l lh"></div><div class="l ls"></div>'; // prettier-ignore
      ui = {
        hover: root.querySelector(".h"),
        peek: root.querySelector(".p"),
        sels: root.querySelector(".sel"),
        boxes: [],
        hoverName: root.querySelector(".lh"),
        selName: root.querySelector(".ls"),
        bar: root.querySelector(".d"),
        slot: root.querySelector(".o"),
        ghost: root.querySelector(".g"),
        shown: null, // the copy in ghost now
      };
    }
    document.documentElement.appendChild(host);
    return ui;
  }

  function place(div, r) {
    div.style.display = "block";
    div.style.left = r.left + "px";
    div.style.top = r.top + "px";
    div.style.width = r.width + "px";
    div.style.height = r.height + "px";
  }

  function hide(div) {
    div.style.display = "none";
  }

  // name: a label at the element's top left corner: above it where there is
  // room, else inside a large one, else under it.
  function name(div, text, r) {
    var vw = document.documentElement.clientWidth || win.innerWidth;
    div.textContent = text;
    div.style.display = "block";
    div.style.left = Math.max(2, Math.min(r.left - 1, vw - 60)) + "px";
    div.style.top = (r.top >= 24 ? r.top - 23 : r.height > 80 ? r.top + 4 : r.bottom + 5) + "px";
  }

  // near: two names that would lie over each other.
  function near(a, b) {
    return Math.abs(parseFloat(a.style.top) - parseFloat(b.style.top)) < 22 && Math.abs(parseFloat(a.style.left) - parseFloat(b.style.left)) < 160;
  }

  // ResizeObserver on what is drawn: a size change redraws it.
  function track(els) {
    if (!sizes) return;
    var same = els.length === sized.length;
    for (var i = 0; same && i < els.length; i++) same = els[i] === sized[i];
    if (same) return;
    sizes.disconnect();
    for (var j = 0; j < els.length; j++) sizes.observe(els[j]);
    sized = els;
  }

  function draw() {
    if (!on) return;
    var o = overlay();
    var dragging = !!(press && press.dragging);
    var moving = dragging || !!(pending && pending.el && pending.target && lay);
    var sel = [];
    for (var i = 0; i < picked.length; i++) if (picked[i].el.isConnected) sel.push(picked[i].el);
    if (hover && !hover.isConnected) hover = null;
    var focus = hover && sel.indexOf(hover) < 0 ? hover : null;
    track([focus].concat(sel, pending && pending.el, pending && pending.target).filter(Boolean));

    // The selection.
    while (o.boxes.length < sel.length) {
      var b = document.createElement("div");
      b.className = "b s";
      o.sels.appendChild(b);
      o.boxes.push(b);
    }
    for (var k = 0; k < o.boxes.length; k++) {
      if (k < sel.length && !moving) place(o.boxes[k], sel[k].getBoundingClientRect());
      else hide(o.boxes[k]);
    }
    var main = sel.length ? sel[sel.length - 1] : null;
    if (main && !moving) name(o.selName, sel.length > 1 ? sel.length + " elements" : nameOf(main), main.getBoundingClientRect()); // prettier-ignore
    else hide(o.selName);

    // What the pointer is on, and the ancestor pointed at in the UI.
    if (focus && !moving) {
      place(o.hover, focus.getBoundingClientRect());
      name(o.hoverName, nameOf(focus), focus.getBoundingClientRect());
      // One name at a time in one place: the selection's stays.
      if (main && near(o.hoverName, o.selName)) hide(o.hoverName);
    } else {
      hide(o.hover);
      hide(o.hoverName);
    }
    if (peek && peek.isConnected && !moving) place(o.peek, peek.getBoundingClientRect());
    else hide(o.peek);

    // A move: the slot, and the copy at the pointer or settled in the slot.
    var ghost = dragging ? press.ghost : moving ? pending.ghost : null;
    if (moving && lay) {
      if (lay.slot) place(o.slot, lay.slot);
      else hide(o.slot);
      if (lay.bar) place(o.bar, lay.bar);
      else hide(o.bar);
      var me = natural(lay.el);
      var g = dragging
        ? { left: press.px - press.dx, top: press.py - press.dy, width: me.width, height: me.height }
        : lay.slot || lay.bar || me;
      if (o.shown !== ghost) {
        while (o.ghost.firstChild) o.ghost.removeChild(o.ghost.firstChild);
        if (ghost) o.ghost.appendChild(ghost);
        o.shown = ghost;
      }
      o.ghost.className = "b g" + (dragging ? "" : " set") + (pending && pending.sent ? " gone" : "");
      place(o.ghost, { left: g.left, top: g.top, width: me.width, height: me.height });
      if (!dragging) hide(o.slot);
    } else {
      hide(o.slot);
      hide(o.bar);
      hide(o.ghost);
      if (o.shown) {
        while (o.ghost.firstChild) o.ghost.removeChild(o.ghost.firstChild);
        o.shown = null;
      }
    }

    // The UI keeps its panel next to what is picked.
    var r = null;
    if (pending && !pending.sent && lay) r = box(lay.slot || lay.bar || natural(lay.el));
    else if (main && !dragging) r = box(main.getBoundingClientRect());
    var rk = r ? key(r) : "";
    if (rk && rk !== lastRect) send({ kind: "rect", rect: r });
    lastRect = rk;
  }
})();

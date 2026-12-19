// Finds the text on the page as the browser laid it out, one line at a time,
// for a slide: each line keeps its position, its baseline, and runs with
// their own color, weight and font. It then hides that text, so the picture
// taken after holds everything else. Text it cannot map (transformed,
// vertical, clipped to a gradient) stays in the picture.
(() => {
  // Fonts PowerPoint and Keynote both have; each run is measured in them,
  // so the deck can pick one and stretch it to the page's width.
  const SAFE = ["Arial", "Arial Black", "Verdana", "Tahoma", "Trebuchet MS", "Impact", "Georgia", "Times New Roman", "Courier New"];
  const skip = new Set(["SCRIPT", "STYLE", "NOSCRIPT", "TEXTAREA", "INPUT", "SELECT", "OPTION", "IFRAME", "CANVAS", "VIDEO", "AUDIO", "svg", "SVG", "MATH", "math", "TEMPLATE", "IMG", "PICTURE", "OBJECT", "EMBED"]);

  const cv = document.createElement("canvas");
  cv.width = cv.height = 1;
  const g = cv.getContext("2d", { willReadFrequently: true });
  const rgb = (c) => {
    g.clearRect(0, 0, 1, 1);
    g.fillStyle = "#000";
    g.fillStyle = c;
    g.fillRect(0, 0, 1, 1);
    const d = g.getImageData(0, 0, 1, 1).data;
    return [d[0], d[1], d[2], d[3] / 255];
  };
  const hex = (n) => n.toString(16).padStart(2, "0");
  const width = (font, text) => {
    g.font = font;
    return g.measureText(text).width;
  };
  // A font is there when naming it changes a sample's width against one of
  // the generic families (a missing one falls back to each of them).
  const probe = "mmmmmmmmmmlliWWQ@#0123";
  const has = (f) => ["monospace", "serif", "sans-serif"].some((b) => width(`72px "${f}", ${b}`, probe) !== width(`72px ${b}`, probe));
  const safe = SAFE.filter(has);

  const style = new Map();
  const css = (el) => {
    let s = style.get(el);
    if (!s) style.set(el, (s = getComputedStyle(el)));
    return s;
  };
  const inlineLevel = (el) => {
    const d = css(el).display;
    return d === "inline" || d === "contents" || d === "none";
  };
  // A paragraph: its content is text and inline elements only, so its text
  // flows in lines (a flex or grid item, an inline-block, is not inline).
  const paragraph = (el) => {
    for (const d of el.querySelectorAll("*")) {
      if (d.tagName === "BR" || d.tagName === "WBR") continue;
      if (!inlineLevel(d)) return false;
    }
    return true;
  };
  const textNodes = (el) => {
    const out = [];
    const w = document.createTreeWalker(el, NodeFilter.SHOW_TEXT | NodeFilter.SHOW_ELEMENT, {
      acceptNode: (n) => (n.nodeType === 1 ? (skip.has(n.tagName) ? NodeFilter.FILTER_REJECT : NodeFilter.FILTER_SKIP) : NodeFilter.FILTER_ACCEPT),
    });
    for (let n = w.nextNode(); n; n = w.nextNode()) if (n.data.trim()) out.push(n);
    return out;
  };

  // Units of text: a paragraph element with all its text, or a lone text
  // node in an element whose children are laid out as boxes.
  const units = [];
  const walk = (el) => {
    if (skip.has(el.tagName) || css(el).display === "none") return;
    if (el !== document.body && paragraph(el)) {
      const nodes = textNodes(el);
      if (nodes.length) units.push({ el, nodes });
      return;
    }
    for (const n of el.childNodes) {
      if (n.nodeType === 3 && n.data.trim()) units.push({ el: null, host: el, nodes: [n] });
      else if (n.nodeType === 1) walk(n);
    }
  };
  walk(document.body);

  // Hidden, transformed or faded: what an element's ancestors do to it.
  const context = (el) => {
    let opacity = 1;
    let clip = { l: -Infinity, t: -Infinity, r: Infinity, b: Infinity };
    for (let a = el; a; a = a.parentElement) {
      const s = css(a);
      if (s.transform !== "none" || (a !== el && s.writingMode !== "horizontal-tb")) return null;
      opacity *= +s.opacity;
      if (a !== el && (s.overflowX !== "visible" || s.overflowY !== "visible")) {
        const r = a.getBoundingClientRect();
        clip = { l: Math.max(clip.l, r.left), t: Math.max(clip.t, r.top), r: Math.min(clip.r, r.right), b: Math.min(clip.b, r.bottom) };
      }
    }
    if (opacity < 0.05) return null;
    return { opacity, clip };
  };

  const range = document.createRange();
  const out = [];
  const hide = [];
  for (const u of units) {
    const host = u.el || u.host;
    const ctx = context(host);
    if (!ctx) continue;
    const chars = [];
    let prevSpace = true;
    for (const node of u.nodes) {
      const pe = node.parentElement;
      const s = css(pe);
      if (s.visibility !== "visible" || s.writingMode !== "horizontal-tb" || s.backgroundClip === "text" || s.webkitBackgroundClip === "text") continue;
      const pctx = pe === host ? ctx : context(pe);
      if (!pctx) continue;
      const [cr, cg, cb, ca] = rgb(s.color);
      const alpha = ca * pctx.opacity;
      if (alpha < 0.05) continue;
      const size = parseFloat(s.fontSize);
      const weight = +s.fontWeight || 400;
      const font = `${s.fontStyle} ${weight} ${size}px ${s.fontFamily}`;
      g.font = font;
      const ascent = g.measureText("Hg").fontBoundingBoxAscent;
      const deco = s.textDecorationLine || "";
      const st = {
        size,
        color: hex(cr) + hex(cg) + hex(cb),
        alpha,
        bold: weight >= 600,
        italic: s.fontStyle !== "normal",
        underline: deco.includes("underline"),
        strike: deco.includes("line-through"),
        font: s.fontFamily,
        ascent,
      };
      st.key = [st.size, st.color, st.alpha, st.bold, st.italic, st.underline, st.strike, st.font].join("|");
      const pre = /^(pre|break-spaces)/.test(s.whiteSpace);
      const tt = s.textTransform;
      const data = node.data;
      for (let i = 0; i < data.length; ) {
        const cp = data.codePointAt(i);
        const len = cp > 0xffff ? 2 : 1;
        let ch = data.slice(i, i + len);
        range.setStart(node, i);
        range.setEnd(node, i + len);
        i += len;
        const rects = [...range.getClientRects()].filter((r) => r.height > 0);
        const space = /\s/.test(ch);
        if (!rects.length || (space && rects[0].width === 0)) continue; // collapsed
        const r = rects[0];
        const cx = r.left + r.width / 2, cy = r.top + r.height / 2;
        if (cx < pctx.clip.l || cx > pctx.clip.r || cy < pctx.clip.t || cy > pctx.clip.b) continue;
        if (space) {
          if (!pre && prevSpace) continue;
          ch = ch === "\t" && pre ? "\t" : " ";
        } else if (tt === "uppercase") ch = ch.toUpperCase();
        else if (tt === "lowercase") ch = ch.toLowerCase();
        else if (tt === "capitalize" && prevSpace) ch = ch.toUpperCase();
        prevSpace = space;
        chars.push({ ch, r, st });
      }
    }
    if (!chars.length) continue;

    // Lines: a character belongs to the line its middle falls in.
    const lines = [];
    for (const c of chars) {
      const mid = c.r.top + c.r.height / 2;
      let line = lines.find((l) => mid >= l.top && mid <= l.bottom);
      if (!line) lines.push((line = { top: c.r.top, bottom: c.r.bottom, chars: [] }));
      line.top = Math.min(line.top, c.r.top);
      line.bottom = Math.max(line.bottom, c.r.bottom);
      line.chars.push(c);
    }
    lines.sort((a, b) => a.top - b.top);

    // Where the text sits: the paragraph's own alignment when it is wider
    // than its lines; for a box that only holds its text (a flex item, an
    // inline element), where the box sits in its parent.
    const pel = u.el || u.host;
    const box = pel.getBoundingClientRect();
    const ta = css(pel).textAlign;
    const own = { center: "center", right: "right", end: "right", "-webkit-right": "right", "-webkit-center": "center", justify: "left" }[ta] || "left";
    let around = null;
    const parent = u.el ? pel.parentElement : null;
    if (parent && parent !== document.documentElement) {
      const ps = css(parent);
      const pr = parent.getBoundingClientRect();
      around = {
        l: pr.left + parseFloat(ps.borderLeftWidth) + parseFloat(ps.paddingLeft),
        r: pr.right - parseFloat(ps.borderRightWidth) - parseFloat(ps.paddingRight),
      };
    }
    // In a row of flex items, the parent's justify-content says it.
    let flex = null;
    if (parent) {
      const ps = css(parent);
      if (/flex/.test(ps.display) && !/column/.test(ps.flexDirection)) {
        const items = [...parent.children].filter((c) => css(c).display !== "none" && !/absolute|fixed/.test(css(c).position));
        const first = items[0] === pel, last = items[items.length - 1] === pel;
        const jc = ps.justifyContent;
        if (/center|space-around|space-evenly/.test(jc)) flex = "center";
        else if (/end|right/.test(jc)) flex = "right";
        else if (jc === "space-between") flex = items.length === 1 ? "left" : first ? "left" : last ? "right" : "center";
      }
    }
    const align = (x0, x1) => {
      const slack = box.width - (x1 - x0);
      if (slack > 2 || !around) return own;
      if (flex) return flex;
      const left = x0 - around.l, right = around.r - x1;
      if (left < 2 && right < 2) return own;
      if (Math.abs(left - right) <= 2) return "center";
      if (right < 2) return "right";
      return own === "center" && Math.abs(left - right) <= 4 ? "center" : "left";
    };

    for (const l of lines) {
      let cs = l.chars;
      while (cs.length && cs[0].ch === " ") cs = cs.slice(1);
      while (cs.length && cs[cs.length - 1].ch === " ") cs = cs.slice(0, -1);
      if (!cs.length) continue;
      const runs = [];
      for (const c of cs) {
        const last = runs[runs.length - 1];
        if (last && last.st.key === c.st.key) {
          last.text += c.ch;
          last.x1 = Math.max(last.x1, c.r.right);
        } else runs.push({ st: c.st, text: c.ch, x0: c.r.left, x1: c.r.right, top: c.r.top });
      }
      const x0 = Math.min(...cs.map((c) => c.r.left));
      const x1 = Math.max(...cs.map((c) => c.r.right));
      const big = runs.reduce((a, b) => (b.st.size > a.st.size ? b : a));
      out.push({
        x: x0,
        y: l.top,
        w: x1 - x0,
        h: l.bottom - l.top,
        baseline: big.top + big.st.ascent,
        align: align(x0, x1),
        text: runs.map((r) => r.text).join(""),
        runs: runs.map((r) => {
          const fit = {};
          for (const f of safe) fit[f] = width(`${r.st.italic ? "italic" : "normal"} ${r.st.bold ? 700 : 400} ${r.st.size}px "${f}"`, r.text);
          return {
            text: r.text, size: r.st.size, color: r.st.color, alpha: r.st.alpha, bold: r.st.bold, italic: r.st.italic,
            underline: r.st.underline, strike: r.st.strike, font: r.st.font, width: r.x1 - r.x0, safe: fit,
          };
        }),
      });
    }
    hide.push(u);
  }

  for (const u of hide) {
    if (u.el) u.el.setAttribute("data-vicent-text", "");
    else {
      const sp = document.createElement("span");
      sp.setAttribute("data-vicent-text", "");
      u.nodes[0].replaceWith(sp);
      sp.append(u.nodes[0]);
    }
  }
  const st = document.createElement("style");
  st.textContent = "[data-vicent-text],[data-vicent-text] *{color:transparent!important;-webkit-text-fill-color:transparent!important;text-shadow:none!important;text-decoration-color:transparent!important}";
  document.head.appendChild(st);
  return out;
})()

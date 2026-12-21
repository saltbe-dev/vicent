// A small Markdown for what the agent says: paragraphs, headings, lists,
// quotes, code, bold, italic and links. It makes a tree, never HTML: what
// looks like a tag in the text stays text, and a link goes only to http(s).

export type Inline =
  | { t: "text"; text: string }
  | { t: "code"; text: string }
  | { t: "strong" | "em"; kids: Inline[] }
  | { t: "link"; href: string; kids: Inline[] };

export interface Item {
  kids: Inline[];
  /** A list inside this item. */
  sub?: Extract<Block, { t: "list" }>;
}

export type Block =
  | { t: "p"; kids: Inline[] }
  | { t: "h"; level: 1 | 2 | 3; kids: Inline[] }
  | { t: "list"; ordered: boolean; start: number; items: Item[] }
  | { t: "quote"; kids: Inline[] }
  | { t: "pre"; text: string }
  | { t: "hr" };

const MAX = 60_000; // an answer longer than this is shown as it came

/** Only links a person can safely follow. */
export function safeHref(href: string): string | null {
  const h = href.trim();
  return /^https?:\/\/[^\s<>"']+$/i.test(h) ? h : null;
}

/** Inline marks: `code`, **strong**, *em* / _em_, [text](url). */
export function inline(src: string): Inline[] {
  const out: Inline[] = [];
  let text = "";
  const flush = () => {
    if (text) out.push({ t: "text", text });
    text = "";
  };
  let i = 0;
  while (i < src.length) {
    const c = src[i];
    if (c === "\\" && i + 1 < src.length && /[\\`*_[\]()#>~-]/.test(src[i + 1])) {
      text += src[i + 1];
      i += 2;
      continue;
    }
    if (c === "`") {
      const n = /^`+/.exec(src.slice(i))![0].length;
      const end = src.indexOf("`".repeat(n), i + n);
      if (end > i) {
        flush();
        out.push({ t: "code", text: src.slice(i + n, end).trim() });
        i = end + n;
        continue;
      }
    }
    if (c === "*" || c === "_") {
      const two = src[i + 1] === c;
      const mark = two ? c + c : c;
      // An underscore inside a word (file_name) is a letter, not a mark.
      const inWord = c === "_" && /\w/.test(src[i - 1] ?? "");
      const opens = !inWord && /\S/.test(src[i + mark.length] ?? " ");
      if (opens) {
        let end = src.indexOf(mark, i + mark.length);
        while (end > 0 && (/\s/.test(src[end - 1]) || (c === "_" && /\w/.test(src[end + mark.length] ?? "")))) end = src.indexOf(mark, end + 1);
        if (end > i + mark.length) {
          flush();
          out.push({ t: two ? "strong" : "em", kids: inline(src.slice(i + mark.length, end)) });
          i = end + mark.length;
          continue;
        }
      }
    }
    if (c === "[") {
      const m = /^\[([^\]\n]+)\]\(([^()\s]+)\)/.exec(src.slice(i));
      if (m) {
        const href = safeHref(m[2]);
        flush();
        if (href) out.push({ t: "link", href, kids: inline(m[1]) });
        else out.push(...inline(m[1])); // not a link a person should follow: its words stay
        i += m[0].length;
        continue;
      }
    }
    text += c;
    i++;
  }
  flush();
  return out;
}

const BULLET = /^(\s*)([-*+•]|\d{1,4}[.)])\s+(.*)$/;

/** The blocks of a text. */
export function markdown(src: string): Block[] {
  if (src.length > MAX) return [{ t: "p", kids: [{ t: "text", text: src }] }];
  const lines = src.replace(/\r\n?/g, "\n").split("\n");
  const out: Block[] = [];
  let para: string[] = [];
  const flush = () => {
    if (para.length) out.push({ t: "p", kids: inline(para.join("\n")) });
    para = [];
  };
  for (let i = 0; i < lines.length; i++) {
    const line = lines[i];
    const fence = /^\s*(```+|~~~+)/.exec(line);
    if (fence) {
      flush();
      const body: string[] = [];
      for (i++; i < lines.length && !lines[i].trimStart().startsWith(fence[1]); i++) body.push(lines[i]);
      out.push({ t: "pre", text: body.join("\n") });
      continue;
    }
    if (!line.trim()) {
      flush();
      continue;
    }
    const h = /^\s{0,3}(#{1,6})\s+(.*?)\s*#*\s*$/.exec(line);
    if (h) {
      flush();
      out.push({ t: "h", level: Math.min(3, h[1].length) as 1 | 2 | 3, kids: inline(h[2]) });
      continue;
    }
    if (/^\s{0,3}([-*_])(\s*\1){2,}\s*$/.test(line)) {
      flush();
      out.push({ t: "hr" });
      continue;
    }
    if (/^\s{0,3}>/.test(line)) {
      flush();
      const body: string[] = [];
      for (; i < lines.length && /^\s{0,3}>/.test(lines[i]); i++) body.push(lines[i].replace(/^\s{0,3}>\s?/, ""));
      i--;
      out.push({ t: "quote", kids: inline(body.join("\n")) });
      continue;
    }
    const b = BULLET.exec(line);
    if (b) {
      flush();
      const list: Extract<Block, { t: "list" }> = { t: "list", ordered: /\d/.test(b[2]), start: parseInt(b[2], 10) || 1, items: [] };
      const base = b[1].length;
      for (; i < lines.length; i++) {
        const m = BULLET.exec(lines[i]);
        if (!m) {
          // More words of the item before, when indented; else the list ends.
          if (lines[i].trim() && /^\s+/.test(lines[i]) && list.items.length) {
            const last = list.items[list.items.length - 1];
            if (!last.sub) last.kids = [...last.kids, { t: "text", text: " " }, ...inline(lines[i].trim())];
            continue;
          }
          break;
        }
        if (m[1].length > base + 1 && list.items.length) {
          const last = list.items[list.items.length - 1];
          last.sub ??= { t: "list", ordered: /\d/.test(m[2]), start: parseInt(m[2], 10) || 1, items: [] };
          last.sub.items.push({ kids: inline(m[3]) });
          continue;
        }
        if (m[1].length < base) break;
        list.items.push({ kids: inline(m[3]) });
      }
      i--;
      out.push(list);
      continue;
    }
    para.push(line);
  }
  flush();
  return out;
}

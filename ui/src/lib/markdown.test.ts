// @vitest-environment jsdom
import { describe, expect, it } from "vitest";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { inline, markdown, safeHref } from "./markdown";
import { Markdown } from "../components/Markdown";

const html = (text: string) => renderToStaticMarkup(createElement(Markdown, { text }));

describe("what the agent says, as Markdown", () => {
  it("reads bold, code and lists as the agent wrote them", () => {
    const b = markdown("**Pauses:** I cut 4 of them.\n\n- `bg-surface` on the card\n- more room\n  1. first\n  2. second\n\nDone.");
    expect(b.map((x) => x.t)).toEqual(["p", "list", "p"]);
    expect(b[0]).toEqual({ t: "p", kids: [{ t: "strong", kids: [{ t: "text", text: "Pauses:" }] }, { t: "text", text: " I cut 4 of them." }] });
    const list = b[1] as Extract<(typeof b)[number], { t: "list" }>;
    expect(list.ordered).toBe(false);
    expect(list.items[0].kids[0]).toEqual({ t: "code", text: "bg-surface" });
    expect(list.items[1].sub?.ordered).toBe(true);
    expect(list.items[1].sub?.items).toHaveLength(2);
  });

  it("reads headings, numbered lists, quotes, rules and fenced code", () => {
    const b = markdown("## What changed\n1. One\n2. Two\n> a note\n---\n```tsx\n<b>not html</b>\n**not bold**\n```");
    expect(b.map((x) => x.t)).toEqual(["h", "list", "quote", "hr", "pre"]);
    expect(b[4]).toEqual({ t: "pre", text: "<b>not html</b>\n**not bold**" });
  });

  it("leaves a lone star, a file_name and 2 * 3 alone", () => {
    expect(inline("a * b and 2 * 3")).toEqual([{ t: "text", text: "a * b and 2 * 3" }]);
    expect(inline("see my_file_name.tsx")).toEqual([{ t: "text", text: "see my_file_name.tsx" }]);
    expect(inline("**open")).toEqual([{ t: "text", text: "**open" }]);
  });

  it("never makes HTML out of the text", () => {
    const out = html('Hi <img src=x onerror="alert(1)"> **<script>alert(2)</script>** `<b>`');
    expect(out).not.toMatch(/<img|<script|<b>/);
    expect(out).toContain("&lt;img");
    expect(out).toContain("<strong");
    const el = document.createElement("div");
    el.innerHTML = out;
    expect(el.querySelector("img, script, b")).toBeNull();
  });

  it("follows only http and https links", () => {
    expect(safeHref("https://example.com/a?b=1")).toBe("https://example.com/a?b=1");
    for (const bad of ["javascript:alert(1)", " JaVaScript:alert(1)", "data:text/html,x", "//evil.example", "/api/projects", 'https://a.b/"onclick="x']) expect(safeHref(bad)).toBeNull();
    const out = html("[docs](https://example.com) and [trap](javascript:alert(1)) and [data](data:text/html;base64,AAAA)");
    expect(out).toContain('href="https://example.com"');
    expect(out).toContain('rel="noopener noreferrer"');
    expect(out).not.toMatch(/href="(javascript|data):/i);
    expect((out.match(/<a /g) ?? []).length).toBe(1);
    expect(out).toContain("trap");
  });

  it("shows a huge answer as plain text", () => {
    const big = "**x** ".repeat(20_000);
    expect(markdown(big)).toHaveLength(1);
  });
});

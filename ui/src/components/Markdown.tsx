import { Fragment, type ReactNode } from "react";
import { markdown, type Block, type Inline } from "../lib/markdown";

function spans(kids: Inline[]): ReactNode {
  return kids.map((k, i) => {
    switch (k.t) {
      case "text":
        return <Fragment key={i}>{k.text}</Fragment>;
      case "code":
        return (
          <code key={i} className="rounded-md bg-[var(--panel-3)] px-1 py-px font-mono text-[0.92em] text-[var(--t1)] [overflow-wrap:anywhere]">
            {k.text}
          </code>
        );
      case "strong":
        return (
          <strong key={i} className="font-semibold text-[var(--t1)]">
            {spans(k.kids)}
          </strong>
        );
      case "em":
        return <em key={i}>{spans(k.kids)}</em>;
      case "link":
        return (
          <a key={i} className="link" href={k.href} target="_blank" rel="noopener noreferrer">
            {spans(k.kids)}
          </a>
        );
    }
  });
}

function List({ b }: { b: Extract<Block, { t: "list" }> }) {
  const items = b.items.map((it, i) => (
    <li key={i} className="pl-0.5">
      {spans(it.kids)}
      {it.sub && <List b={it.sub} />}
    </li>
  ));
  return b.ordered ? (
    <ol start={b.start} className="list-decimal space-y-1 pl-5 marker:text-[var(--t3)]">
      {items}
    </ol>
  ) : (
    <ul className="list-disc space-y-1 pl-5 marker:text-[var(--t3)]">{items}</ul>
  );
}

/**
 * What the agent said, with its Markdown shown as text is meant to be read.
 * It is built as elements from a tree (lib/markdown.ts): nothing in the
 * text can become HTML.
 */
export function Markdown({ text, className = "" }: { text: string; className?: string }) {
  return (
    <div className={`space-y-2 text-[13px] [overflow-wrap:anywhere] ${className}`}>
      {markdown(text).map((b, i) => {
        switch (b.t) {
          case "p":
            return (
              <p key={i} className="whitespace-pre-line">
                {spans(b.kids)}
              </p>
            );
          case "h":
            return (
              <p key={i} role="heading" aria-level={b.level + 2} className={`font-semibold text-[var(--t1)] ${b.level === 1 ? "text-[14.5px]" : ""}`}>
                {spans(b.kids)}
              </p>
            );
          case "list":
            return <List key={i} b={b} />;
          case "quote":
            return (
              <blockquote key={i} className="border-l-2 border-[var(--line-2)] pl-3 whitespace-pre-line text-[var(--t2)]">
                {spans(b.kids)}
              </blockquote>
            );
          case "pre":
            return (
              <pre key={i} className="overflow-x-auto rounded-lg bg-[#0c0c0c] p-2.5 font-mono text-[12px] text-[var(--t1)]">
                {b.text}
              </pre>
            );
          case "hr":
            return <hr key={i} className="border-[var(--line)]" />;
        }
      })}
    </div>
  );
}

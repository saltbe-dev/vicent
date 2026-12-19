import { useEffect, useRef, useState } from "react";
import type { Component, Frame, Token } from "../lib/api";
import { groups, hex, shortName } from "../lib/tokens";

/** The project's design tokens, editable without the agent, and its shared components. */
export function Library(p: {
  tokens: Token[];
  components: Component[];
  frames: Frame[];
  busy: boolean;
  onSet: (path: string, value: string) => Promise<void>;
  onHighlight: (frames: string[]) => void;
}) {
  const names = new Map(p.frames.map((f) => [f.id, f.name]));
  return (
    <div className="min-h-0 flex-1 space-y-6 overflow-y-auto p-4">
      {p.tokens.length === 0 && (
        <p className="text-[13px] text-[var(--t2)]">
          This project has no tokens.json. Ask the agent to “move the colors and sizes into design tokens”.
        </p>
      )}
      {groups(p.tokens).map(([g, list]) => (
        <section key={g}>
          <h3 className="label mb-2">{g}</h3>
          <ul className="space-y-1.5">
            {list.map((t) => (
              <TokenRow key={t.path} t={t} busy={p.busy} onSet={p.onSet} />
            ))}
          </ul>
        </section>
      ))}
      {p.tokens.length > 0 && (
        <p className="text-[11.5px] text-[var(--t3)]">
          Each change is its own step in History. In code: <code>var(--color-primary)</code> or <code>bg-primary</code>.
        </p>
      )}
      <section>
        <h3 className="label mb-2">Components</h3>
        {p.components.length === 0 ? (
          <p className="text-[13px] text-[var(--t2)]">
            No shared components in src/components yet. Select an element and choose “Make a component”.
          </p>
        ) : (
          <ul className="space-y-1">
            {p.components.map((c) => (
              <li
                key={c.file + c.name}
                className="rounded-xl px-2.5 py-2 hover:bg-[var(--panel-2)]"
                onMouseEnter={() => p.onHighlight(c.frames)}
                onMouseLeave={() => p.onHighlight([])}
                title={c.file}
              >
                <div className="flex items-center justify-between gap-2">
                  <span className="text-[13px] font-semibold">{c.name}</span>
                  <span className={`chip ${c.frames.length ? "chip-blue" : ""}`}>{c.frames.length ? `${c.frames.length} frame${c.frames.length === 1 ? "" : "s"}` : "Unused"}</span>
                </div>
                <div className="mt-0.5 flex items-center justify-between gap-2">
                  <span className="truncate font-mono text-[11.5px] text-[var(--t3)]">{c.file.replace(/^src\/components\//, "")}</span>
                  <span className="truncate text-[11.5px] text-[var(--t3)]">{c.frames.map((f) => names.get(f) ?? f).join(", ")}</span>
                </div>
              </li>
            ))}
          </ul>
        )}
      </section>
    </div>
  );
}

function TokenRow({ t, busy, onSet }: { t: Token; busy: boolean; onSet: (path: string, value: string) => Promise<void> }) {
  const [draft, setDraft] = useState(t.value);
  const timer = useRef<number>(undefined);
  useEffect(() => setDraft(t.value), [t.value]);
  const save = (v: string) => {
    window.clearTimeout(timer.current);
    if (v.trim() && v.trim() !== t.value) void onSet(t.path, v.trim()).catch(() => setDraft(t.value));
  };
  const color = t.type === "color" || t.path.startsWith("color.") ? hex(draft) : null;
  return (
    <li className="flex items-center gap-2" title={t.description ? `${t.description} (${t.var})` : t.var}>
      {t.type === "color" || t.path.startsWith("color.") ? (
        <label className="relative size-7 shrink-0 cursor-pointer overflow-hidden rounded-full border border-[var(--line-2)]" style={{ background: draft }}>
          <input
            type="color"
            className="absolute inset-0 cursor-pointer opacity-0"
            aria-label={`Pick ${t.path}`}
            disabled={busy || !color}
            value={color ?? "#000000"}
            onChange={(e) => {
              const v = e.target.value;
              setDraft(v);
              // Save once the person stops dragging.
              window.clearTimeout(timer.current);
              timer.current = window.setTimeout(() => save(v), 600);
            }}
          />
        </label>
      ) : (
        <Sample t={t} />
      )}
      <span className="min-w-0 flex-1 truncate text-[13px]">{shortName(t)}</span>
      <input
        className="input w-36 rounded-full py-1 font-mono text-[11.5px]"
        aria-label={t.path}
        value={draft}
        disabled={busy}
        onChange={(e) => setDraft(e.target.value)}
        onBlur={() => save(draft)}
        onKeyDown={(e) => {
          if (e.key === "Enter") (e.target as HTMLInputElement).blur();
          if (e.key === "Escape") setDraft(t.value);
        }}
      />
    </li>
  );
}

function Sample({ t }: { t: Token }) {
  const g = t.path.split(".")[0];
  if (g === "radius")
    return <span className="size-7 shrink-0 border-2 border-[var(--t2)] border-r-0 border-b-0" style={{ borderTopLeftRadius: t.value }} />;
  if (g === "font")
    return (
      <span className="grid size-7 shrink-0 place-items-center text-base" style={{ fontFamily: t.value }}>
        Aa
      </span>
    );
  return <span className="grid size-7 shrink-0 place-items-center text-xs text-[var(--t3)]">#</span>;
}

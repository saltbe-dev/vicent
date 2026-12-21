import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { ArrowUp, ChevronDown, ChevronRight, ChevronUp, Component, Minus, MoveVertical, Palette, Plus, Type, X } from "lucide-react";
import type { Token } from "../lib/api";
import { describe, fileLine, foldPath, nameParts, pickStep, placePanel, SHEET, sourceOf, type Box, type PickStep } from "../lib/pick";
import { shortName } from "../lib/tokens";
import type { Pick } from "./ProjectView";
import { AttachButton, AttachTray, useAttach, useDropFiles, uses } from "./Attach";
import type { Use } from "../lib/attach";

/** The request behind "Make a component". */
export const MAKE_COMPONENT =
  "Make this a reusable component in src/components (or use the one that already exists for it), with props for what changes between uses, and use it wherever the same pattern appears in the frames.";

/** A small change made with a click, without writing a request. */
export type QuickOp =
  | { kind: "text"; text: string }
  | { kind: "color"; on: "text" | "background"; token: string }
  | { kind: "space"; on: "padding" | "gap"; step: 1 | -1 };

interface Props {
  pick: Pick;
  frameName: string;
  busy: boolean;
  tokens: Token[];
  /** Where the picked element is on the canvas, and the canvas' size. */
  target: Box | null;
  /** Where its frame is on the canvas. */
  frame: Box | null;
  area: { width: number; height: number };
  /** Taps add to the selection. */
  more: boolean;
  /** Changes when the request field should take the focus. */
  focusSignal: number;
  onSend: (note: string, files?: { id: string; use?: Use }[]) => Promise<void>;
  /** Files may be attached (the project's id), and the CLI (what it reads). */
  attach?: { scope: string; cli?: string };
  /** The AI model picker, next to Send. */
  picker?: React.ReactNode;
  onCancel: () => void;
  onGo: (to: PickStep | number) => void;
  onPeek: (up: number | null) => void;
  onDrop: (index: number) => void;
  onMore: (on: boolean) => void;
  /** Answers "direct" when Vicent changed the code itself, "agent" when it asked the agent. */
  onQuick: (op: QuickOp) => Promise<"direct" | "agent">;
}

const WIDTH = 420;

/**
 * What was picked in a frame, and what to change: its name and where it
 * sits in the page, quick changes that need no request, and the request.
 * It stays next to the element without covering it.
 */
export function PickPanel(p: Props) {
  const [note, setNote] = useState("");
  const [sending, setSending] = useState(false);
  const att = useAttach(p.attach?.scope);
  const drop = useDropFiles(att);
  const [asking, setAsking] = useState(false);
  const [tool, setTool] = useState<"text" | "color" | "space" | null>(null);
  const [said, setSaid] = useState("");
  const [size, setSize] = useState({ width: 0, height: 0 });
  const form = useRef<HTMLFormElement>(null);
  const field = useRef<HTMLTextAreaElement>(null);

  const m = p.pick.msg;
  const move = m.kind === "move";
  const els = m.kind === "select" ? m.els : [m.el];
  const one = m.kind === "select" && els.length === 1 ? els[0] : null;
  const src = one ? sourceOf(one) : undefined;
  const narrow = p.area.width < SHEET;
  const id = els.map((e) => e.selector ?? e.tag).join("|");

  // A new element: its own quick changes, nothing said about the last one.
  useEffect(() => {
    setTool(null);
    setSaid("");
    // Point, then type: the request takes the keys. Not on a touch screen,
    // where that would open the keyboard over the page at every tap.
    if (!matchMedia("(pointer: coarse)").matches) field.current?.focus();
  }, [id, move]);
  useEffect(() => {
    if (p.focusSignal) field.current?.focus();
  }, [p.focusSignal]);

  useLayoutEffect(() => {
    const el = form.current;
    if (!el) return;
    const measure = () => setSize((s) => (s.width === el.offsetWidth && s.height === el.offsetHeight ? s : { width: el.offsetWidth, height: el.offsetHeight }));
    measure();
    const ro = new ResizeObserver(measure);
    ro.observe(el);
    return () => ro.disconnect();
  }, []);
  const at = placePanel(p.target, p.area, size, p.frame);

  const ready = !sending && !p.busy && !att.busy && (move || note.trim() !== "" || att.ready.length > 0);
  const send = async (text = note) => {
    if (sending || p.busy || att.busy || (!move && !text.trim() && !att.ready.length)) return;
    const files = uses(att, text, true);
    if (!files) {
      setAsking(true);
      return;
    }
    setAsking(false);
    setSending(true);
    try {
      await p.onSend(text, files.length ? files : undefined);
      att.clear();
    } finally {
      setSending(false);
    }
  };
  const quick = async (op: QuickOp) => {
    if (sending || p.busy) return;
    setSending(true);
    setSaid("");
    try {
      if ((await p.onQuick(op)) === "direct") setSaid("Changed. It is its own step in History.");
    } catch (e) {
      setSaid((e as Error).message);
    } finally {
      setSending(false);
    }
  };
  const keys = (e: React.KeyboardEvent, typing: boolean) => {
    const step = one ? pickStep(e.key, e.altKey, typing) : null;
    if (step) {
      e.preventDefault();
      p.onGo(step);
    } else if (e.key === "Escape") {
      e.preventDefault();
      e.stopPropagation();
      if (tool) setTool(null);
      else p.onCancel();
    }
  };

  return (
    <form
      ref={form}
      aria-label={move ? "Move an element" : "Change the selected element"}
      className="card absolute z-10 flex flex-col gap-2.5 border-[var(--line-2)] p-3 shadow-[0_18px_50px_rgba(0,0,0,.6)]"
      style={{ left: at.x, top: at.y, width: narrow ? p.area.width - 16 : WIDTH, opacity: size.height ? 1 : 0 }}
      onPointerDown={(e) => e.stopPropagation()}
      onKeyDown={(e) => {
        if (!(e.target instanceof HTMLTextAreaElement || e.target instanceof HTMLInputElement)) keys(e, false);
      }}
      onSubmit={(e) => {
        e.preventDefault();
        void send();
      }}
    >
      <div className="flex items-start gap-1">
        <div className="min-w-0 flex-1">
          {move ? (
            <p className="text-[13px] font-semibold">
              Move <Name name={describe(m.el)} /> <span className="font-normal text-[var(--t2)]">{m.where === "inside" ? "into" : m.where}</span> <Name name={describe(m.target)} />
            </p>
          ) : one ? (
            <nav aria-label="Where it is in the page" className="flex min-w-0 flex-wrap items-center gap-y-0.5 text-[12.5px]">
              {foldPath(m.kind === "select" && m.path.length ? m.path : [describe(one)]).map((s, i, all) =>
                s.up === 0 ? (
                  <span key={i} aria-current="true" className="min-w-0 truncate rounded-md px-1 py-0.5 text-[13px]">
                    <Name name={s.label} />
                  </span>
                ) : (
                  <span key={i} className="flex shrink-0 items-center">
                    <button
                      type="button"
                      className="crumb"
                      title={s.folded ? "Further up" : `Select ${s.label}`}
                      onClick={() => p.onGo(s.up)}
                      onPointerEnter={() => p.onPeek(s.up)}
                      onPointerLeave={() => p.onPeek(null)}
                      onFocus={() => p.onPeek(s.up)}
                      onBlur={() => p.onPeek(null)}
                    >
                      {nameParts(s.label).kind}
                    </button>
                    {i < all.length - 1 && <ChevronRight aria-hidden className="size-3 text-[var(--t3)]" strokeWidth={1.6} />}
                  </span>
                ),
              )}
            </nav>
          ) : (
            <>
              <p className="mb-1.5 text-[13px] font-semibold">{els.length} elements</p>
              <ul className="flex flex-wrap gap-1.5">
                {els.map((e, i) => (
                  <li key={i} className="chip max-w-full gap-1 py-0.5 pr-0.5 text-[var(--t1)]">
                    <span className="truncate">{describe(e)}</span>
                    <button type="button" className="chip-x" aria-label={`Leave out ${describe(e)}`} onClick={() => p.onDrop(i)}>
                      <X />
                    </button>
                  </li>
                ))}
              </ul>
            </>
          )}
          <p className="mt-0.5 truncate px-1 text-[11.5px] text-[var(--t3)]">
            {p.frameName}
            {src && <span className="font-mono"> · {fileLine(src)}</span>}
          </p>
        </div>
        {one && m.kind === "select" && (
          <>
            <button type="button" className="btn btn-ghost btn-icon shrink-0" disabled={m.path.length < 2} onClick={() => p.onGo("parent")} aria-label="Select what contains it" title="Select what contains it (↑)">
              <ChevronUp />
            </button>
            <button type="button" className="btn btn-ghost btn-icon shrink-0" disabled={!m.kids} onClick={() => p.onGo("child")} aria-label="Select what is inside it" title="Select what is inside it (↓)">
              <ChevronDown />
            </button>
          </>
        )}
        <button type="button" className="btn btn-ghost btn-icon shrink-0" onClick={p.onCancel} aria-label={move ? "Put it back" : "Deselect"} title={move ? "Put it back (Esc)" : "Deselect (Esc)"}>
          <X />
        </button>
      </div>

      {!move && (
        <div className="flex flex-wrap gap-1.5">
          {one && one.words && (
            <button type="button" className="btn btn-small" aria-pressed={tool === "text"} disabled={p.busy} onClick={() => setTool(tool === "text" ? null : "text")}>
              <Type /> Text
            </button>
          )}
          {one && (
            <>
              <button type="button" className="btn btn-small" aria-pressed={tool === "color"} disabled={p.busy} onClick={() => setTool(tool === "color" ? null : "color")}>
                <Palette /> Color
              </button>
              <button type="button" className="btn btn-small" aria-pressed={tool === "space"} disabled={p.busy} onClick={() => setTool(tool === "space" ? null : "space")}>
                <MoveVertical /> Spacing
              </button>
              <button type="button" className="btn btn-small" disabled={sending || p.busy} title="Turn this element into a shared component, used everywhere it appears" onClick={() => void send(MAKE_COMPONENT)}>
                <Component /> Make a component
              </button>
            </>
          )}
          <button
            type="button"
            className="btn btn-small"
            aria-pressed={p.more}
            title="Pick more elements to change together. With a mouse, Shift+click does the same."
            onClick={() => p.onMore(!p.more)}
          >
            <Plus /> {p.more ? "Adding" : "Add more"}
          </button>
        </div>
      )}

      {one && tool === "text" && <TextTool words={one.words ?? ""} busy={sending || p.busy} onSet={(text) => void quick({ kind: "text", text })} onKey={(e) => keys(e, true)} />}
      {one && tool === "color" && <ColorTool tokens={p.tokens} background={!clear(one.style?.["background-color"])} busy={sending || p.busy} onSet={(on, token) => void quick({ kind: "color", on, token })} />}
      {one && tool === "space" && <SpaceTool gap={/flex|grid/.test(one.style?.display ?? "")} busy={sending || p.busy} onStep={(on, step) => void quick({ kind: "space", on, step })} />}

      <p role="status" className={said ? "px-1 text-[12px] text-[var(--t2)]" : "sr-only"}>
        {said}
      </p>

      <div {...drop.props} className={`field-box flex flex-col gap-1 p-1.5 ${drop.over ? "outline-2 outline-[var(--orange)] outline-dashed" : ""}`}>
        <AttachTray a={att} choose cli={p.attach?.cli} asking={asking} />
        {asking && (
          <p role="alert" className="px-1 text-[12.5px] text-[var(--orange)]">
            What is each file for? Choose above.
          </p>
        )}
        <div className="flex items-end gap-2">
          <textarea
            onPaste={att.onPaste}
            ref={field}
            rows={narrow ? 1 : 2}
            aria-label={move ? "Notes for the move" : "What should change"}
            className="field-text quiet min-h-0 flex-1 resize-none bg-transparent px-2 py-1 text-[13px] placeholder:text-[var(--t3)]"
            placeholder={p.busy ? "The agent is still working…" : move ? "Notes (optional)" : els.length > 1 ? "What should change in all?" : "What should change?"}
            value={note}
            onChange={(e) => setNote(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter" && !e.shiftKey) {
                e.preventDefault();
                void send();
              } else keys(e, note !== "");
            }}
          />
          <AttachButton a={att} disabled={sending || p.busy} />
          {p.picker && <div className="max-w-[38%] min-w-0 shrink">{p.picker}</div>}
          <button className="btn btn-primary shrink-0" disabled={!ready} title="Send (Enter)">
            {sending ? "Sending…" : move ? "Move it" : "Send"} <ArrowUp />
          </button>
        </div>
      </div>
    </form>
  );
}

/** A name with its kind in front: "Button" strong, "Create task" after it. */
function Name({ name }: { name: string }) {
  const n = nameParts(name);
  return (
    <>
      <span className="font-semibold">{n.kind}</span>
      {n.says && <span className="font-normal text-[var(--t2)]"> · {n.says}</span>}
    </>
  );
}

function clear(color: string | undefined): boolean {
  return !color || color === "transparent" || /,\s*0\)$/.test(color) || /\/\s*0\)$/.test(color);
}

function TextTool(p: { words: string; busy: boolean; onSet: (text: string) => void; onKey: (e: React.KeyboardEvent) => void }) {
  const [text, setText] = useState(p.words);
  useEffect(() => setText(p.words), [p.words]);
  const changed = text.trim() !== "" && text.trim() !== p.words;
  return (
    <div className="flex gap-2">
      <input
        autoFocus
        aria-label="The element's text"
        className="input"
        value={text}
        maxLength={300}
        onChange={(e) => setText(e.target.value)}
        onFocus={(e) => e.target.select()}
        onKeyDown={(e) => {
          if (e.key === "Enter") {
            e.preventDefault();
            if (changed && !p.busy) p.onSet(text.trim());
          } else p.onKey(e);
        }}
      />
      <button type="button" className="btn shrink-0" disabled={!changed || p.busy} onClick={() => p.onSet(text.trim())}>
        Set text
      </button>
    </div>
  );
}

function ColorTool(p: { tokens: Token[]; background: boolean; busy: boolean; onSet: (on: "text" | "background", token: string) => void }) {
  const [on, setOn] = useState<"text" | "background">(p.background ? "background" : "text");
  const colors = p.tokens.filter((t) => t.var.startsWith("--color-"));
  if (!colors.length) return <p className="px-1 text-[12px] text-[var(--t2)]">This project has no color tokens yet. Ask for the color in words below.</p>;
  return (
    <div className="flex flex-wrap items-center gap-2">
      <div className="flex rounded-full border border-[var(--line)] p-0.5" role="group" aria-label="What to color">
        {(["text", "background"] as const).map((o) => (
          <button key={o} type="button" className="seg" aria-pressed={on === o} onClick={() => setOn(o)}>
            {o === "text" ? "Text" : "Background"}
          </button>
        ))}
      </div>
      <div className="flex flex-wrap gap-1">
        {colors.map((t) => (
          <button key={t.path} type="button" className="swatch" disabled={p.busy} aria-label={`${on === "text" ? "Text" : "Background"} color ${shortName(t)}`} title={`${shortName(t)}${t.description ? `: ${t.description}` : ""}`} onClick={() => p.onSet(on, t.path)}>
            <span style={{ background: t.value }} />
          </button>
        ))}
      </div>
    </div>
  );
}

function SpaceTool(p: { gap: boolean; busy: boolean; onStep: (on: "padding" | "gap", step: 1 | -1) => void }) {
  const row = (on: "padding" | "gap", label: string, hint: string) => (
    <div className="flex items-center gap-1.5" role="group" aria-label={label}>
      <span className="w-16 text-[12.5px] text-[var(--t2)]" title={hint}>
        {label}
      </span>
      <button type="button" className="btn btn-icon btn-small" disabled={p.busy} aria-label={`Less ${on}`} onClick={() => p.onStep(on, -1)}>
        <Minus />
      </button>
      <button type="button" className="btn btn-icon btn-small" disabled={p.busy} aria-label={`More ${on}`} onClick={() => p.onStep(on, 1)}>
        <Plus />
      </button>
    </div>
  );
  return (
    <div className="flex flex-wrap gap-x-5 gap-y-1.5">
      {row("padding", "Padding", "The room inside it, around what it holds")}
      {p.gap && row("gap", "Gap", "The room between the things it holds")}
    </div>
  );
}

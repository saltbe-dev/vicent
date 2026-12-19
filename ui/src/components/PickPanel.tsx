import { useState } from "react";
import { ArrowUp, Component } from "lucide-react";
import { describe, sourceOf } from "../lib/pick";
import type { Pick } from "./ProjectView";

/** What was picked in a frame, and what to change. */
/** The request behind "Make a component". */
export const MAKE_COMPONENT =
  "Make this a reusable component in src/components (or use the one that already exists for it), with props for what changes between uses, and use it wherever the same pattern appears in the frames.";

export function PickPanel(p: { pick: Pick; frameName: string; busy: boolean; onSend: (note: string) => Promise<void>; onCancel: () => void }) {
  const [note, setNote] = useState("");
  const [sending, setSending] = useState(false);
  const m = p.pick.msg;
  const move = m.kind === "move";
  const src = sourceOf(m.el);
  const ready = !sending && !p.busy && (move || note.trim() !== "");
  const send = async (text = note) => {
    if (sending || p.busy || (!move && !text.trim())) return;
    setSending(true);
    try {
      await p.onSend(text);
    } finally {
      setSending(false);
    }
  };
  return (
    <form
      className="card absolute inset-x-3 bottom-3 mx-auto max-w-xl border-[var(--line-2)] p-4 shadow-[0_20px_60px_rgba(0,0,0,.6)]"
      onSubmit={(e) => {
        e.preventDefault();
        void send();
      }}
    >
      <p className="mb-1 truncate text-[13px] font-semibold">
        <span className="chip chip-blue mr-2">{p.frameName}</span>
        {move ? (
          <>
            Move {describe(m.el)} {m.where} {describe(m.target)}
          </>
        ) : (
          describe(m.el)
        )}
      </p>
      {src && <p className="mb-3 truncate font-mono text-[11.5px] text-[var(--t3)]">{src}</p>}
      <textarea
        autoFocus
        rows={2}
        className="input mb-3 resize-none"
        placeholder={move ? "Notes (optional)" : "What should change? (e.g. more rounded, in every screen)"}
        value={note}
        onChange={(e) => setNote(e.target.value)}
        onKeyDown={(e) => {
          if (e.key === "Enter" && !e.shiftKey) {
            e.preventDefault();
            void send();
          } else if (e.key === "Escape") p.onCancel();
        }}
      />
      <div className="flex items-center justify-end gap-2">
        {p.busy && <span className="chip chip-orange mr-auto">The agent is still working</span>}
        {!move && !p.busy && (
          <button
            type="button"
            className="btn mr-auto"
            disabled={sending}
            title="Turn this element into a shared component, used everywhere it appears"
            onClick={() => void send(MAKE_COMPONENT)}
          >
            <Component /> Make a component
          </button>
        )}
        <button type="button" className="btn" onClick={p.onCancel}>
          {move ? "Undo" : "Cancel"}
        </button>
        <button className="btn btn-primary" disabled={!ready}>
          {sending ? "Sending…" : move ? "Move it" : "Send"} <ArrowUp />
        </button>
      </div>
    </form>
  );
}

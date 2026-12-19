import { useState } from "react";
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
      className="absolute inset-x-3 bottom-3 mx-auto max-w-xl rounded-xl border border-[var(--accent)]/50 bg-[var(--panel)] p-3 shadow-2xl"
      onSubmit={(e) => {
        e.preventDefault();
        void send();
      }}
    >
      <p className="mb-1 truncate text-sm">
        <span className="text-[var(--t3)]">{p.frameName} · </span>
        {move ? (
          <>
            Move {describe(m.el)} {m.where} {describe(m.target)}
          </>
        ) : (
          describe(m.el)
        )}
      </p>
      {src && <p className="mb-2 truncate font-mono text-xs text-[var(--t3)]">{src}</p>}
      <textarea
        autoFocus
        rows={2}
        className="input mb-2 resize-none"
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
        {p.busy && <span className="mr-auto text-xs text-[var(--t3)]">The agent is still working on the last request.</span>}
        {!move && !p.busy && (
          <button
            type="button"
            className="btn mr-auto"
            disabled={sending}
            title="Turn this element into a shared component, used everywhere it appears"
            onClick={() => void send(MAKE_COMPONENT)}
          >
            Make a component
          </button>
        )}
        <button type="button" className="btn" onClick={p.onCancel}>
          {move ? "Undo" : "Cancel"}
        </button>
        <button className="btn btn-primary" disabled={!ready}>
          {sending ? "Sending…" : move ? "Move it" : "Send"}
        </button>
      </div>
    </form>
  );
}

import { useState } from "react";
import { describe, sourceOf } from "../lib/pick";
import type { Pick } from "./ProjectView";

/** What was picked in a frame, and what to change. */
export function PickPanel(p: { pick: Pick; frameName: string; busy: boolean; onSend: (note: string) => Promise<void>; onCancel: () => void }) {
  const [note, setNote] = useState("");
  const [sending, setSending] = useState(false);
  const m = p.pick.msg;
  const move = m.kind === "move";
  const src = sourceOf(m.el);
  const ready = !sending && !p.busy && (move || note.trim() !== "");
  const send = async () => {
    if (!ready) return;
    setSending(true);
    try {
      await p.onSend(note);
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

import { Redo2, Undo2 } from "lucide-react";
import type { HistoryEntry } from "../lib/api";
import { actionOf, title } from "../lib/history";

/** Every change, newest first; each one can be undone on its own. */
export function History(p: { entries: HistoryEntry[]; busy: boolean; onUndo: (commit: string) => Promise<void> }) {
  return (
    <ul className="min-h-0 flex-1 space-y-0.5 overflow-y-auto p-2">
      {p.entries.map((e, i) => {
        const a = actionOf(e, p.entries, i);
        return (
          <li key={e.commit} className="flex items-start gap-3 rounded-xl px-3 py-2.5 hover:bg-[var(--panel-2)]">
            <div className="min-w-0 flex-1">
              <p className={`text-[13px] ${e.undone ? "text-[var(--t3)] line-through" : ""}`}>{title(e)}</p>
              <p className="mt-1 flex flex-wrap items-center gap-1.5 text-[11.5px] text-[var(--t3)]">
                {!e.vicent && <span className="chip chip-blue">Outside Vicent</span>}
                {e.undone && <span className="chip">Undone</span>}
                {new Date(e.when).toLocaleString()} · <span className="font-mono">{e.commit.slice(0, 7)}</span>
              </p>
            </div>
            {a && (
              <button type="button" className="btn shrink-0" disabled={p.busy} onClick={() => void p.onUndo(a.commit)}>
                {a.label.startsWith("Redo") ? <Redo2 /> : <Undo2 />} {a.label}
              </button>
            )}
          </li>
        );
      })}
    </ul>
  );
}

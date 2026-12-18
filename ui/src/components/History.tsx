import type { HistoryEntry } from "../lib/api";
import { actionOf, title } from "../lib/history";

/** Every change, newest first; each one can be undone on its own. */
export function History(p: { entries: HistoryEntry[]; busy: boolean; onUndo: (commit: string) => Promise<void> }) {
  return (
    <ul className="min-h-0 flex-1 divide-y divide-[var(--line)] overflow-y-auto">
      {p.entries.map((e, i) => {
        const a = actionOf(e, p.entries, i);
        return (
          <li key={e.commit} className="flex items-start gap-3 px-3 py-2.5">
            <div className="min-w-0 flex-1">
              <p className={`text-sm ${e.undone ? "text-[var(--t3)] line-through" : ""}`}>{title(e)}</p>
              <p className="text-xs text-[var(--t3)]">
                {new Date(e.when).toLocaleString()} · {e.commit.slice(0, 7)}
              </p>
            </div>
            {a && (
              <button type="button" className="btn shrink-0 text-xs" disabled={p.busy} onClick={() => void p.onUndo(a.commit)}>
                {a.label}
              </button>
            )}
          </li>
        );
      })}
    </ul>
  );
}

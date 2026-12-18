import type { HistoryEntry } from "./api";

/** What a history entry offers: undo it, redo it (undo its undo), or nothing. */
export function actionOf(e: HistoryEntry, all: HistoryEntry[], index: number): { label: "Undo" | "Redo"; commit: string } | null {
  if (!e.vicent || e.of) return null; // undos and redos are undone through what they changed
  if (index === all.length - 1 && all.length < 100) return null; // the project's start
  if (!e.undone) return { label: "Undo", commit: e.commit };
  const undo = all.find((x) => x.of === e.commit && !x.undone);
  return undo ? { label: "Redo", commit: undo.commit } : null;
}

/** The change Ctrl+Z undoes: the newest one still in effect. */
export function lastUndoable(all: HistoryEntry[]): HistoryEntry | undefined {
  return all.find((e, i) => actionOf(e, all, i)?.label === "Undo");
}

/** The subject without Vicent's prefix. */
export function title(e: HistoryEntry): string {
  return e.subject.replace(/^vicent: /, "");
}

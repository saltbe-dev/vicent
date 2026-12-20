// Vicent's own confirmation dialog, in place of the browser's confirm(): that
// one looks like nothing else here, stops the whole page while it is open,
// and on a phone shows the page's address. ask() opens <Dialogs/> (mounted
// once in App) and resolves when the person answers.

export interface Question {
  title: string;
  body?: string;
  /** The confirm button's text, a verb: "Remove", "Take back". */
  confirm: string;
  cancel?: string;
  /** Whether confirming deletes or removes something. */
  danger?: boolean;
}

export interface Asked extends Question {
  id: number;
  answer: (yes: boolean) => void;
}

let open: Asked[] = [];
let next = 1;
const listeners = new Set<(q: Asked[]) => void>();

function changed() {
  for (const l of listeners) l(open);
}

/** Asks the person; true when they confirm. One dialog shows at a time,
 * the others wait their turn. */
export function ask(q: Question): Promise<boolean> {
  return new Promise((resolve) => {
    const a: Asked = {
      ...q,
      id: next++,
      answer: (yes) => {
        open = open.filter((x) => x !== a);
        changed();
        resolve(yes);
      },
    };
    open = [...open, a];
    changed();
  });
}

export function listen(l: (q: Asked[]) => void): () => void {
  listeners.add(l);
  l(open);
  return () => listeners.delete(l);
}

/** What a key does in a dialog with `count` focusable controls, focus on
 * `at` (-1 when outside them; the last is the confirm button): Escape
 * cancels, Enter confirms (Enter on Cancel cancels), Tab and Shift+Tab go
 * round without leaving the dialog. */
export function dialogKey(
  key: string,
  shift: boolean,
  at: number,
  count: number,
  cancelAt: number,
): { do: "cancel" } | { do: "confirm" } | { do: "focus"; at: number } | null {
  if (key === "Escape") return { do: "cancel" };
  if (key === "Enter") return at === cancelAt ? { do: "cancel" } : { do: "confirm" };
  if (key === "Tab" && count > 0) {
    if (at < 0) return { do: "focus", at: shift ? count - 1 : 0 };
    return { do: "focus", at: (at + (shift ? count - 1 : 1)) % count };
  }
  return null;
}

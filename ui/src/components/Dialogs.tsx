import { useEffect, useId, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { dialogKey, listen, type Asked } from "../lib/ask";

/** Shows what ask() asks, one question at a time, over a page made inert:
 * focus stays in the dialog, Escape cancels, Enter confirms. On a phone it
 * is a sheet at the bottom, its buttons in reach of the thumb. */
export function Dialogs() {
  const [asked, setAsked] = useState<Asked[]>([]);
  useEffect(() => listen(setAsked), []);
  const q = asked[0];
  if (!q) return null;
  return createPortal(<Dialog key={q.id} q={q} />, document.body);
}

function Dialog({ q }: { q: Asked }) {
  const cancelRef = useRef<HTMLButtonElement>(null);
  const okRef = useRef<HTMLButtonElement>(null);
  const title = useId();
  const body = useId();

  useEffect(() => {
    const before = document.activeElement as HTMLElement | null;
    const root = document.getElementById("root");
    root?.setAttribute("inert", "");
    const overflow = document.body.style.overflow;
    document.body.style.overflow = "hidden";
    okRef.current?.focus();
    return () => {
      root?.removeAttribute("inert");
      document.body.style.overflow = overflow;
      // Back where the person was, when that is still on the page.
      if (before?.isConnected) before.focus();
    };
  }, []);

  const controls = () => [cancelRef.current, okRef.current].filter((x): x is HTMLButtonElement => !!x);
  const onKey = (e: React.KeyboardEvent) => {
    const els = controls();
    const at = els.indexOf(document.activeElement as HTMLButtonElement);
    const r = dialogKey(e.key, e.shiftKey, at, els.length, 0);
    if (!r) return;
    e.preventDefault();
    e.stopPropagation();
    if (r.do === "cancel") q.answer(false);
    else if (r.do === "confirm") q.answer(true);
    else els[r.at]?.focus();
  };

  return (
    <div
      className="fixed inset-0 z-50 grid items-end bg-black/70 backdrop-blur-sm sm:place-items-center sm:p-4"
      onPointerDown={(e) => {
        if (e.target === e.currentTarget) q.answer(false);
      }}
      onKeyDown={onKey}
    >
      <div
        role="alertdialog"
        aria-modal="true"
        aria-labelledby={title}
        aria-describedby={q.body ? body : undefined}
        className="card w-full rounded-b-none p-5 pb-[max(1.25rem,env(safe-area-inset-bottom))] sm:max-w-sm sm:rounded-b-[var(--radius)] sm:pb-5"
      >
        <h2 id={title} className="mb-1.5 text-[15px] font-semibold">
          {q.title}
        </h2>
        {q.body && (
          <p id={body} className="text-[13px] text-[var(--t2)]">
            {q.body}
          </p>
        )}
        <div className="mt-5 flex flex-col-reverse gap-2 sm:flex-row sm:justify-end">
          <button ref={cancelRef} type="button" className="btn justify-center h-11 sm:h-[2.125rem]" onClick={() => q.answer(false)}>
            {q.cancel ?? "Cancel"}
          </button>
          <button
            ref={okRef}
            type="button"
            className={`btn justify-center h-11 sm:h-[2.125rem] ${q.danger ? "btn-danger" : "btn-primary"}`}
            onClick={() => q.answer(true)}
          >
            {q.confirm}
          </button>
        </div>
      </div>
    </div>
  );
}

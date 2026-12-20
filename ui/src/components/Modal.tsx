import { useEffect, useId, useRef, useState, type ReactNode } from "react";
import { createPortal } from "react-dom";
import { X } from "lucide-react";
import { tabWraps } from "../lib/ask";

const FOCUSABLE = 'button:not(:disabled), [href], input:not(:disabled), select:not(:disabled), textarea:not(:disabled), [tabindex]:not([tabindex="-1"])';

/**
 * A window over the page for one task (a new frame, an export). The page
 * behind is inert, focus stays inside and goes back where it was, Escape
 * and a click outside close it (not while `busy`). On a phone it is a sheet
 * at the bottom, in reach of the thumb.
 */
export function Modal(p: { title: string; onClose: () => void; busy?: boolean; header?: ReactNode; children: ReactNode }) {
  const box = useRef<HTMLDivElement>(null);
  const title = useId();
  // What had the focus before the window took it (a field in it may ask for
  // the focus as soon as it is on the page).
  const [before] = useState(() => document.activeElement as HTMLElement | null);

  useEffect(() => {
    const root = document.getElementById("root");
    root?.setAttribute("inert", "");
    const overflow = document.body.style.overflow;
    document.body.style.overflow = "hidden";
    // A field that asks for the focus has it already; else the window takes it.
    if (!box.current?.contains(document.activeElement)) box.current?.focus();
    return () => {
      root?.removeAttribute("inert");
      document.body.style.overflow = overflow;
      if (before?.isConnected) before.focus();
    };
  }, [before]);

  const close = () => {
    if (!p.busy) p.onClose();
  };
  const onKey = (e: React.KeyboardEvent) => {
    if (e.key === "Escape") {
      e.stopPropagation();
      close();
      return;
    }
    if (e.key !== "Tab" || !box.current) return;
    const els = [...box.current.querySelectorAll<HTMLElement>(FOCUSABLE)].filter((el) => el.getClientRects().length > 0);
    const to = tabWraps(els.indexOf(document.activeElement as HTMLElement), els.length, e.shiftKey);
    if (to === null) return;
    e.preventDefault();
    els[to]?.focus();
  };

  return createPortal(
    <div
      className="fixed inset-0 z-40 grid items-end bg-black/70 backdrop-blur-sm sm:place-items-center sm:p-4"
      onPointerDown={(e) => {
        if (e.target === e.currentTarget) close();
      }}
      onKeyDown={onKey}
    >
      <div
        ref={box}
        role="dialog"
        aria-modal="true"
        aria-labelledby={title}
        tabIndex={-1}
        className="quiet card max-h-[92dvh] w-full overflow-y-auto rounded-b-none p-5 pb-[max(1.25rem,env(safe-area-inset-bottom))] outline-none sm:max-w-md sm:rounded-b-[var(--radius)] sm:pb-5"
      >
        <div className="mb-4 flex flex-wrap items-center gap-2">
          <h2 id={title} className="mr-auto text-[15px] font-semibold">
            {p.title}
          </h2>
          {p.header}
          <button type="button" className="btn btn-ghost btn-icon -my-1 -mr-2" aria-label="Close" disabled={p.busy} onClick={close}>
            <X />
          </button>
        </div>
        {p.children}
      </div>
    </div>,
    document.body,
  );
}

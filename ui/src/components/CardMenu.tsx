import { MoreHorizontal } from "lucide-react";
import { useEffect, useId, useRef, useState } from "react";
import { Modal } from "./Modal";

export interface MenuItem {
  label: string;
  danger?: boolean;
  onSelect: () => void;
}

/**
 * The "…" of a card: what can be done with it (rename, delete). A real menu:
 * arrows move, Enter chooses, Esc closes and gives the focus back.
 */
export function CardMenu({ name, items, className = "" }: { name: string; items: MenuItem[]; className?: string }) {
  const [open, setOpen] = useState(false);
  const btn = useRef<HTMLButtonElement>(null);
  const list = useRef<HTMLUListElement>(null);
  const id = useId();
  useEffect(() => {
    if (!open) return;
    list.current?.querySelector<HTMLButtonElement>("button")?.focus();
    const away = (e: PointerEvent) => {
      if (!list.current?.contains(e.target as Node) && !btn.current?.contains(e.target as Node)) setOpen(false);
    };
    document.addEventListener("pointerdown", away);
    return () => document.removeEventListener("pointerdown", away);
  }, [open]);
  const close = () => {
    setOpen(false);
    btn.current?.focus();
  };
  const onKey = (e: React.KeyboardEvent) => {
    const all = [...(list.current?.querySelectorAll<HTMLButtonElement>("button") ?? [])];
    const at = all.indexOf(document.activeElement as HTMLButtonElement);
    if (e.key === "Escape") {
      e.preventDefault();
      e.stopPropagation();
      close();
    } else if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault();
      all[(at + (e.key === "ArrowDown" ? 1 : all.length - 1)) % all.length]?.focus();
    } else if (e.key === "Tab") setOpen(false);
  };
  return (
    <div className={className || "relative"} onClick={(e) => e.stopPropagation()}>
      <button
        ref={btn}
        type="button"
        className="btn btn-ghost btn-icon"
        aria-label={`More for ${name}`}
        aria-haspopup="menu"
        aria-expanded={open}
        aria-controls={open ? id : undefined}
        onClick={() => setOpen((o) => !o)}
      >
        <MoreHorizontal />
      </button>
      {open && (
        <ul ref={list} id={id} role="menu" aria-label={name} onKeyDown={onKey} className="card absolute top-full right-0 z-30 mt-1 min-w-40 p-1 shadow-xl">
          {items.map((it) => (
            <li key={it.label} role="none">
              <button
                type="button"
                role="menuitem"
                className={`flex min-h-11 w-full items-center rounded-lg px-3 text-left text-[13px] hover:bg-[var(--panel-2)] focus-visible:bg-[var(--panel-2)] md:min-h-9 ${it.danger ? "text-[var(--danger)]" : ""}`}
                onClick={() => {
                  close();
                  it.onSelect();
                }}
              >
                {it.label}
              </button>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

/** Asks for a new name; Enter saves, Esc leaves. Says what went wrong next to the field. */
export function Rename({ name, what, onSave, onClose }: { name: string; what: string; onSave: (name: string) => Promise<unknown>; onClose: () => void }) {
  const [v, setV] = useState(name);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  const field = useId();
  return (
    <Modal title={`Rename ${what}`} onClose={onClose} busy={busy}>
      <form
        className="space-y-3"
        onSubmit={(e) => {
          e.preventDefault();
          if (!v.trim()) return setErr("Give it a name.");
          setBusy(true);
          onSave(v).then(onClose, (e: Error) => {
            setErr(e.message);
            setBusy(false);
          });
        }}
      >
        <label htmlFor={field} className="label">
          Name
        </label>
        <input
          id={field}
          className="input w-full"
          value={v}
          maxLength={80}
          autoFocus
          onFocus={(e) => e.target.select()}
          onChange={(e) => setV(e.target.value)}
          aria-invalid={!!err}
          aria-describedby={err ? field + "-e" : undefined}
        />
        {err && (
          <p id={field + "-e"} className="text-[13px] text-[var(--danger)]" role="alert">
            {err}
          </p>
        )}
        <div className="flex justify-end gap-2">
          <button type="button" className="btn" onClick={onClose} disabled={busy}>
            Cancel
          </button>
          <button className="btn btn-primary" disabled={busy || v.trim() === name}>
            Save
          </button>
        </div>
      </form>
    </Modal>
  );
}

/** The "…" of an item with a name: Rename, and remove (which asks first, in the caller's words). */
export function ItemMenu(p: { name: string; what: string; onRename?: (name: string) => Promise<unknown>; remove: string; onRemove: () => void; className?: string }) {
  const [renaming, setRenaming] = useState(false);
  const items: MenuItem[] = [];
  if (p.onRename) items.push({ label: "Rename", onSelect: () => setRenaming(true) });
  items.push({ label: p.remove, danger: true, onSelect: p.onRemove });
  return (
    <>
      <CardMenu name={p.name} items={items} className={p.className} />
      {renaming && p.onRename && <Rename name={p.name} what={p.what} onSave={p.onRename} onClose={() => setRenaming(false)} />}
    </>
  );
}

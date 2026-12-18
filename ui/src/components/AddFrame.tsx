import { useState } from "react";
import type { Preset } from "../lib/api";

/** Adding a frame: a name and a size. */
export function AddFrame(p: {
  presets: Preset[];
  taken: string[];
  onClose: () => void;
  onAdd: (f: { id: string; name: string; preset: string }) => Promise<void>;
}) {
  const [name, setName] = useState("");
  const [preset, setPreset] = useState(p.presets[0]?.id ?? "phone");
  const [error, setError] = useState("");
  const base =
    name
      .toLowerCase()
      .replace(/[^a-z0-9]+/g, "-")
      .replace(/^-+|-+$/g, "")
      .slice(0, 36) || "frame";
  let id = base;
  for (let n = 2; p.taken.includes(id); n++) id = `${base}-${n}`;
  return (
    <div className="fixed inset-0 z-20 grid place-items-center bg-black/60 p-4" onClick={p.onClose}>
      <form
        className="w-full max-w-md rounded-xl border border-[var(--line)] bg-[var(--panel)] p-4"
        onClick={(e) => e.stopPropagation()}
        onSubmit={(e) => {
          e.preventDefault();
          if (!name.trim()) return;
          p.onAdd({ id, name: name.trim(), preset }).catch((err: Error) => setError(err.message));
        }}
      >
        <h2 className="mb-3 font-semibold">New frame</h2>
        <input autoFocus className="input mb-3" placeholder="Name (Sign in)" value={name} onChange={(e) => setName(e.target.value)} />
        <div className="mb-3 grid grid-cols-2 gap-2 sm:grid-cols-3">
          {p.presets.map((pr) => (
            <button
              key={pr.id}
              type="button"
              aria-pressed={preset === pr.id}
              className="btn flex-col items-start"
              onClick={() => setPreset(pr.id)}
            >
              <span>{pr.name}</span>
              <span className="text-xs text-[var(--t3)]">
                {pr.width}×{pr.height}
              </span>
            </button>
          ))}
        </div>
        {error && <p className="mb-3 text-sm text-[var(--danger)]">{error}</p>}
        <div className="flex justify-end gap-2">
          <button type="button" className="btn" onClick={p.onClose}>
            Cancel
          </button>
          <button className="btn btn-primary" disabled={!name.trim()}>
            Add
          </button>
        </div>
      </form>
    </div>
  );
}

import { useState } from "react";
import type { Frame } from "../lib/api";
import { exportURL, type ExportFormat } from "../lib/export";

const FORMATS: { id: ExportFormat; name: string; hint: string }[] = [
  { id: "png", name: "PNG", hint: "An image per frame (a zip for several)" },
  { id: "pdf", name: "PDF", hint: "One document, a page per frame; text stays text" },
  { id: "pptx", name: "PowerPoint", hint: "A slide per frame, its text editable" },
];

/** Exporting frames to a file the browser downloads. */
export function Export(p: { project: string; name: string; frames: Frame[]; onClose: () => void }) {
  const [format, setFormat] = useState<ExportFormat>("pdf");
  const [chosen, setChosen] = useState<string[]>(p.frames.map((f) => f.id));
  const [scale, setScale] = useState<1 | 2>(2);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const toggle = (id: string) => setChosen((c) => (c.includes(id) ? c.filter((x) => x !== id) : [...c, id]));
  const run = async () => {
    setBusy(true);
    setError("");
    try {
      const ids = p.frames.map((f) => f.id).filter((id) => chosen.includes(id));
      const res = await fetch(exportURL(p.project, format, ids, scale), { credentials: "same-origin" });
      if (!res.ok) throw new Error(((await res.json().catch(() => ({}))) as { error?: string }).error ?? res.statusText);
      const name = /filename="([^"]+)"/.exec(res.headers.get("Content-Disposition") ?? "")?.[1] ?? `${p.name}.${format}`;
      const url = URL.createObjectURL(await res.blob());
      const a = document.createElement("a");
      a.href = url;
      a.download = name;
      a.click();
      setTimeout(() => URL.revokeObjectURL(url), 10_000);
      p.onClose();
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  };
  return (
    <div className="fixed inset-0 z-20 grid place-items-center bg-black/60 p-4" onClick={busy ? undefined : p.onClose}>
      <form
        className="w-full max-w-md rounded-xl border border-[var(--line)] bg-[var(--panel)] p-4"
        onClick={(e) => e.stopPropagation()}
        onSubmit={(e) => {
          e.preventDefault();
          void run();
        }}
      >
        <h2 className="mb-3 font-semibold">Export</h2>
        <div className="mb-3 grid grid-cols-3 gap-2">
          {FORMATS.map((f) => (
            <button key={f.id} type="button" aria-pressed={format === f.id} className="btn justify-center" onClick={() => setFormat(f.id)} title={f.hint}>
              {f.name}
            </button>
          ))}
        </div>
        <p className="mb-3 text-xs text-[var(--t3)]">{FORMATS.find((f) => f.id === format)?.hint}</p>
        {format === "png" && (
          <div className="mb-3 flex items-center gap-2 text-sm">
            <span className="text-[var(--t2)]">Size</span>
            {([1, 2] as const).map((s) => (
              <button key={s} type="button" aria-pressed={scale === s} className="btn" onClick={() => setScale(s)}>
                {s}×
              </button>
            ))}
          </div>
        )}
        <ul className="mb-3 max-h-56 space-y-1 overflow-y-auto">
          {p.frames.map((f) => (
            <li key={f.id}>
              <label className="flex items-center gap-2 text-sm">
                <input type="checkbox" checked={chosen.includes(f.id)} onChange={() => toggle(f.id)} />
                <span className="flex-1 truncate">{f.name}</span>
                <span className="text-xs text-[var(--t3)]">
                  {f.width}×{f.height}
                </span>
              </label>
            </li>
          ))}
        </ul>
        {error && <p className="mb-3 text-sm text-[var(--danger)]">{error}</p>}
        <div className="flex justify-end gap-2">
          <button type="button" className="btn" onClick={p.onClose} disabled={busy}>
            Cancel
          </button>
          <button className="btn btn-primary" disabled={busy || chosen.length === 0}>
            {busy ? "Rendering…" : `Export ${chosen.length} frame${chosen.length === 1 ? "" : "s"}`}
          </button>
        </div>
      </form>
    </div>
  );
}

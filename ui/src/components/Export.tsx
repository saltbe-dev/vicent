import { useState } from "react";
import type { Frame } from "../lib/api";
import { Modal } from "./Modal";
import { exportURL, MOVING, type ExportFormat } from "../lib/export";

const FORMATS: { id: ExportFormat; name: string; hint: string }[] = [
  { id: "png", name: "PNG", hint: "An image per frame (a zip for several)" },
  { id: "pdf", name: "PDF", hint: "One document, a page per frame; text stays text" },
  { id: "pptx", name: "PowerPoint", hint: "A slide per frame, its text editable (in a font every PowerPoint and Keynote has)" },
  { id: "pptx-images", name: "Exact slides", hint: "PowerPoint with each slide the frame's image: exactly as designed, nothing to edit. For presenting." },
  { id: "mp4", name: "MP4", hint: "A video of the frame playing, its animations included (a zip for several)" },
  { id: "gif", name: "GIF", hint: "The frame playing, as a GIF that loops: for chats and docs (a zip for several)" },
];

const SECONDS = [3, 5, 10, 15] as const;

/** Exporting frames to a file the browser downloads. */
export function Export(p: { project: string; name: string; frames: Frame[]; onClose: () => void }) {
  const [format, setFormat] = useState<ExportFormat>("pdf");
  const [chosen, setChosen] = useState<string[]>(p.frames.map((f) => f.id));
  const [scale, setScale] = useState<1 | 2>(2);
  const [seconds, setSeconds] = useState<number>(5);
  const moving = MOVING.includes(format);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const toggle = (id: string) => setChosen((c) => (c.includes(id) ? c.filter((x) => x !== id) : [...c, id]));
  const run = async () => {
    setBusy(true);
    setError("");
    try {
      const ids = p.frames.map((f) => f.id).filter((id) => chosen.includes(id));
      const res = await fetch(exportURL(p.project, format, ids, scale, seconds), { credentials: "same-origin" });
      if (!res.ok) throw new Error(((await res.json().catch(() => ({}))) as { error?: string }).error ?? res.statusText);
      const name = /filename="([^"]+)"/.exec(res.headers.get("Content-Disposition") ?? "")?.[1] ?? `${p.name}.${format === "pptx-images" ? "pptx" : format}`;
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
    <Modal title="Export" onClose={p.onClose} busy={busy}>
      <form
        onSubmit={(e) => {
          e.preventDefault();
          void run();
        }}
      >
        <div className="mb-3 grid grid-cols-2 gap-2 sm:grid-cols-3" role="group" aria-label="Format">
          {FORMATS.map((f) => (
            <button key={f.id} type="button" aria-pressed={format === f.id} className="btn justify-center" onClick={() => setFormat(f.id)} title={f.hint}>
              {f.name}
            </button>
          ))}
        </div>
        <p className="mb-3 text-[12px] text-[var(--t2)]">{FORMATS.find((f) => f.id === format)?.hint}</p>
        {moving && (
          <div className="mb-3 flex flex-wrap items-center gap-2 text-sm" role="group" aria-label="Length">
            <span className="text-[var(--t2)]">Length</span>
            {SECONDS.map((n) => (
              <button key={n} type="button" aria-pressed={seconds === n} className="btn" onClick={() => setSeconds(n)}>
                {n} s
              </button>
            ))}
          </div>
        )}
        {(format === "png" || format === "mp4") && (
          <div className="mb-3 flex items-center gap-2 text-sm" role="group" aria-label="Size">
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
              <label className="flex min-h-9 cursor-pointer items-center gap-2.5 rounded-lg px-1 text-[13px] hover:bg-[var(--panel-2)]">
                <input type="checkbox" className="size-4 accent-[var(--t1)]" checked={chosen.includes(f.id)} onChange={() => toggle(f.id)} />
                <span className="flex-1 truncate">{f.name}</span>
                <span className="text-xs text-[var(--t3)]">
                  {f.width}×{f.height}
                </span>
              </label>
            </li>
          ))}
        </ul>
        {busy && moving && (
          <p className="mb-3 text-[12px] text-[var(--t2)]" role="status">
            Playing each frame and recording it picture by picture: it takes a little longer than the video itself.
          </p>
        )}
        {error && (
          <p className="mb-3 text-[13px] text-[var(--danger)]" role="alert">
            Vicent could not export: {error}
          </p>
        )}
        <div className="flex flex-col-reverse gap-2 sm:flex-row sm:justify-end">
          <button type="button" className="btn justify-center" onClick={p.onClose} disabled={busy}>
            Cancel
          </button>
          <button className="btn btn-primary justify-center" disabled={busy || chosen.length === 0}>
            {busy ? (moving ? "Recording…" : "Rendering…") : `Export ${chosen.length} frame${chosen.length === 1 ? "" : "s"}`}
          </button>
        </div>
      </form>
    </Modal>
  );
}

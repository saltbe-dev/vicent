import { useState } from "react";
import type { Preset } from "../lib/api";
import { Modal } from "./Modal";

/** A link to a frame in a Figma file (Copy link to selection). */
export function figmaLink(s: string): boolean {
  try {
    const u = new URL(s.trim());
    return u.protocol === "https:" && /^(www\.)?figma\.com$/.test(u.host) && /^\/(design|file|proto)\//.test(u.pathname) && /^\d+[-:]\d+$/.test(u.searchParams.get("node-id") ?? "");
  } catch {
    return false;
  }
}

/** Adding a frame: a name and a size, or a frame from Figma for the agent to build. */
export function AddFrame(p: {
  presets: Preset[];
  taken: string[];
  onClose: () => void;
  onAdd: (f: { id: string; name: string; preset: string }) => Promise<void>;
  onFigma: (url: string, name: string) => Promise<void>;
}) {
  const [mode, setMode] = useState<"new" | "figma">("new");
  const [link, setLink] = useState("");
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
    <Modal
      title="New frame"
      onClose={p.onClose}
      header={
        <span className="flex items-center rounded-full border border-[var(--line)] p-0.5">
          <button type="button" className="seg" aria-pressed={mode === "new"} onClick={() => setMode("new")}>
            Blank
          </button>
          <button type="button" className="seg" aria-pressed={mode === "figma"} onClick={() => setMode("figma")}>
            From Figma
          </button>
        </span>
      }
    >
      <form
        onSubmit={(e) => {
          e.preventDefault();
          if (!name.trim()) return;
          setError("");
          if (mode === "figma") {
            if (figmaLink(link)) p.onFigma(link.trim(), name.trim()).catch((err: Error) => setError(err.message));
            return;
          }
          p.onAdd({ id, name: name.trim(), preset }).catch((err: Error) => setError(err.message));
        }}
      >
        <label htmlFor="frame-name" className="mb-1.5 block text-[12.5px] text-[var(--t2)]">
          What is this screen?
        </label>
        <input id="frame-name" autoFocus className="input mb-3" placeholder="Sign in" value={name} onChange={(e) => setName(e.target.value)} />
        {mode === "figma" ? (
          <>
            <input
              className="input mb-2"
              aria-label="Link to the frame in Figma"
              aria-invalid={!!link.trim() && !figmaLink(link)}
              placeholder="https://www.figma.com/design/…?node-id=…"
              value={link}
              onChange={(e) => setLink(e.target.value)}
            />
            {!!link.trim() && !figmaLink(link) && (
              <p className="mb-2 text-[12.5px] text-[var(--orange)]" role="status">
                That is not a link to one frame. In Figma, select the frame, then Copy link to selection.
              </p>
            )}
            <p className="mb-3 text-[12px] text-[var(--t2)]">
              In Figma, select the frame and use Copy link to selection. The agent reads it with the Figma MCP in your Claude Code (
              <code>claude mcp add --transport http figma https://mcp.figma.com/mcp</code>, then <code>/mcp</code> to sign in) and
              rebuilds it with this project's components and tokens. Vicent never sees your Figma sign-in, and never changes the
              Figma file. It is a starting point: images become placeholders.
            </p>
          </>
        ) : (
        <div className="mb-3 grid grid-cols-2 gap-2 sm:grid-cols-3" role="group" aria-label="Size">
          {p.presets.map((pr) => (
            <button
              key={pr.id}
              type="button"
              aria-pressed={preset === pr.id}
              className="btn h-auto flex-col items-start gap-0 rounded-2xl px-3 py-2"
              onClick={() => setPreset(pr.id)}
            >
              <span>{pr.name}</span>
              <span className="text-[11.5px] text-[var(--t3)]">
                {pr.width}×{pr.height}
              </span>
            </button>
          ))}
        </div>
        )}
        {error && (
          <p className="mb-3 text-[13px] text-[var(--danger)]" role="alert">
            {error}
          </p>
        )}
        <div className="flex flex-col-reverse gap-2 sm:flex-row sm:justify-end">
          <button type="button" className="btn justify-center" onClick={p.onClose}>
            Cancel
          </button>
          <button className="btn btn-primary justify-center" disabled={!name.trim() || (mode === "figma" && !figmaLink(link))}>
            {mode === "figma" ? "Import" : "Add"}
          </button>
        </div>
      </form>
    </Modal>
  );
}

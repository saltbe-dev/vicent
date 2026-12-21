import { FolderGit2, Plus, RefreshCw, X } from "lucide-react";
import { useCallback, useEffect, useRef, useState } from "react";
import { api, onEvent, refsApi, type BrandSheet, type Reference, type SheetItem } from "../lib/api";
import { ask } from "../lib/ask";
import { embed, tellBrine } from "../lib/embed";
import { Modal } from "./Modal";

/** Asks for a repo to read: Brine's picker inside Brine, a folder of the computer alone. */
export function useLookInRepo(project: string) {
  const [picking, setPicking] = useState(false);
  const look = () => (embed().embedded ? tellBrine({ vicentPickRepo: { project } }) : setPicking(true));
  const dialog = picking ? <PickFolder project={project} onClose={() => setPicking(false)} /> : null;
  return { look, dialog };
}

/**
 * The project's references (repos Vicent reads, only reads) and its brand
 * sheet, for the person to see and correct.
 */
export function BrandPanel({ project, onError }: { project: string; onError: (m: string) => void }) {
  const [refs, setRefs] = useState<Reference[] | null>(null);
  const [brand, setBrand] = useState<BrandSheet | undefined>();
  const [brands, setBrands] = useState<BrandSheet[]>([]);
  const [waiting, setWaiting] = useState(false);
  const { look, dialog } = useLookInRepo(project);
  // The parent's error handler changes every render; loading must not.
  const err = useRef(onError);
  err.current = onError;
  const load = useCallback(() => {
    refsApi.list(project).then(
      (r) => {
        setRefs(r.references);
        setBrand(r.brand);
        setBrands(r.brands ?? []);
        setWaiting(!!r.waiting);
      },
      (e: Error) => err.current(e.message),
    );
  }, [project]);
  useEffect(() => {
    load();
    return onEvent((e) => {
      if ((e.type === "references" && (!e.project || e.project === project)) || e.type === "models") load();
    });
  }, [load, project]);
  if (!refs) return <p className="p-4 text-[13px] text-[var(--t2)]">Loading the brand…</p>;
  const inBrine = embed().embedded;
  const others = brands.filter((b) => b.id !== brand?.id);
  return (
    <div className="min-h-0 flex-1 space-y-6 overflow-y-auto p-4 text-[13px]">
      <section aria-labelledby="repos-h">
        <div className="mb-2 flex items-center justify-between gap-2">
          <h2 id="repos-h" className="label">
            Repos
          </h2>
          <button type="button" className="btn btn-small" onClick={look}>
            <Plus /> Look in a repo
          </button>
        </div>
        {refs.length === 0 ? (
          <p className="text-[var(--t2)]">No repo yet. Add the brand's or product's repo: Vicent reads it, only reads, to get its colors, fonts and logo right. It never goes into your project or its exports.</p>
        ) : (
          <ul className="space-y-1.5">
            {refs.map((r) => (
              <li key={r.id} className="flex items-center gap-2 rounded-xl border border-[var(--line)] bg-[var(--panel-2)] px-3 py-2">
                <FolderGit2 className="size-4 shrink-0 text-[var(--t3)]" aria-hidden />
                <div className="min-w-0 flex-1">
                  <p className="truncate font-medium">{r.name}</p>
                  <p className="text-[12px] text-[var(--t3)]">
                    {r.files} files{r.left ? ` · ${r.left} left out (secrets or too big)` : ""}
                  </p>
                </div>
                <button
                  type="button"
                  className="btn btn-ghost btn-icon btn-small"
                  aria-label={`Update ${r.name}`}
                  title={inBrine ? "Update it from Brine" : "Read it again from its folder"}
                  onClick={() => (inBrine || r.source === "brine" ? tellBrine({ vicentPickRepo: { project } }) : refsApi.refresh(project, r.id).then(load, (e: Error) => onError(e.message)))}
                >
                  <RefreshCw />
                </button>
                <button
                  type="button"
                  className="btn btn-ghost btn-icon btn-small"
                  aria-label={`Remove ${r.name}`}
                  onClick={async () => {
                    if (await ask({ title: `Remove ${r.name}?`, body: "Vicent's read-only copy goes. The repo itself, your project and its brand sheet stay.", confirm: "Remove", danger: true }))
                      refsApi.remove(project, r.id).then(load, (e: Error) => onError(e.message));
                  }}
                >
                  <X />
                </button>
              </li>
            ))}
          </ul>
        )}
      </section>

      <section aria-labelledby="sheet-h">
        <h2 id="sheet-h" className="label mb-2">
          Brand sheet
        </h2>
        {brand ? (
          <SheetEditor key={brand.id + (brand.edited ? "e" : "")} sheet={brand} onSaved={load} onError={onError} />
        ) : (
          <p className="text-[var(--t2)]">{waiting ? "No AI is connected yet. The sheet will be made from the repo once one is." : refs.length ? "The agent makes it when it reads the repo: what the brand is, for whom, its voice, colors, fonts and logos." : "Made from a repo: add one above."}</p>
        )}
        {others.length > 0 && (
          <label className="mt-3 block">
            <span className="mb-1 block text-[12px] text-[var(--t2)]">{brand ? "Use another project's brand instead" : "Or use another project's brand"}</span>
            <select className="input" value="" onChange={(e) => e.target.value && refsApi.useSheet(project, e.target.value).then(load, (err: Error) => onError(err.message))}>
              <option value="">Choose a brand…</option>
              {others.map((b) => (
                <option key={b.id} value={b.id}>
                  {b.name}
                </option>
              ))}
            </select>
          </label>
        )}
      </section>
      {dialog}
    </div>
  );
}

/** The sheet, each line editable, with the file each thing was found in. */
function SheetEditor({ sheet, onSaved, onError }: { sheet: BrandSheet; onSaved: () => void; onError: (m: string) => void }) {
  const [s, setS] = useState<BrandSheet>({ ...sheet, colors: sheet.colors ?? [], fonts: sheet.fonts ?? [], logos: sheet.logos ?? [] });
  const [dirty, setDirty] = useState(false);
  const [busy, setBusy] = useState(false);
  const set = (next: BrandSheet) => {
    setS(next);
    setDirty(true);
  };
  const text = (key: "what" | "audience" | "voice", label: string) => (
    <label className="block">
      <span className="mb-1 block text-[12px] text-[var(--t2)]">{label}</span>
      <textarea className="input min-h-16 resize-y" value={s[key].value} onChange={(e) => set({ ...s, [key]: { ...s[key], value: e.target.value } })} />
      {s[key].file && <Found file={s[key].file} />}
    </label>
  );
  const list = (key: "colors" | "fonts" | "logos", label: string, add: string, swatch = false) => (
    <fieldset>
      <legend className="mb-1 text-[12px] text-[var(--t2)]">{label}</legend>
      {(s[key] ?? []).length === 0 && <p className="text-[12.5px] text-[var(--t3)]">None found.</p>}
      <ul className="space-y-1.5">
        {(s[key] ?? []).map((it, i) => (
          <li key={i} className="flex items-center gap-2">
            {swatch && <span className="size-6 shrink-0 rounded-md border border-[var(--line-2)]" style={{ background: /^#[0-9a-f]{3,8}$/i.test(it.value) ? it.value : "transparent" }} aria-hidden />}
            <div className="min-w-0 flex-1">
              <input
                className="input"
                aria-label={`${label}: ${it.name || it.value}`}
                value={it.value}
                onChange={(e) => set({ ...s, [key]: (s[key] ?? []).map((x, j) => (j === i ? { ...x, value: e.target.value } : x)) })}
              />
              <p className="mt-0.5 truncate text-[11.5px] text-[var(--t3)]">
                {it.name}
                {it.name && it.file ? " · " : ""}
                {it.file && `found in ${it.file}`}
              </p>
            </div>
            <button type="button" className="btn btn-ghost btn-icon btn-small" aria-label={`Remove ${it.name || it.value}`} onClick={() => set({ ...s, [key]: (s[key] ?? []).filter((_, j) => j !== i) })}>
              <X />
            </button>
          </li>
        ))}
      </ul>
      <button type="button" className="btn btn-ghost btn-small mt-1" onClick={() => set({ ...s, [key]: [...(s[key] ?? []), { value: "" } as SheetItem] })}>
        <Plus /> {add}
      </button>
    </fieldset>
  );
  return (
    <form
      className="space-y-4"
      onSubmit={(e) => {
        e.preventDefault();
        setBusy(true);
        refsApi
          .saveSheet({ ...s, colors: (s.colors ?? []).filter((c) => c.value.trim()), fonts: (s.fonts ?? []).filter((c) => c.value.trim()), logos: (s.logos ?? []).filter((c) => c.value.trim()) })
          .then(
            () => {
              setDirty(false);
              onSaved();
            },
            (err: Error) => onError(err.message),
          )
          .finally(() => setBusy(false));
      }}
    >
      <label className="block">
        <span className="mb-1 block text-[12px] text-[var(--t2)]">Name</span>
        <input className="input" value={s.name} onChange={(e) => set({ ...s, name: e.target.value })} />
      </label>
      {text("what", "What it is")}
      {text("audience", "For whom")}
      {text("voice", "Voice")}
      {list("colors", "Colors", "Add a color", true)}
      {list("fonts", "Fonts", "Add a font")}
      {list("logos", "Logo files", "Add a logo file")}
      <p className="text-[12px] text-[var(--t3)]">{sheet.edited ? "You corrected this sheet; the agent keeps it as you left it." : "Read by the agent. Correct what is wrong: every request of this project follows it."}</p>
      <button className="btn btn-primary w-full justify-center" disabled={!dirty || busy}>
        {busy ? "Saving…" : dirty ? "Save the corrections" : "Saved"}
      </button>
    </form>
  );
}

function Found({ file }: { file: string }) {
  return <p className="mt-0.5 truncate text-[11.5px] text-[var(--t3)]">found in {file}</p>;
}

/** Alone: a folder of this computer, inside one the person allowed. */
function PickFolder({ project, onClose }: { project: string; onClose: () => void }) {
  const [path, setPath] = useState("");
  const [folders, setFolders] = useState<string[]>([]);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  useEffect(() => {
    api.folders().then((r) => setFolders(r.folders), () => undefined);
  }, []);
  return (
    <Modal title="Look in a repo" onClose={onClose} busy={busy}>
      <form
        className="space-y-3 text-[13px]"
        onSubmit={(e) => {
          e.preventDefault();
          setBusy(true);
          setErr("");
          refsApi.add(project, path).then(onClose, (x: Error) => setErr(x.message)).finally(() => setBusy(false));
        }}
      >
        <p className="text-[var(--t2)]">The folder of the brand's or product's repo, inside a folder you allowed. Vicent copies the files Git keeps (never .env files or keys) and only reads them.</p>
        <label className="block">
          <span className="mb-1 block text-[12px] text-[var(--t2)]">Folder</span>
          <input className="input field" autoFocus value={path} onChange={(e) => setPath(e.target.value)} placeholder={folders[0] ? `${folders[0]}/…` : "/path/to/repo"} aria-invalid={!!err} aria-describedby={err ? "pick-err" : undefined} />
        </label>
        {err && (
          <p id="pick-err" role="alert" className="text-[var(--danger)]">
            {err}
          </p>
        )}
        {folders.length > 0 && (
          <div>
            <p className="mb-1 text-[12px] text-[var(--t2)]">Start from a folder you allowed</p>
            <ul className="flex flex-wrap gap-1.5">
              {folders.map((f) => (
                <li key={f}>
                  <button type="button" className="btn btn-small max-w-full" onClick={() => setPath(f + "/")}>
                    <span className="truncate">{f}</span>
                  </button>
                </li>
              ))}
            </ul>
          </div>
        )}
        <div className="flex justify-end gap-2">
          <button type="button" className="btn" onClick={onClose} disabled={busy}>
            Cancel
          </button>
          <button className="btn btn-primary" disabled={busy || !path.trim()}>
            {busy ? "Reading…" : "Read it"}
          </button>
        </div>
      </form>
    </Modal>
  );
}

import { ask } from "../lib/ask";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  ArrowLeft,
  Bookmark,
  Check,
  Copy,
  Download,
  FolderOutput,
  ImagePlus,
  Loader2,
  Pencil,
  Redo2,
  RotateCcw,
  Search,
  Square,
  Trash2,
  Undo2,
  Upload,
} from "lucide-react";
import { api, listen } from "../lib/api";
import { embed } from "../lib/embed";
import { sizeText } from "../lib/upload";
import { SendingList, useDrop, useSending } from "./Sending";
import { photoURL, presetsApi, previewURL, type Photo, type Preset } from "../lib/presets";
import {
  adjustCount,
  batchOf,
  batchProgress,
  canRedo,
  canUndo,
  defaultOut,
  exportURL,
  formatValue,
  GROUPS,
  normal,
  photosApi,
  PLAIN,
  renderURL,
  sameRecipe,
  undoKey,
  withAdjust,
  type Batch,
  type EditView,
  type Recipe,
  type Slider,
} from "../lib/photos";

/** The largest photo the daemon takes (presets.MaxPhoto). */
const MAX_PHOTO = 80 * 2 ** 20;

/** Photos: edit one (a preset and adjustments, with a live preview, undo
 * and versions), give several the same edit, and export batches as new
 * files. The person's own files are only read. */
export function Photos() {
  const [photos, setPhotos] = useState<Photo[]>([]);
  const [presets, setPresets] = useState<Preset[]>([]);
  const [open, setOpen] = useState<string | null>(null);
  const [selected, setSelected] = useState<string[]>([]);
  const [stamp, setStamp] = useState<Record<string, number>>({});
  const [error, setError] = useState("");
  const [batching, setBatching] = useState(false);
  const [batches, setBatches] = useState<Batch[]>([]);
  const files = useRef<HTMLInputElement>(null);

  const load = useCallback(() => {
    presetsApi.photos().then((r) => setPhotos(r.photos), (e: Error) => setError(e.message));
    presetsApi.list().then((r) => setPresets((r.presets ?? []).filter((p) => p.preview)), () => {});
  }, []);
  useEffect(() => {
    load();
    photosApi.batches().then((r) => setBatches(r.batches), () => {});
    return listen((e) => {
      if (e.type === "presets") load();
      if (e.type === "photos.batch") setBatches(((e.data as Batch[] | null) ?? []).map(batchOf));
      if (e.type === "photos.edit") {
        const id = (e.data as { photo: string }).photo;
        setStamp((s) => ({ ...s, [id]: Date.now() }));
      }
    });
  }, [load]);

  // Photos are sent with the browser: each shows how far it got and can be stopped.
  const sending = useSending<Photo>({
    path: (f) => `/api/image/photos?name=${encodeURIComponent(f.name)}`,
    limit: () => MAX_PHOTO,
    accepts: (name) => /\.(jpe?g|png|webp|tiff?)$/i.test(name),
    kinds: "a photo Vicent opens (JPEG, PNG, WebP or TIFF)",
    onSent: load,
  });
  const drop = useDrop((list) => void sending.add(list));
  const upload = (list: FileList | File[]) => {
    setError("");
    void sending.add(list);
  };
  const busy = sending.busy;

  const photo = photos.find((p) => p.id === open);
  if (photo)
    return (
      <Editor
        photo={photo}
        photos={photos}
        presets={presets}
        onBack={() => setOpen(null)}
        onError={setError}
        error={error}
      />
    );

  const toggle = (id: string) => setSelected((s) => (s.includes(id) ? s.filter((x) => x !== id) : [...s, id]));

  return (
    <div {...drop.props} className={drop.over ? "rounded-[var(--radius)] outline-2 outline-offset-8 outline-[var(--orange)] outline-dashed" : ""}>
      <header className="mb-6 flex flex-wrap items-center gap-3">
        <div className="mr-auto">
          <h1 className="text-xl font-semibold">Photos</h1>
          <p className="mt-1 text-[13px] text-[var(--t2)]">Edit with your presets and adjustments. Vicent works on its own copy: your files are never changed.</p>
        </div>
        {/* One main action: adding, until there is something to export. */}
        <button type="button" className={`btn ${photos.length === 0 ? "btn-primary" : ""}`} disabled={busy} onClick={() => files.current?.click()}>
          {busy ? <Loader2 className="animate-spin" /> : <Upload />} Add photos
        </button>
        {(photos.length > 0 || batching) && (
          <button type="button" className="btn btn-primary" onClick={() => setBatching((b) => !b)} aria-expanded={batching}>
            <FolderOutput /> Batch export
          </button>
        )}
        <input
          ref={files}
          type="file"
          multiple
          hidden
          accept="image/jpeg,image/png,image/webp,image/tiff"
          onChange={(e) => {
            if (e.target.files) void upload(e.target.files);
            e.target.value = "";
          }}
        />
      </header>
      {error && (
        <p className="card mb-4 border-[var(--danger)]/40 px-4 py-3 text-[13px] text-[var(--danger)]" role="alert">
          {error}
        </p>
      )}
      <SendingList list={sending.list} onCancel={sending.cancel} />
      {batching && <BatchPanel photos={photos} presets={presets} selected={selected} batches={batches} onError={setError} />}
      {!batching && batches.some((b) => b.running) && (
        <p className="mb-4 text-[13px] text-[var(--t2)]">
          <Loader2 className="mr-1 inline size-3.5 animate-spin" /> Batch export: {batchProgress(batches.find((b) => b.running)!)}
        </p>
      )}

      {photos.length === 0 ? (
        <button type="button" className="card grid w-full place-items-center px-6 py-16 text-center hover:border-[var(--line-2)]" onClick={() => files.current?.click()}>
          <ImagePlus className="mb-3 size-6 text-[var(--t3)]" strokeWidth={1.6} />
          <p className="mb-1 font-semibold">No photos yet</p>
          <p className="text-[13px] text-[var(--t2)]">
            Choose JPEG, PNG, WebP or TIFF photos, or drop them here (up to {sizeText(MAX_PHOTO)} each). Vicent keeps a copy; edits never touch your file.
          </p>
        </button>
      ) : (
        <>
          <p className="mb-3 text-[12px] text-[var(--t3)]">
            {selected.length ? `${selected.length} selected · ` : ""}Open a photo to edit it; tick photos to export or paste an edit to several.
            {selected.length > 0 && (
              <button type="button" className="ml-2 underline" onClick={() => setSelected([])}>
                Clear
              </button>
            )}
          </p>
          <ul className="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-4">
            {photos.map((p) => (
              <li key={p.id} className="card relative overflow-hidden">
                <button type="button" className="block w-full bg-[var(--panel-2)]" onClick={() => setOpen(p.id)} aria-label={`Edit ${p.name}`}>
                  <img
                    src={`/api/image/photos/${p.id}/render?edge=480&t=${stamp[p.id] ?? 0}`}
                    alt=""
                    loading="lazy"
                    className="aspect-[4/3] w-full object-cover"
                    draggable={false}
                  />
                </button>
                <label className="absolute top-2 left-2 grid size-6 cursor-pointer place-items-center rounded-full bg-black/55">
                  <input type="checkbox" className="size-3.5 accent-[var(--orange)]" checked={selected.includes(p.id)} onChange={() => toggle(p.id)} aria-label={`Select ${p.name}`} />
                </label>
                <div className="flex items-center gap-1 px-3 py-2">
                  <span className="min-w-0 flex-1 truncate text-[12.5px]" title={p.name}>
                    {p.name}
                  </span>
                  <button
                    type="button"
                    className="btn btn-ghost btn-icon"
                    aria-label={`Remove ${p.name} from Vicent`}
                    title="Remove Vicent's copy (your file stays)"
                    onClick={async () => {
                      if (!(await ask({ title: `Remove ${p.name}?`, body: "Vicent's copy and its edits and versions go. Your own file stays.", confirm: "Remove", danger: true }))) return;
                      presetsApi.removePhoto(p.id).then(() => {
                        setSelected((s) => s.filter((x) => x !== p.id));
                        load();
                      }, (e: Error) => setError(e.message));
                    }}
                  >
                    <Trash2 />
                  </button>
                </div>
              </li>
            ))}
          </ul>
        </>
      )}
    </div>
  );
}

/** The newest picture asked for wins: while one renders, only the last
 * asked waits (sliders move faster than pictures are made). */
function usePreview() {
  const [src, setSrc] = useState("");
  const [loading, setLoading] = useState(false);
  const next = useRef<string | null>(null);
  const busy = useRef(false);
  const shown = useRef("");
  const want = useCallback((url: string) => {
    next.current = url;
    if (busy.current) return;
    busy.current = true;
    setLoading(true);
    void (async () => {
      while (next.current) {
        const u = next.current;
        next.current = null;
        if (u === shown.current) continue;
        try {
          const res = await fetch(u, { credentials: "same-origin" });
          if (!res.ok) continue;
          const blob = await res.blob();
          const obj = URL.createObjectURL(blob);
          await new Promise<void>((ok) => {
            const img = new Image();
            img.onload = img.onerror = () => ok();
            img.src = obj;
          });
          shown.current = u;
          setSrc((old) => {
            if (old.startsWith("blob:")) URL.revokeObjectURL(old);
            return obj;
          });
        } catch {
          /* the next one may work */
        }
      }
      busy.current = false;
      setLoading(false);
    })();
  }, []);
  return { src, loading, want };
}

function Editor(p: { photo: Photo; photos: Photo[]; presets: Preset[]; onBack: () => void; onError: (m: string) => void; error: string }) {
  const id = p.photo.id;
  const [view, setView] = useState<EditView | null>(null);
  const [draft, setDraft] = useState<Recipe>(PLAIN);
  const [before, setBefore] = useState(false);
  const [tab, setTab] = useState<"adjust" | "history">("adjust");
  const [pasteTo, setPasteTo] = useState<string[] | null>(null);
  const { src, loading, want } = usePreview();
  const draftRef = useRef(draft);
  draftRef.current = draft;
  const viewRef = useRef(view);
  viewRef.current = view;
  const big = Math.min(2048, Math.max(p.photo.width, p.photo.height) || 2048);
  const fast = Math.min(big, 1024);

  const show = useCallback((r: Recipe, quick = false) => want(renderURL(id, r, quick ? fast : big)), [id, want, fast, big]);

  const took = useCallback(
    (v: EditView) => {
      setView(v);
      setDraft(normal(v.recipe));
      show(v.recipe);
    },
    [show],
  );

  useEffect(() => {
    document.querySelector("main")?.scrollTo(0, 0);
    setView(null);
    photosApi.edit(id).then(took, (e: Error) => p.onError(e.message));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [id]);

  const act = useCallback(
    async (f: () => Promise<EditView>) => {
      try {
        took(await f());
      } catch (e) {
        p.onError((e as Error).message);
      }
    },
    [took, p],
  );

  /** Saves the draft as a step, when it changed. */
  const commit = useCallback(
    (r?: Recipe) => {
      const rec = r ?? draftRef.current;
      const v = viewRef.current;
      if (v && sameRecipe(rec, v.recipe)) return;
      void act(() => photosApi.setEdit(id, rec));
    },
    [act, id],
  );

  const change = (r: Recipe, quick: boolean) => {
    setDraft(r);
    show(r, quick);
  };

  const undo = useCallback(() => {
    const v = viewRef.current;
    if (canUndo(v)) void act(() => photosApi.goto(id, v!.pos - 1));
  }, [act, id]);
  const redo = useCallback(() => {
    const v = viewRef.current;
    if (canRedo(v)) void act(() => photosApi.goto(id, v!.pos + 1));
  }, [act, id]);

  useEffect(() => {
    const on = (e: KeyboardEvent) => {
      const t = e.target as HTMLElement;
      if (t.closest("input[type=text], input[type=search], textarea, [contenteditable]")) return;
      const k = undoKey(e);
      if (!k) return;
      e.preventDefault();
      if (k === "undo") undo();
      else redo();
    };
    window.addEventListener("keydown", on);
    return () => window.removeEventListener("keydown", on);
  }, [undo, redo]);

  const preset = p.presets.find((x) => x.id === draft.preset);
  const dirty = view ? !sameRecipe(draft, view.recipe) : false;

  return (
    <div>
      <header className="mb-4 flex flex-wrap items-center gap-2">
        <button type="button" className="btn btn-ghost btn-icon" aria-label="Back to the photos" onClick={p.onBack}>
          <ArrowLeft />
        </button>
        <h1 className="mr-auto min-w-0 truncate text-lg font-semibold" title={p.photo.name}>
          {p.photo.name}
        </h1>
        <button type="button" className="btn btn-icon" aria-label="Undo" title="Undo (Ctrl+Z)" disabled={!canUndo(view)} onClick={undo}>
          <Undo2 />
        </button>
        <button type="button" className="btn btn-icon" aria-label="Redo" title="Redo (Ctrl+Shift+Z)" disabled={!canRedo(view)} onClick={redo}>
          <Redo2 />
        </button>
        <button type="button" className="btn" disabled={!view || sameRecipe(view.recipe, PLAIN)} onClick={() => commit(PLAIN)} title="Back to the photo as imported (a step you can undo)">
          <RotateCcw /> Reset
        </button>
        <button type="button" className="btn" onClick={() => setPasteTo(pasteTo ? null : [])} aria-expanded={!!pasteTo}>
          <Copy /> Paste to…
        </button>
        <a className="btn btn-primary" href={exportURL(id)} download>
          <Download /> Export
        </a>
      </header>
      {p.error && (
        <p className="card mb-4 border-[var(--danger)]/40 px-4 py-3 text-[13px] text-[var(--danger)]" role="alert">
          {p.error}
        </p>
      )}
      {view?.missing && (
        <p className="mb-4 text-[13px] text-[var(--orange)]">This edit used a preset that was removed from the library: the photo shows without it.</p>
      )}
      {pasteTo && (
        <PastePanel
          photos={p.photos.filter((x) => x.id !== id)}
          chosen={pasteTo}
          onChosen={setPasteTo}
          onPaste={async () => {
            try {
              await photosApi.apply(pasteTo, view!.recipe);
              setPasteTo(null);
            } catch (e) {
              p.onError((e as Error).message);
            }
          }}
        />
      )}

      {/* On a phone the photo stays in sight while the sliders scroll. */}
      <div className="grid grid-cols-1 gap-4 lg:grid-cols-[minmax(0,1fr)_20rem] lg:grid-rows-[auto_1fr] lg:items-start">
        <div className="sticky top-0 z-10 -mx-4 bg-[var(--bg)] px-4 pt-1 pb-2 sm:mx-0 sm:px-0 lg:static lg:col-start-1 lg:row-start-1 lg:p-0">
          <button
            type="button"
            className="relative block max-h-[42vh] w-full overflow-hidden rounded-[var(--radius)] bg-[var(--panel-2)] lg:max-h-none"
            onPointerDown={() => setBefore(true)}
            onPointerUp={() => setBefore(false)}
            onPointerLeave={() => setBefore(false)}
            onKeyDown={(e) => e.key === " " && setBefore(true)}
            onKeyUp={() => setBefore(false)}
            aria-label="The photo: hold to see it as imported"
            style={{ aspectRatio: `${p.photo.width || 3} / ${p.photo.height || 2}` }}
          >
            {before ? (
              <img src={photoURL(id, big)} alt="" className="size-full object-contain" draggable={false} />
            ) : (
              src && <img src={src} alt="" className="size-full object-contain" draggable={false} />
            )}
            <span className="pointer-events-none absolute bottom-2 left-2 rounded-full bg-black/60 px-2 py-0.5 text-[11px] text-white">
              {before ? "As imported" : "Hold to compare"}
            </span>
            {loading && <Loader2 className="absolute top-2 right-2 size-4 animate-spin text-white drop-shadow" />}
          </button>
        </div>
        <div className="lg:col-start-1 lg:row-start-2">
          <Versions id={id} view={view} act={act} onError={p.onError} />
        </div>

        <aside className="row-start-2 lg:col-start-2 lg:row-span-2 lg:row-start-1 lg:max-h-[calc(100vh-9rem)] lg:overflow-y-auto lg:pr-1">
          <div className="mb-3 flex gap-1" role="tablist">
            <button type="button" role="tab" className="btn flex-1" aria-pressed={tab === "adjust"} aria-selected={tab === "adjust"} onClick={() => setTab("adjust")}>
              Edit
            </button>
            <button type="button" role="tab" className="btn flex-1" aria-pressed={tab === "history"} aria-selected={tab === "history"} onClick={() => setTab("history")}>
              History {view ? `(${view.pos})` : ""}
            </button>
          </div>
          {tab === "adjust" ? (
            <div className="card px-4 py-3">
              <PresetPicker
                photo={id}
                presets={p.presets}
                value={draft.preset}
                onPick={(pid) => {
                  const r = normal({ ...draft, preset: pid, amount: pid ? (draft.preset ? draft.amount : 100) : 100 });
                  change(r, false);
                  commit(r);
                }}
              />
              {draft.preset && (
                <Range
                  s={{ key: "exposure", name: preset ? `Strength of ${preset.name}` : "Preset strength", min: 0, max: 100, step: 1 }}
                  value={draft.amount}
                  shown={`${Math.round(draft.amount)}%`}
                  reset={100}
                  onInput={(v) => change({ ...draft, amount: v }, true)}
                  onCommit={(v) => {
                    const r = { ...draftRef.current, amount: v ?? draftRef.current.amount };
                    change(r, false);
                    commit(r);
                  }}
                />
              )}
              {GROUPS.map((g) => (
                <section key={g.name} className="mt-4">
                  <h3 className="label mb-1">{g.name}</h3>
                  {g.sliders.map((s) => (
                    <Range
                      key={s.key}
                      s={s}
                      value={draft.adjust[s.key] ?? 0}
                      shown={formatValue(s.key, draft.adjust[s.key])}
                      reset={0}
                      onInput={(v) => change(withAdjust(draft, s.key, v), true)}
                      onCommit={(v) => {
                        const r = v === undefined ? draftRef.current : withAdjust(draftRef.current, s.key, v);
                        change(r, false);
                        commit(r);
                      }}
                    />
                  ))}
                </section>
              ))}
              <p className="mt-3 text-[11.5px] text-[var(--t3)]">
                {dirty ? "Saving…" : `${adjustCount(draft) === 1 ? "1 adjustment" : `${adjustCount(draft)} adjustments`}${draft.preset ? " and a preset" : ""}.`} Double-click a slider to reset it. Hold the photo to compare.
              </p>
            </div>
          ) : (
            <HistoryList view={view} onGoto={(pos) => void act(() => photosApi.goto(id, pos))} />
          )}
        </aside>
      </div>
    </div>
  );
}

export function Range(p: { s: Slider; value: number; shown: string; reset: number; onInput: (v: number) => void; onCommit: (v?: number) => void }) {
  const moved = useRef(false);
  const end = () => {
    if (moved.current) {
      moved.current = false;
      p.onCommit();
    }
  };
  const inputId = `range-${p.s.name.replace(/\W+/g, "-")}`;
  return (
    <div className="py-1" onDoubleClick={() => p.onCommit(p.reset)}>
      <div className="flex items-baseline justify-between text-[12.5px]">
        <label htmlFor={inputId} className="text-[var(--t2)]">
          {p.s.name}
        </label>
        <span className="font-mono text-[11.5px] tabular-nums text-[var(--t2)]">{p.shown}</span>
      </div>
      <input
        id={inputId}
        type="range"
        className="w-full accent-[var(--orange)]"
        min={p.s.min}
        max={p.s.max}
        step={p.s.step}
        value={p.value}
        onChange={(e) => {
          moved.current = true;
          p.onInput(Number(e.target.value));
        }}
        onPointerUp={end}
        onKeyUp={end}
        onBlur={end}
        onTouchEnd={end}
      />
    </div>
  );
}

export function PresetPicker(p: { photo: string; presets: Preset[]; value?: string; onPick: (id?: string) => void }) {
  const [q, setQ] = useState("");
  const shown = useMemo(() => {
    const t = q.trim().toLowerCase();
    return p.presets.filter((x) => !t || x.name.toLowerCase().includes(t) || x.tags.some((g) => g.includes(t)) || x.auto.some((g) => g.includes(t)));
  }, [q, p.presets]);
  return (
    <section>
      <h3 className="label mb-1">Preset</h3>
      {p.presets.length === 0 ? (
        <p className="text-[12.5px] text-[var(--t2)]">No presets yet: import them in Presets.</p>
      ) : (
        <>
          {p.presets.length > 6 && (
            <label className="mb-2 flex h-8 items-center gap-2 rounded-full border border-[var(--line)] px-3">
              <Search className="size-3.5 shrink-0 text-[var(--t3)]" />
              <input type="search" className="min-w-0 flex-1 bg-transparent text-[12.5px] outline-none" placeholder="Find a preset" value={q} onChange={(e) => setQ(e.target.value)} />
            </label>
          )}
          <ul className="grid max-h-64 grid-cols-3 gap-1.5 overflow-y-auto pr-1">
            <li>
              <button type="button" className="w-full text-left" aria-pressed={!p.value} onClick={() => p.onPick(undefined)}>
                <span className={`grid aspect-square place-items-center rounded-md bg-[var(--panel-2)] text-[11px] text-[var(--t3)] ${!p.value ? "ring-2 ring-[var(--orange)]" : ""}`}>None</span>
                <span className="mt-0.5 block truncate text-[11px]">No preset</span>
              </button>
            </li>
            {shown.map((x) => (
              <li key={x.id}>
                <button type="button" className="w-full text-left" aria-pressed={p.value === x.id} onClick={() => p.onPick(x.id)} title={x.description || x.name}>
                  <img
                    src={previewURL(x, p.photo, 160)}
                    alt=""
                    loading="lazy"
                    className={`aspect-square w-full rounded-md object-cover ${p.value === x.id ? "ring-2 ring-[var(--orange)]" : ""}`}
                    draggable={false}
                  />
                  <span className="mt-0.5 block truncate text-[11px]">{x.name}</span>
                </button>
              </li>
            ))}
          </ul>
        </>
      )}
    </section>
  );
}

export function HistoryList(p: { view: { states: { label: string; at: string }[]; pos: number } | null; onGoto: (pos: number) => void }) {
  if (!p.view) return null;
  const items = p.view.states.map((s, i) => ({ ...s, i })).reverse();
  return (
    <ol className="card max-h-[32rem] overflow-y-auto py-1" aria-label="History">
      {items.map((s) => (
        <li key={s.i}>
          <button
            type="button"
            className={`flex w-full items-center gap-2 px-4 py-1.5 text-left text-[12.5px] hover:bg-[var(--panel-2)] ${s.i > p.view!.pos ? "text-[var(--t3)]" : ""}`}
            aria-current={s.i === p.view!.pos}
            onClick={() => p.onGoto(s.i)}
          >
            <span className="w-4 shrink-0">{s.i === p.view!.pos && <Check className="size-3.5 text-[var(--orange)]" />}</span>
            <span className="min-w-0 flex-1 truncate">{s.label}</span>
            {s.at && !s.at.startsWith("0001") && <time className="shrink-0 text-[11px] text-[var(--t3)]">{new Date(s.at).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" })}</time>}
          </button>
        </li>
      ))}
    </ol>
  );
}

function Versions(p: { id: string; view: EditView | null; act: (f: () => Promise<EditView>) => Promise<void>; onError: (m: string) => void }) {
  const [name, setName] = useState("");
  const [renaming, setRenaming] = useState<string | null>(null);
  const [newName, setNewName] = useState("");
  if (!p.view) return null;
  const current = p.view.recipe;
  return (
    <section className="mt-4">
      <h3 className="label mb-2">Versions</h3>
      <form
        className="mb-2 flex gap-2"
        onSubmit={(e) => {
          e.preventDefault();
          void p.act(() => photosApi.saveVersion(p.id, name)).then(() => setName(""));
        }}
      >
        <input type="text" className="input h-8 flex-1 text-[12.5px]" placeholder={`Version ${p.view.versions.length + 1}`} value={name} onChange={(e) => setName(e.target.value)} />
        <button type="submit" className="btn">
          <Bookmark /> Save this version
        </button>
      </form>
      {p.view.versions.length === 0 ? (
        <p className="text-[12px] text-[var(--t3)]">Save a version to come back to it, or export it, whatever you do after.</p>
      ) : (
        <ul className="divide-y divide-[var(--line)] rounded-[var(--radius)] border border-[var(--line)]">
          {p.view.versions.map((v) => (
            <li key={v.id} className="flex items-center gap-1 px-3 py-1.5 text-[12.5px]">
              {renaming === v.id ? (
                <form
                  className="flex flex-1 gap-1"
                  onSubmit={(e) => {
                    e.preventDefault();
                    void p.act(() => photosApi.renameVersion(p.id, v.id, newName)).then(() => setRenaming(null));
                  }}
                >
                  <input type="text" className="input h-7 flex-1 text-[12.5px]" value={newName} autoFocus onChange={(e) => setNewName(e.target.value)} onKeyDown={(e) => e.key === "Escape" && setRenaming(null)} />
                  <button type="submit" className="btn btn-ghost btn-icon" aria-label="Save the name">
                    <Check />
                  </button>
                </form>
              ) : (
                <>
                  <span className="min-w-0 flex-1 truncate">
                    {v.name}
                    {sameRecipe(v.recipe, current) && <span className="ml-2 text-[11px] text-[var(--t3)]">(now)</span>}
                  </span>
                  <button type="button" className="btn btn-ghost" onClick={() => void p.act(() => photosApi.useVersion(p.id, v.id))}>
                    Use
                  </button>
                  <a className="btn btn-ghost btn-icon" href={exportURL(p.id, v.id)} download aria-label={`Export ${v.name}`} title="Export this version">
                    <Download />
                  </a>
                  <button
                    type="button"
                    className="btn btn-ghost btn-icon"
                    aria-label={`Rename ${v.name}`}
                    onClick={() => {
                      setRenaming(v.id);
                      setNewName(v.name);
                    }}
                  >
                    <Pencil />
                  </button>
                  <button type="button" className="btn btn-ghost btn-icon" aria-label={`Remove ${v.name}`} onClick={() => void p.act(() => photosApi.removeVersion(p.id, v.id))}>
                    <Trash2 />
                  </button>
                </>
              )}
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}

function PastePanel(p: { photos: Photo[]; chosen: string[]; onChosen: (ids: string[]) => void; onPaste: () => void }) {
  const toggle = (id: string) => p.onChosen(p.chosen.includes(id) ? p.chosen.filter((x) => x !== id) : [...p.chosen, id]);
  return (
    <div className="card mb-4 px-4 py-3">
      <p className="mb-2 text-[13px]">Give these photos this edit (each can undo it):</p>
      {p.photos.length === 0 ? (
        <p className="text-[12.5px] text-[var(--t3)]">Add more photos first.</p>
      ) : (
        <ul className="mb-3 flex flex-wrap gap-2">
          {p.photos.map((ph) => (
            <li key={ph.id}>
              <button type="button" className="btn" aria-pressed={p.chosen.includes(ph.id)} onClick={() => toggle(ph.id)}>
                {ph.name}
              </button>
            </li>
          ))}
        </ul>
      )}
      <div className="flex gap-2">
        <button type="button" className="btn btn-primary" disabled={!p.chosen.length} onClick={p.onPaste}>
          <Copy /> Paste to {p.chosen.length === 1 ? "1 photo" : `${p.chosen.length} photos`}
        </button>
        <button type="button" className="btn" onClick={() => p.onChosen(p.chosen.length === p.photos.length ? [] : p.photos.map((x) => x.id))}>
          {p.chosen.length === p.photos.length ? "None" : "All"}
        </button>
      </div>
    </div>
  );
}

const SIZES = [
  { edge: 0, name: "Full size" },
  { edge: 3840, name: "3840 px" },
  { edge: 2048, name: "2048 px" },
  { edge: 1080, name: "1080 px" },
];

function BatchPanel(p: { photos: Photo[]; presets: Preset[]; selected: string[]; batches: Batch[]; onError: (m: string) => void }) {
  // Inside Brine Vicent does not see the person's folders: the batch is of the
  // photos here, stays with Vicent, and is taken with Download.
  const inBrine = embed().embedded;
  const [source, setSource] = useState<"photos" | "folder">(inBrine || p.selected.length || !p.photos.length ? "photos" : "folder");
  const [folder, setFolder] = useState("");
  const [found, setFound] = useState<{ path: string; files: string[] } | null>(null);
  const [what, setWhat] = useState("own");
  const [amount, setAmount] = useState(100);
  const [out, setOut] = useState("");
  const [outTouched, setOutTouched] = useState(false);
  const [edge, setEdge] = useState(0);
  const [quality, setQuality] = useState(92);
  const [allowed, setAllowed] = useState<string[]>([]);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    api.folders().then((r) => setAllowed(r.folders), () => {});
  }, []);
  useEffect(() => {
    if (!outTouched) setOut(defaultOut(source === "folder" ? folder : "", allowed));
  }, [source, folder, allowed, outTouched]);
  useEffect(() => {
    if (source === "folder" && what === "own") setWhat(p.presets[0] ? `preset:${p.presets[0].id}` : "");
  }, [source, what, p.presets]);

  const count = source === "photos" ? p.selected.length : (found?.files.length ?? 0);
  const recipe = async (): Promise<Recipe | null> => {
    if (what === "own") return null;
    if (what.startsWith("preset:")) return { preset: what.slice(7), amount, adjust: {} };
    if (what.startsWith("photo:")) return (await photosApi.edit(what.slice(6))).recipe;
    throw new Error("choose what to apply");
  };

  const start = async () => {
    setBusy(true);
    try {
      await photosApi.startBatch({
        ...(source === "photos" ? { photos: p.selected } : { folder }),
        recipe: await recipe(),
        out: inBrine ? "" : out,
        edge,
        quality,
      });
    } catch (e) {
      p.onError((e as Error).message);
    } finally {
      setBusy(false);
    }
  };

  const running = p.batches.find((b) => b.running);

  return (
    <div className="card mb-5 px-4 py-4">
      <h2 className="mb-3 font-semibold">Batch export</h2>
      <p className="mb-3 text-[12.5px] text-[var(--t2)]">
        {inBrine
          ? "Makes new JPEGs of the photos you ticked, with each photo’s EXIF, to download as one .zip. Your own photos are not touched, and you can take a batch back."
          : "Writes new JPEGs into a folder you allowed, with each photo’s EXIF. Nothing is ever written over: a name that exists gets “(2)”. You can take a batch back."}
      </p>
      <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
        <fieldset>
          <legend className="label mb-1">Photos</legend>
          <div className="mb-2 flex gap-1">
            <button type="button" className="btn" aria-pressed={source === "photos"} onClick={() => setSource("photos")}>
              Selected here ({p.selected.length})
            </button>
            {!inBrine && (
              <button type="button" className="btn" aria-pressed={source === "folder"} onClick={() => setSource("folder")}>
                A folder
              </button>
            )}
          </div>
          {source === "folder" && (
            <>
              <form
                className="flex gap-1"
                onSubmit={(e) => {
                  e.preventDefault();
                  photosApi.folder(folder).then(setFound, (err: Error) => {
                    setFound(null);
                    p.onError(err.message);
                  });
                }}
              >
                <input type="text" className="input h-8 flex-1 font-mono text-[12px]" placeholder={allowed[0] ? `${allowed[0]}/shoot` : "/path/to/photos"} value={folder} onChange={(e) => (setFolder(e.target.value), setFound(null))} />
                <button type="submit" className="btn">
                  Look
                </button>
              </form>
              {found && <p className="mt-1 text-[12px] text-[var(--t2)]">{found.files.length === 1 ? "1 photo" : `${found.files.length} photos`} (JPEG, PNG, WebP, TIFF; not sub-folders).</p>}
            </>
          )}
          {source === "photos" && p.selected.length === 0 && <p className="text-[12px] text-[var(--t3)]">Tick photos below.</p>}
        </fieldset>
        <label className="block">
          <span className="label mb-1 block">Apply</span>
          <select className="input h-8 w-full text-[12.5px]" value={what} onChange={(e) => setWhat(e.target.value)}>
            {source === "photos" && <option value="own">Each photo’s own edit</option>}
            {p.photos.length > 0 && (
              <optgroup label="The edit of a photo">
                {p.photos.map((ph) => (
                  <option key={ph.id} value={`photo:${ph.id}`}>
                    {ph.name}
                  </option>
                ))}
              </optgroup>
            )}
            {p.presets.length > 0 && (
              <optgroup label="A preset">
                {p.presets.map((pr) => (
                  <option key={pr.id} value={`preset:${pr.id}`}>
                    {pr.name}
                  </option>
                ))}
              </optgroup>
            )}
          </select>
          {what.startsWith("preset:") && (
            <span className="mt-2 flex items-center gap-2 text-[12px] text-[var(--t2)]">
              Strength
              <input type="range" className="flex-1 accent-[var(--orange)]" min={0} max={100} value={amount} onChange={(e) => setAmount(Number(e.target.value))} />
              <span className="w-9 text-right font-mono">{amount}%</span>
            </span>
          )}
        </label>
        <label className={inBrine ? "hidden" : "block sm:col-span-2"}>
          <span className="label mb-1 block">Into the folder</span>
          <input
            type="text"
            className="input h-8 w-full font-mono text-[12px]"
            value={out}
            onChange={(e) => {
              setOut(e.target.value);
              setOutTouched(true);
            }}
          />
          <span className="mt-1 block text-[11.5px] text-[var(--t3)]">
            {allowed.length ? `Inside an allowed folder: ${allowed.join(", ")}. Made if it is not there.` : "Allow a folder first (Allowed folders)."}
          </span>
        </label>
        <label className="block">
          <span className="label mb-1 block">Size</span>
          <select className="input h-8 w-full text-[12.5px]" value={edge} onChange={(e) => setEdge(Number(e.target.value))}>
            {SIZES.map((s) => (
              <option key={s.edge} value={s.edge}>
                {s.name}
                {s.edge ? " (long edge)" : ""}
              </option>
            ))}
          </select>
        </label>
        <label className="block">
          <span className="label mb-1 block">JPEG quality</span>
          <select className="input h-8 w-full text-[12.5px]" value={quality} onChange={(e) => setQuality(Number(e.target.value))}>
            <option value={80}>80 (smaller)</option>
            <option value={92}>92</option>
            <option value={100}>100 (largest)</option>
          </select>
        </label>
      </div>
      <div className="mt-4 flex flex-wrap items-center gap-2">
        {running ? (
          <button type="button" className="btn" onClick={() => void photosApi.stopBatch(running.id)}>
            <Loader2 className="animate-spin" /> {batchProgress(running)} <Square className="size-3" />
          </button>
        ) : (
          <button type="button" className="btn btn-primary" disabled={busy || !count || (!inBrine && !out.trim()) || !what} onClick={() => void start()}>
            <FolderOutput /> Export {count === 1 ? "1 photo" : `${count} photos`}
          </button>
        )}
      </div>
      {p.batches.length > 0 && (
        <ul className="mt-4 divide-y divide-[var(--line)] border-t border-[var(--line)]">
          {p.batches.slice(0, 8).map((b) => (
            <li key={b.id} className="flex flex-wrap items-center gap-x-3 gap-y-1 py-2 text-[12.5px]">
              <span className="min-w-0 flex-1">
                <span className="block truncate">{b.label}</span>
                {!inBrine && (
                  <span className="block truncate font-mono text-[11px] text-[var(--t3)]" title={b.out}>
                    {b.out}
                  </span>
                )}
              </span>
              {b.running && <progress className="h-1.5 w-24 accent-[var(--orange)]" max={b.total} value={b.done} />}
              <span className="text-[var(--t2)]">{batchProgress(b)}</span>
              {inBrine && !b.running && !b.undone && b.files.length > 0 && (
                <a className="btn btn-primary" href={`/api/image/batches/${b.id}/zip`} download="Vicent photos.zip">
                  <Download /> Download
                </a>
              )}
              {!b.running && !b.undone && b.files.length > 0 && (
                <button
                  type="button"
                  className="btn btn-ghost"
                  onClick={async () => {
                    const n = b.files.length;
                    const one = n === 1;
                    const ok = await ask({
                      title: `Take back ${one ? "1 photo" : `${n} photos`}?`,
                      body: inBrine
                        ? `The exported ${one ? "photo is" : "photos are"} removed from Vicent. What you downloaded stays on your device, and your originals are not touched.`
                        : `The ${one ? "file" : "files"} this batch wrote in ${b.out} ${one ? "is" : "are"} removed. Any changed since ${one ? "is" : "are"} kept, and your originals are not touched.`,
                      confirm: "Take back",
                      danger: true,
                    });
                    if (!ok) return;
                    photosApi.undoBatch(b.id).then(() => {}, (e: Error) => p.onError(e.message));
                  }}
                >
                  <Undo2 /> Take back
                </button>
              )}
              {b.failed.length > 0 && (
                <details className="basis-full text-[11.5px] text-[var(--danger)]">
                  <summary>{b.failed.length} failed</summary>
                  <ul>
                    {b.failed.slice(0, 20).map((f, i) => (
                      <li key={i}>
                        {f.file}: {f.reason}
                      </li>
                    ))}
                  </ul>
                </details>
              )}
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

import { sizeText } from "../lib/upload";
import { ItemMenu } from "./CardMenu";
import { SendingList, useSending } from "./Sending";
import { AttachButton, AttachTray, useAttach, useDropFiles } from "./Attach";
import { ask } from "../lib/ask";
import { Markdown } from "./Markdown";
import { useCallback, useEffect, useRef, useState } from "react";
import { Download, ImagePlus, Loader2, Search, Sparkles, Square, Upload, Wand2, X } from "lucide-react";
import { listen } from "../lib/api";
import { ModelPicker } from "./ModelPicker";
import {
  ACCEPT,
  accepted,
  allTags,
  downloadURL,
  kindLabel,
  parseTags,
  photoURL,
  presetsApi,
  previewURL,
  SAMPLE,
  type DescribeStatus,
  type Photo,
  type Preset,
  type Skipped,
  type Suggestion,
} from "../lib/presets";

/** The largest files the daemon takes (presets.MaxFile, presets.MaxArchive). */
const MAX_PRESET = 32 * 2 ** 20;
const MAX_ARCHIVE = 256 * 2 ** 20;

/** The photo preset library: import, previews, AI descriptions, search, and
 * "which preset for this photo?". */
export function Presets() {
  const [presets, setPresets] = useState<Preset[]>([]);
  const [total, setTotal] = useState(0);
  const [terms, setTerms] = useState<string[]>([]);
  const [sample, setSample] = useState(SAMPLE);
  const [photos, setPhotos] = useState<Photo[]>([]);
  const [query, setQuery] = useState("");
  const [error, setError] = useState("");
  const [notice, setNotice] = useState<{ added: number; skipped: Skipped[] } | null>(null);
  const [drag, setDrag] = useState(false);
  const [describe, setDescribe] = useState<DescribeStatus | null>(null);
  const [suggesting, setSuggesting] = useState(false);
  const [open, setOpen] = useState<string | null>(null);
  const files = useRef<HTMLInputElement>(null);
  const sampleFile = useRef<HTMLInputElement>(null);
  const q = useRef(query);
  q.current = query;

  const load = useCallback(() => {
    const asked = q.current;
    presetsApi.list(asked).then(
      (r) => {
        if (asked !== q.current) return; // an older search
        setPresets(r.presets ?? []);
        setTerms(r.terms ?? []);
        setSample(r.sample);
      },
      (e: Error) => setError(e.message),
    );
    if (q.current) presetsApi.list().then((r) => setTotal(r.presets.length), () => {});
    presetsApi.photos().then((r) => setPhotos(r.photos), () => {});
  }, []);

  useEffect(() => {
    const t = setTimeout(load, query ? 180 : 0);
    if (!query) setTotal(-1);
    return () => clearTimeout(t);
  }, [query, load]);

  useEffect(() => {
    presetsApi.describeStatus().then((s) => setDescribe(s.total ? s : null), () => {});
    return listen((e) => {
      if (e.type === "presets") load();
      if (e.type === "presets.describe") setDescribe(e.data as DescribeStatus);
    });
  }, [load]);

  // Presets are sent with the browser: each file shows how far it got and can be stopped.
  const tally = useRef({ added: 0, skipped: [] as Skipped[] });
  const sending = useSending<{ added: Preset[]; skipped: Skipped[] }>({
    path: (f) => `/api/image/presets?name=${encodeURIComponent(f.name)}`,
    limit: (f) => (f.name.toLowerCase().endsWith(".zip") ? MAX_ARCHIVE : MAX_PRESET),
    accepts: accepted,
    kinds: "a preset Vicent reads (.xmp, .lrtemplate, .cube, .atn, or a .zip of them)",
    onSent: (r) => {
      tally.current.added += r.added.length;
      tally.current.skipped.push(...r.skipped);
    },
    onIdle: () => {
      const t = tally.current;
      tally.current = { added: 0, skipped: [] };
      if (t.added || t.skipped.length) setNotice(t);
      load();
    },
  });
  const busy = sending.busy;
  const importFiles = (list: FileList | File[]) => {
    setError("");
    void sending.add(list);
  };

  const undescribed = presets.filter((p) => !p.described).length;
  const running = describe?.running;
  const shownTotal = total < 0 ? presets.length : total;

  return (
    <div
      onDragOver={(e) => {
        if ([...e.dataTransfer.types].includes("Files")) {
          e.preventDefault();
          setDrag(true);
        }
      }}
      onDragLeave={(e) => {
        if (e.currentTarget === e.target) setDrag(false);
      }}
      onDrop={(e) => {
        e.preventDefault();
        setDrag(false);
        void importFiles(e.dataTransfer.files);
      }}
      className={drag ? "rounded-[var(--radius)] outline-2 outline-dashed outline-offset-8 outline-[var(--orange)]" : ""}
    >
      <header className="mb-6 flex flex-wrap items-center gap-3">
        <div className="mr-auto">
          <h1 className="text-xl font-semibold">Presets</h1>
          <p className="mt-1 text-[13px] text-[var(--t2)]">Lightroom presets, LUTs and Photoshop actions, each previewed on a photo. Drop files here to import (up to {sizeText(MAX_PRESET)} each, {sizeText(MAX_ARCHIVE)} for a .zip).</p>
        </div>
        {/* One main action: importing, until there is something to choose from. */}
        <button type="button" className={`btn ${shownTotal === 0 ? "btn-primary" : ""}`} disabled={busy} onClick={() => files.current?.click()}>
          {busy ? <Loader2 className="animate-spin" /> : <Upload />} Import
        </button>
        {shownTotal > 0 && (
          <button type="button" className="btn btn-primary" onClick={() => setSuggesting((s) => !s)} aria-expanded={suggesting}>
            <Wand2 /> Which preset for my photo?
          </button>
        )}
        <input
          ref={files}
          type="file"
          multiple
          hidden
          accept={ACCEPT.join(",")}
          onChange={(e) => {
            if (e.target.files) void importFiles(e.target.files);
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
      {notice && (
        <div className="card mb-4 flex items-start gap-3 px-4 py-3 text-[13px]" role="status">
          <div className="flex-1">
            <p>{notice.added === 1 ? "1 preset imported." : `${notice.added} presets imported.`}</p>
            {notice.skipped.length > 0 && (
              <ul className="mt-1 text-[var(--t2)]">
                {notice.skipped.slice(0, 8).map((s, i) => (
                  <li key={i}>
                    <span className="font-mono text-[12px]">{s.file}</span>: {s.reason}
                  </li>
                ))}
                {notice.skipped.length > 8 && <li>…and {notice.skipped.length - 8} more not imported.</li>}
              </ul>
            )}
          </div>
          <button type="button" className="btn btn-ghost btn-icon" aria-label="Close" onClick={() => setNotice(null)}>
            <X />
          </button>
        </div>
      )}

      {suggesting && <Suggest photos={photos} onPhotos={load} onError={setError} />}

      <div className="mb-5 flex flex-wrap items-center gap-3">
        <label className="flex h-[2.125rem] min-w-0 basis-full items-center gap-2 rounded-full border border-[var(--line)] bg-[var(--panel)] px-3.5 sm:max-w-md sm:flex-1 sm:basis-auto">
          <Search className="size-[15px] shrink-0 text-[var(--t3)]" strokeWidth={1.6} />
          <input
            className="min-w-0 flex-1 bg-transparent text-[13px] outline-none placeholder:text-[var(--t3)]"
            placeholder="Search: warm, high contrast, portrait"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            onKeyDown={(e) => e.key === "Escape" && setQuery("")}
          />
        </label>
        {running ? (
          <button type="button" className="btn" onClick={() => void presetsApi.stopDescribe()}>
            <Loader2 className="animate-spin" /> Describing {describe!.done}/{describe!.total} <Square className="size-3" />
          </button>
        ) : (
          undescribed > 0 && (
            <button type="button" className="btn" onClick={() => presetsApi.describe().then(setDescribe, (e: Error) => setError(e.message))}>
              <Sparkles /> Describe {undescribed === 1 ? "1 preset" : `${undescribed} presets`} with AI
            </button>
          )
        )}
        <SampleChooser
          sample={sample}
          photos={photos}
          onPick={(id) => presetsApi.setSample(id).then(load, (e: Error) => setError(e.message))}
          onUpload={() => sampleFile.current?.click()}
        />
        <input
          ref={sampleFile}
          type="file"
          hidden
          accept="image/jpeg,image/png,image/webp,image/tiff"
          onChange={async (e) => {
            const f = e.target.files?.[0];
            e.target.value = "";
            if (!f) return;
            try {
              const p = await presetsApi.addPhoto(f);
              await presetsApi.setSample(p.id);
              load();
            } catch (err) {
              setError((err as Error).message);
            }
          }}
        />
      </div>
      {describe?.error && !running && (
        <p className="mb-4 text-[13px] text-[var(--danger)]" role="alert">
          The AI stopped: {describe.error}
        </p>
      )}
      {query && terms.length > 0 && (
        <p className="mb-4 text-[12px] text-[var(--t3)]">
          Looking for {terms.map((t) => `“${t}”`).join(", ")} · {presets.length} of {shownTotal}
        </p>
      )}

      {presets.length === 0 ? (
        query ? (
          <p className="text-[13px] text-[var(--t2)]">No preset matches “{query}”.</p>
        ) : (
          <button type="button" className="card grid w-full place-items-center px-6 py-16 text-center hover:border-[var(--line-2)]" onClick={() => files.current?.click()}>
            <ImagePlus className="mb-3 size-6 text-[var(--t3)]" strokeWidth={1.6} />
            <p className="mb-1 font-semibold">No presets yet</p>
            <p className="text-[13px] text-[var(--t2)]">Import .xmp or .lrtemplate (Lightroom), .cube (LUT), .atn (Photoshop actions), or a .zip of them.</p>
          </button>
        )
      ) : (
        <ul className="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-3">
          {presets.map((p) => (
            <li key={p.id}>
              <PresetCard p={p} sample={sample} open={open === p.id} onOpen={() => setOpen(open === p.id ? null : p.id)} onError={setError} describing={!!running} />
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

function SampleChooser(p: { sample: string; photos: Photo[]; onPick: (id: string) => void; onUpload: () => void }) {
  return (
    <label className="flex items-center gap-2 text-[12px] text-[var(--t2)]">
      Previews on
      <select
        className="input h-[2.125rem] w-44 py-0 text-[12.5px]"
        value={p.sample}
        onChange={(e) => (e.target.value === "+" ? p.onUpload() : p.onPick(e.target.value))}
      >
        <option value={SAMPLE}>Vicent’s sample</option>
        {p.photos.map((ph) => (
          <option key={ph.id} value={ph.id}>
            {ph.name}
          </option>
        ))}
        <option value="+">Use a photo of mine…</option>
      </select>
    </label>
  );
}

/** Hold to see the photo without the preset. */
function Compare(p: { before: string; after: string; alt: string; className?: string }) {
  const [hold, setHold] = useState(false);
  return (
    <button
      type="button"
      className={`group relative block w-full overflow-hidden bg-[var(--panel-2)] ${p.className ?? ""}`}
      onPointerDown={() => setHold(true)}
      onPointerUp={() => setHold(false)}
      onPointerLeave={() => setHold(false)}
      onKeyDown={(e) => e.key === " " && setHold(true)}
      onKeyUp={() => setHold(false)}
      aria-label={`${p.alt}: hold to see the photo without it`}
    >
      <img src={hold ? p.before : p.after} alt={p.alt} loading="lazy" className="aspect-[3/2] w-full object-cover" draggable={false} />
      <span className="pointer-events-none absolute bottom-2 left-2 rounded-full bg-black/60 px-2 py-0.5 text-[11px] text-white opacity-0 transition-opacity group-hover:opacity-100">
        {hold ? "Original" : "Hold to compare"}
      </span>
    </button>
  );
}

function PresetCard(p: { p: Preset; sample: string; open: boolean; onOpen: () => void; onError: (m: string) => void; describing: boolean }) {
  const { p: pr } = p;
  const [editing, setEditing] = useState(false);
  const [tags, setTags] = useState("");
  const [desc, setDesc] = useState("");
  const save = async () => {
    try {
      await presetsApi.edit(pr.id, { tags: parseTags(tags), description: desc });
      setEditing(false);
    } catch (e) {
      p.onError((e as Error).message);
    }
  };
  return (
    <article className="card flex h-full flex-col overflow-hidden">
      {pr.preview ? (
        <Compare before={photoURL(p.sample, 640)} after={previewURL(pr, p.sample, 640)} alt={pr.name} />
      ) : (
        <div className="grid aspect-[3/2] place-items-center bg-[var(--panel-2)] px-6 text-center text-[12.5px] text-[var(--t2)]">
          <div>
            <p className="mb-1 font-semibold text-[var(--t1)]">{pr.actions?.length ?? 0} actions</p>
            Runs in Photoshop only: no preview here.
          </div>
        </div>
      )}
      <div className="flex flex-1 flex-col gap-2 p-4">
        <div className="flex items-start gap-2">
          <h2 className="min-w-0 flex-1 truncate text-[14px] font-semibold" title={pr.name}>
            {pr.name}
          </h2>
          <span className={`chip ${pr.kind === "lut" ? "chip-blue" : pr.kind === "action" ? "chip-orange" : "chip-green"}`}>{kindLabel(pr.kind)}</span>
        </div>
        {pr.group && <p className="-mt-1 truncate text-[12px] text-[var(--t3)]">{pr.group}</p>}
        {editing ? (
          <form
            className="space-y-2"
            onSubmit={(e) => {
              e.preventDefault();
              void save();
            }}
          >
            <textarea className="input min-h-16 text-[12.5px]" value={desc} onChange={(e) => setDesc(e.target.value)} placeholder="Description" />
            <input className="input text-[12.5px]" value={tags} onChange={(e) => setTags(e.target.value)} placeholder="Tags, with commas" />
            <div className="flex gap-2">
              <button className="btn btn-primary">Save</button>
              <button type="button" className="btn" onClick={() => setEditing(false)}>
                Cancel
              </button>
            </div>
          </form>
        ) : (
          <>
            {pr.description ? (
              <p className="text-[12.5px] leading-relaxed text-[var(--t2)]">{pr.description}</p>
            ) : (
              <p className="text-[12.5px] text-[var(--t3)]">{p.describing ? "The AI is describing it…" : "Not described yet."}</p>
            )}
            <ul className="flex flex-wrap gap-1.5" aria-label="Tags">
              {allTags(pr).map(({ tag, auto }) => (
                <li
                  key={tag}
                  className={`chip ${pr.matched?.includes(tag) ? "chip-orange" : ""}`}
                  title={auto ? "Measured on the sample photo" : undefined}
                  style={auto && !pr.matched?.includes(tag) ? { opacity: 0.7 } : undefined}
                >
                  {tag}
                </li>
              ))}
            </ul>
          </>
        )}
        {pr.unsupported && pr.unsupported.length > 0 && (
          <p className="text-[11.5px] text-[var(--t3)]">Preview without {pr.unsupported.join(", ")}.</p>
        )}
        <div className="mt-auto flex items-center gap-1 pt-1">
          <button type="button" className="btn btn-ghost px-2 text-[12px]" onClick={p.onOpen} aria-expanded={p.open}>
            {p.open ? "Hide settings" : pr.kind === "action" ? "Actions" : "Settings"}
          </button>
          <span className="flex-1" />
          <button
            type="button"
            className="btn btn-ghost btn-icon"
            aria-label={`Describe ${pr.name} with AI`}
            title="Describe with AI"
            disabled={p.describing}
            onClick={() => presetsApi.describe([pr.id]).catch((e: Error) => p.onError(e.message))}
          >
            <Sparkles />
          </button>
          <button
            type="button"
            className="btn btn-ghost px-2 text-[12px]"
            onClick={() => {
              setTags((pr.tags ?? []).join(", "));
              setDesc(pr.description ?? "");
              setEditing(true);
            }}
          >
            Edit
          </button>
          <ItemMenu
            name={pr.name}
            what="preset"
            onRename={(n) => presetsApi.edit(pr.id, { name: n.trim() })}
            remove="Remove from the library"
            onRemove={async () => {
              if (await ask({ title: `Remove “${pr.name}”?`, body: "It leaves the library. Your own file is not touched.", confirm: "Remove", danger: true }))
                presetsApi.remove(pr.id).catch((e: Error) => p.onError(e.message));
            }}
          />
        </div>
        {p.open && (
          <ul className="max-h-52 overflow-y-auto border-t border-[var(--line)] pt-2 font-mono text-[11.5px] leading-5 text-[var(--t2)]">
            {(pr.settings ?? []).map((s, i) => (
              <li key={i}>{s}</li>
            ))}
            {pr.partial && <li className="text-[var(--t3)]">(only part of this set could be read)</li>}
          </ul>
        )}
      </div>
    </article>
  );
}

/** "Which preset for this photo?": the AI picks from the library; each pick
 * side by side with the photo. */
function Suggest(p: { photos: Photo[]; onPhotos: () => void; onError: (m: string) => void }) {
  // The whole library, whatever the search below shows.
  const [library, setLibrary] = useState<Preset[]>([]);
  useEffect(() => {
    presetsApi.list().then((r) => setLibrary(r.presets ?? []), () => {});
    return listen((e) => {
      if (e.type === "presets") presetsApi.list().then((r) => setLibrary(r.presets ?? []), () => {});
    });
  }, []);
  const [photo, setPhoto] = useState<string>(p.photos[0]?.id ?? "");
  const [note, setNote] = useState("");
  // Pictures whose look to follow.
  const att = useAttach("photos", true);
  const drop = useDropFiles(att);
  const [busy, setBusy] = useState(false);
  const [res, setRes] = useState<Suggestion | null>(null);
  const [all, setAll] = useState(false);
  const file = useRef<HTMLInputElement>(null);
  const byId = new Map(library.map((x) => [x.id, x]));
  const previewable = library.filter((x) => x.preview);

  useEffect(() => {
    if (!photo && p.photos[0]) setPhoto(p.photos[0].id);
  }, [p.photos, photo]);

  const upload = async (f: File) => {
    setBusy(true);
    try {
      const ph = await presetsApi.addPhoto(f);
      setPhoto(ph.id);
      setRes(null);
      p.onPhotos();
    } catch (e) {
      p.onError((e as Error).message);
    } finally {
      setBusy(false);
    }
  };

  const ask = async () => {
    setBusy(true);
    setRes(null);
    try {
      setRes(await presetsApi.suggest(photo, note, att.ready.length ? att.ready.map((x) => ({ id: x.id! })) : undefined));
    } catch (e) {
      p.onError((e as Error).message);
    } finally {
      setBusy(false);
    }
  };

  return (
    <section className="card mb-6 space-y-4 p-5">
      <div className="flex flex-wrap items-end gap-3">
        <div className="flex items-center gap-3">
          {photo ? (
            <img src={photoURL(photo, 160)} alt="Your photo" className="size-16 rounded-xl object-cover" />
          ) : (
            <div className="grid size-16 place-items-center rounded-xl border border-dashed border-[var(--line-2)] text-[var(--t3)]">
              <ImagePlus className="size-5" strokeWidth={1.6} />
            </div>
          )}
          <div className="space-y-1.5">
            <p className="label">Your photo</p>
            <div className="flex gap-2">
              {p.photos.length > 0 && (
                <select className="input h-8 w-40 py-0 text-[12.5px]" value={photo} onChange={(e) => (setPhoto(e.target.value), setRes(null))} aria-label="Photo">
                  {p.photos.map((ph) => (
                    <option key={ph.id} value={ph.id}>
                      {ph.name}
                    </option>
                  ))}
                </select>
              )}
              <button type="button" className="btn h-8" disabled={busy} onClick={() => file.current?.click()}>
                <Upload /> Choose
              </button>
            </div>
          </div>
        </div>
        <input
          ref={file}
          type="file"
          hidden
          accept="image/jpeg,image/png,image/webp,image/tiff"
          onChange={(e) => {
            const f = e.target.files?.[0];
            e.target.value = "";
            if (f) void upload(f);
          }}
        />
        <form
          className="flex min-w-64 flex-1 gap-2"
          onSubmit={(e) => {
            e.preventDefault();
            if (photo) void ask();
          }}
        >
          <input className="input" placeholder="What you want (optional): warmer, more dramatic, like a photo you attach…" value={note} onChange={(e) => setNote(e.target.value)} onPaste={att.onPaste} {...drop.props} />
          <AttachButton a={att} disabled={busy} />
          <ModelPicker up={false} />
          <button className="btn btn-primary" disabled={busy || att.busy || !photo || previewable.length === 0}>
            {busy ? <Loader2 className="animate-spin" /> : <Wand2 />} Suggest
          </button>
        </form>
      </div>
      {att.list.length > 0 && (
        <div className="max-w-xl">
          <p className="label mb-1">Pictures whose look to follow</p>
          <AttachTray a={att} />
        </div>
      )}
      {previewable.length === 0 && <p className="text-[13px] text-[var(--t2)]">Import some Lightroom presets or LUTs first.</p>}
      {busy && !res && photo && <p className="text-[13px] text-[var(--t2)]">The AI is looking at the photo and your presets…</p>}
      {res && (
        <div className="space-y-4">
          {res.photo && <p className="text-[13px] text-[var(--t2)]">{res.photo}</p>}
          {res.picks.length === 0 && <p className="text-[13px] text-[var(--t2)]">The AI found no preset that suits this photo.</p>}
          {res.picks.map((pick) => {
            const pr = byId.get(pick.id);
            if (!pr) return null;
            return (
              <div key={pick.id} className="space-y-2">
                <div className="flex flex-wrap items-baseline gap-2">
                  <h3 className="text-[14px] font-semibold">{pr.name}</h3>
                  <Markdown text={pick.why} className="flex-1 text-[12.5px] text-[var(--t2)]" />
                  <a className="btn h-8" href={downloadURL(photo, pr.id)} download>
                    <Download /> Save a copy
                  </a>
                </div>
                <div className="grid grid-cols-2 gap-2">
                  <figure>
                    <img src={photoURL(photo, 1024)} alt="Original" className="w-full rounded-xl" />
                    <figcaption className="mt-1 text-[11.5px] text-[var(--t3)]">Original</figcaption>
                  </figure>
                  <figure>
                    <img src={previewURL(pr, photo, 1024)} alt={`With ${pr.name}`} className="w-full rounded-xl" />
                    <figcaption className="mt-1 text-[11.5px] text-[var(--t3)]">With {pr.name}</figcaption>
                  </figure>
                </div>
              </div>
            );
          })}
        </div>
      )}
      {photo && previewable.length > 0 && (
        <div>
          <button type="button" className="btn btn-ghost px-2 text-[12px]" onClick={() => setAll((a) => !a)} aria-expanded={all}>
            {all ? "Hide" : "Try every preset on this photo"}
          </button>
          {all && (
            <ul className="mt-2 grid grid-cols-2 gap-2 sm:grid-cols-3 lg:grid-cols-4">
              {previewable.map((pr) => (
                <li key={pr.id}>
                  <Compare before={photoURL(photo, 480)} after={previewURL(pr, photo, 480)} alt={pr.name} className="rounded-xl" />
                  <p className="mt-1 truncate text-[12px]">{pr.name}</p>
                </li>
              ))}
            </ul>
          )}
        </div>
      )}
    </section>
  );
}

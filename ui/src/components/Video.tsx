import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { ItemMenu } from "./CardMenu";
import {
  ArrowLeft,
  Captions,
  ChevronRight,
  Crop,
  Download,
  Film,
  Folder,
  History,
  Palette,
  Pause,
  Play,
  Plus,
  Redo2,
  RotateCcw,
  Scissors,
  Share2,
  Sparkles,
  Square,
  Trash2,
  Undo2,
  Upload,
  X,
  ZoomIn,
} from "lucide-react";
import { ask } from "../lib/ask";
import { listen, type Message, type RunInfo } from "../lib/api";
import { GROUPS, formatValue, normal, undoKey, withAdjust, type AdjustKey, type Recipe } from "../lib/photos";
import { presetsApi, type Preset } from "../lib/presets";
import {
  ASPECTS,
  SIZES,
  captionAt,
  captionStyle,
  restyled,
  clock,
  cropBox,
  cutAt,
  defaultExportDir,
  editedLength,
  exportLabel,
  lookRenderer,
  outTime,
  proxyURL,
  sameEdit,
  skipTo,
  stripURL,
  videoApi,
  waveform,
  withCut,
  withRestored,
  type Aspect,
  type Browse,
  type Caption,
  type Edit,
  type EditView,
  type Range as TimeRange,
  type Status,
  type Video,
  type VideoExport,
  type Estimate,
} from "../lib/video";
import { Chat } from "./Chat";
import { api } from "../lib/api";
import { embed } from "../lib/embed";
import { sizeText } from "../lib/upload";
import { SendingList, useDrop, useSending } from "./Sending";
import { useMedia, useRoom } from "../lib/room";
import { ModelPicker, useModels } from "./ModelPicker";
import { handedVideos } from "./Attach";
import { HistoryList, PresetPicker, Range } from "./Photos";

/** The videos: added from the allowed folders, prepared, opened to edit. */
export function Videos() {
  const [status, setStatus] = useState<Status | null>(null);
  const [videos, setVideos] = useState<Video[]>([]);
  const [open, setOpen] = useState<string | null>(null);
  const [adding, setAdding] = useState(false);
  const [error, setError] = useState("");
  // Inside Brine Vicent does not see the person's files: a video is sent with the browser.
  const inBrine = embed().embedded;
  const [maxVideo, setMaxVideo] = useState(4 * 2 ** 30);
  const files = useRef<HTMLInputElement>(null);
  const sending = useSending<Video>({
    path: (f) => `/api/video/upload?name=${encodeURIComponent(f.name)}`,
    limit: () => maxVideo,
    accepts: (name) => (status?.exts ?? VIDEO_EXTS).some((x) => name.toLowerCase().endsWith(x)),
    kinds: "a video Vicent opens (MP4, MOV, MKV, WebM…)",
    onSent: (v) => setVideos((vs) => (vs.some((x) => x.id === v.id) ? vs : [v, ...vs])),
  });
  const drop = useDrop((list) => void sending.add(list));
  // A video dropped where the AI is asked about a design comes here to be sent.
  useEffect(() => {
    if (handedVideos.length) void sending.add(handedVideos.splice(0));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  useEffect(() => {
    if (inBrine) api.status().then((s) => s.maxVideo && setMaxVideo(s.maxVideo), () => {});
  }, [inBrine]);
  const addVideo = () => (inBrine ? files.current?.click() : setAdding((a) => !a));

  const load = useCallback(() => {
    videoApi.status().then(setStatus, (e: Error) => setError(e.message));
    videoApi.list().then((r) => setVideos(r.videos), (e: Error) => setError(e.message));
  }, []);
  useEffect(() => {
    load();
    return listen((e) => {
      if (e.type === "video") {
        const v = e.data as Video;
        setVideos((vs) => (vs.some((x) => x.id === v.id) ? vs.map((x) => (x.id === v.id ? v : x)) : [v, ...vs]));
      } else if (e.type === "video.removed") {
        const id = (e.data as { id: string }).id;
        setVideos((vs) => vs.filter((x) => x.id !== id));
      }
    });
  }, [load]);

  const current = videos.find((v) => v.id === open);
  if (current && current.state === "ready") return <VideoEditor video={current} onBack={() => setOpen(null)} />;

  return (
    <div {...(inBrine ? drop.props : {})} className={drop.over ? "rounded-[var(--radius)] outline-2 outline-offset-8 outline-[var(--orange)] outline-dashed" : ""}>
      <header className="mb-6 flex flex-wrap items-start gap-3">
        <div className="min-w-0 flex-1">
          <h1 className="text-xl font-semibold">Videos</h1>
          <p className="text-[var(--t2)]">Cut, caption, color and reframe, with the change on screen at once. Your video is never changed: the export is a new file.</p>
        </div>
        <button type="button" className="btn btn-primary" disabled={status?.ffmpeg === false} onClick={addVideo} aria-expanded={inBrine ? undefined : adding}>
          {inBrine ? <Upload /> : <Plus />} Add video
        </button>
        {inBrine && (
          <input
            ref={files}
            type="file"
            multiple
            hidden
            accept={["video/*", ...(status?.exts ?? VIDEO_EXTS)].join(",")}
            onChange={(e) => {
              if (e.target.files) void sending.add(e.target.files);
              e.target.value = "";
            }}
          />
        )}
      </header>
      {inBrine && <SendingList list={sending.list} onCancel={sending.cancel} />}
      {error && (
        <p className="mb-4 flex items-center gap-2 text-[13px] text-[var(--danger)]" role="alert">
          {error}
          <button type="button" className="btn btn-ghost btn-icon" aria-label="Dismiss" onClick={() => setError("")}>
            <X />
          </button>
        </p>
      )}
      {status && !status.ffmpeg && !inBrine && (
        <p className="card mb-6 p-4 text-[13px] text-[var(--t2)]">
          <strong className="text-[var(--t1)]">Videos need ffmpeg.</strong> {status.hint} Then restart Vicent.
        </p>
      )}
      {adding && !inBrine && (
        <AddVideo
          onClose={() => setAdding(false)}
          onAdded={(v) => {
            setVideos((vs) => (vs.some((x) => x.id === v.id) ? vs : [v, ...vs]));
            setAdding(false);
            if (v.state === "ready") setOpen(v.id);
          }}
          onError={setError}
        />
      )}
      {(() => {
        // The ready video with the most to export (length × picture) says the most about what this machine can do with the person's own videos.
        const work = (v: Video) => v.info.duration * v.info.width * v.info.height;
        const longest = videos.filter((v) => v.state === "ready").sort((a, b) => work(b) - work(a))[0];
        return longest ? (
          <div className="mb-6">
            <MachineNotice video={longest} short={0} page />
          </div>
        ) : null;
      })()}
      {videos.length === 0 && !adding && sending.list.length === 0 ? (
        <div className="card grid place-items-center gap-2 p-10 text-center">
          <Film className="size-8 text-[var(--t3)]" strokeWidth={1.4} />
          <p className="font-medium">No videos yet</p>
          <p className="max-w-sm text-[13px] text-[var(--t2)]">
            {inBrine
              ? `Choose a video from this device, or drop one here (up to ${sizeText(maxVideo)}). Vicent edits its own copy; the one on your device stays as it is.`
              : "Add one from an allowed folder. Vicent makes a light copy to edit on; your file stays as it is."}
          </p>
          {status?.ffmpeg !== false && (
            <button type="button" className="btn mt-3" onClick={addVideo}>
              {inBrine ? <Upload /> : <Plus />} {inBrine ? "Choose a video" : "Add video"}
            </button>
          )}
        </div>
      ) : (
        <ul className="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-3">
          {videos.map((v) => (
            <li key={v.id} className="card overflow-hidden">
              <button type="button" className="block w-full text-left disabled:cursor-default" disabled={v.state !== "ready"} onClick={() => setOpen(v.id)}>
                <div
                  className="relative aspect-video bg-[var(--panel-2)] bg-cover bg-center"
                  style={v.state === "ready" ? { backgroundImage: `url(${stripURL(v.id)})`, backgroundSize: `${v.strip.count * 100}% 100%`, backgroundPosition: `${(Math.floor(v.strip.count / 2) / Math.max(1, v.strip.count - 1)) * 100}% 0` } : undefined}
                >
                  {v.state === "preparing" && (
                    <span className="absolute inset-0 grid place-items-center text-[12.5px] text-[var(--t2)]">
                      <span className="w-2/3 text-center">
                        Preparing… {Math.round(v.progress * 100)}%
                        <progress className="mt-2 block h-1.5 w-full accent-[var(--orange)]" max={1} value={v.progress} />
                      </span>
                    </span>
                  )}
                  {v.state === "failed" && <span className="absolute inset-0 grid place-items-center p-4 text-center text-[12.5px] text-[var(--danger)]">{v.error}</span>}
                  <span className="absolute right-2 bottom-2 rounded-full bg-black/60 px-2 py-0.5 font-mono text-[11px] text-white">{clock(v.info.duration)}</span>
                </div>
              </button>
              <div className="flex items-center gap-1 px-3 py-2">
                <span className="min-w-0 flex-1 truncate text-[12.5px]" title={inBrine ? v.name : v.path}>
                  {v.name}
                </span>
                {v.state === "failed" && (
                  <button type="button" className="btn btn-ghost" onClick={() => videoApi.retry(v.id).catch((e: Error) => setError(e.message))}>
                    <RotateCcw /> Retry
                  </button>
                )}
                <ItemMenu
                  name={v.name}
                  what="video"
                  onRename={(n) => videoApi.rename(v.id, n).then(() => setVideos((vs) => vs.map((x) => (x.id === v.id ? { ...x, name: n.trim() } : x))))}
                  remove="Remove from Vicent"
                  onRemove={async () => {
                    if (!(await ask({ title: `Remove ${v.name}?`, body: inBrine ? "Vicent's copy and its edits go. The video on your own device stays." : "Vicent's light copy and its edits go. Your own video stays where it is.", confirm: "Remove", danger: true }))) return;
                    videoApi.remove(v.id).then(() => setVideos((vs) => vs.filter((x) => x.id !== v.id)), (e: Error) => setError(e.message));
                  }}
                />
              </div>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

/** Choosing a video in the allowed folders. */
function AddVideo(p: { onAdded: (v: Video) => void; onClose: () => void; onError: (m: string) => void }) {
  const [at, setAt] = useState<Browse | null>(null);
  const [busy, setBusy] = useState("");
  const go = useCallback(
    (path: string) => {
      videoApi.browse(path).then(setAt, (e: Error) => p.onError(e.message));
    },
    [p],
  );
  useEffect(() => go(""), [go]);
  return (
    <section className="card mb-6 p-4" aria-label="Add a video">
      <div className="mb-3 flex items-center gap-2">
        <h2 className="flex-1 text-[15px] font-semibold">Add a video</h2>
        <button type="button" className="btn btn-ghost btn-icon" aria-label="Close" onClick={p.onClose}>
          <X />
        </button>
      </div>
      {at && (
        <>
          <p className="mb-2 flex min-w-0 items-center gap-1 text-[12.5px] text-[var(--t2)]">
            <button type="button" className="hover:text-[var(--t1)]" onClick={() => go("")}>
              Allowed folders
            </button>
            {at.path && (
              <>
                <ChevronRight className="size-3.5 shrink-0" />
                <span className="truncate font-mono text-[11.5px]" title={at.path}>
                  {at.path}
                </span>
              </>
            )}
          </p>
          <ul className="max-h-80 overflow-y-auto rounded-xl border border-[var(--line)]">
            {at.parent !== undefined && at.parent !== "" && (
              <li>
                <button type="button" className="flex w-full items-center gap-2 px-3 py-2 text-left text-[13px] hover:bg-[var(--panel-2)]" onClick={() => go(at.parent!)}>
                  <ArrowLeft className="size-4 text-[var(--t3)]" /> Up
                </button>
              </li>
            )}
            {at.dirs.map((d) => (
              <li key={d.path}>
                <button type="button" className="flex w-full items-center gap-2 px-3 py-2 text-left text-[13px] hover:bg-[var(--panel-2)]" onClick={() => go(d.path)}>
                  <Folder className="size-4 text-[var(--t3)]" /> <span className="truncate">{d.name}</span>
                </button>
              </li>
            ))}
            {at.files.map((f) => (
              <li key={f.path} className="flex items-center gap-2 px-3 py-1.5 text-[13px]">
                <Film className="size-4 shrink-0 text-[var(--t3)]" />
                <span className="min-w-0 flex-1 truncate">{f.name}</span>
                <span className="text-[11.5px] text-[var(--t3)]">{(f.size / 1e6).toFixed(f.size > 1e8 ? 0 : 1)} MB</span>
                <button
                  type="button"
                  className="btn"
                  disabled={!!busy}
                  onClick={() => {
                    setBusy(f.path);
                    videoApi
                      .add(f.path)
                      .then(p.onAdded, (e: Error) => p.onError(e.message))
                      .finally(() => setBusy(""));
                  }}
                >
                  <Upload /> {busy === f.path ? "Adding…" : "Add"}
                </button>
              </li>
            ))}
            {at.dirs.length === 0 && at.files.length === 0 && (
              <li className="px-3 py-3 text-[13px] text-[var(--t2)]">{at.path ? "No videos or folders here." : "No allowed folders yet: allow one in Allowed folders."}</li>
            )}
          </ul>
        </>
      )}
    </section>
  );
}

/** The videos Vicent opens, until the daemon says. */
const VIDEO_EXTS = [".mp4", ".mov", ".m4v", ".mkv", ".webm", ".avi", ".mts", ".m2ts", ".3gp", ".mxf"];

type Tab = "cuts" | "captions" | "look" | "frame" | "export" | "history" | "agent";

const TABS: { id: Tab; name: string; icon: typeof Scissors }[] = [
  { id: "agent", name: "Ask", icon: Sparkles },
  { id: "cuts", name: "Cuts", icon: Scissors },
  { id: "captions", name: "Captions", icon: Captions },
  { id: "look", name: "Look", icon: Palette },
  { id: "frame", name: "Frame", icon: Crop },
  { id: "export", name: "Export", icon: Download },
  { id: "history", name: "History", icon: History },
];

// The look's sliders on video: color only (spatial effects need the
// neighbors of each pixel, which a LUT does not have).
const VIDEO_GROUPS = GROUPS.filter((g) => g.name !== "Effects");

function useFont() {
  useEffect(() => {
    if ([...document.fonts].some((f) => f.family === "Vicent Caption")) return;
    const f = new FontFace("Vicent Caption", "url(/api/video/font)", { weight: "400" });
    f.load().then(() => document.fonts.add(f), () => {});
  }, []);
}

/** Editing one video. */
export function VideoEditor({ video, onBack }: { video: Video; onBack: () => void }) {
  useFont();
  const dur = video.info.duration;
  const [view, setView] = useState<EditView | null>(null);
  const [draft, setDraft] = useState<Edit | null>(null);
  const [error, setError] = useState("");
  const [tab, setTab] = useState<Tab>("agent");
  const { models } = useModels();
  const [time, setTime] = useState(0);
  const [playing, setPlaying] = useState(false);
  const [selection, setSelection] = useState<TimeRange | null>(null);
  const [zoom, setZoom] = useState(1);
  const [levels, setLevels] = useState<Uint8Array>(new Uint8Array());
  const [silences, setSilences] = useState<TimeRange[]>([]);
  const [presets, setPresets] = useState<Preset[]>([]);
  const [sample, setSample] = useState("");
  const [exports, setExports] = useState<VideoExport[]>([]);
  const [messages, setMessages] = useState<Message[]>([]);
  const [run, setRun] = useState<RunInfo | undefined>();
  const [noGL, setNoGL] = useState(false);
  const videoEl = useRef<HTMLVideoElement>(null);
  const canvas = useRef<HTMLCanvasElement>(null);
  const shown: Edit | null = draft ?? view?.edit ?? null;
  const shownRef = useRef(shown);
  shownRef.current = shown;
  const draftRef = useRef(draft);
  draftRef.current = draft;

  const fail = (e: Error) => setError(e.message);
  useEffect(() => {
    videoApi.edit(video.id).then(setView, fail);
    videoApi.levels(video.id).then(setLevels, () => {});
    videoApi.exports().then((r) => setExports(r.exports), () => {});
    videoApi.chat(video.id).then((c) => {
      setMessages(c.messages);
      setRun(c.run);
    }, () => {});
    presetsApi.list().then((r) => {
      setPresets(r.presets.filter((x) => x.preview));
      setSample(r.sample);
    }, () => {});
    return listen((e) => {
      const d = e.data as { id?: string } & Record<string, unknown>;
      if (e.type === "video.edit" && d.id === video.id) {
        if (!draftRef.current) setView(d.edit as EditView);
      } else if (e.type === "video.exports") setExports(e.data as VideoExport[]);
      else if (e.type === "video.message" && d.id === video.id) setMessages((m) => [...m, d.message as Message]);
      else if (e.type === "video.run" && d.id === video.id) setRun(d.state === "running" ? (d.run as RunInfo) : undefined);
    });
  }, [video.id]);

  const commit = useCallback(
    (e: Edit, label = "") => {
      const cur = view?.edit;
      setDraft(null);
      if (cur && sameEdit(cur, e)) return;
      videoApi.setEdit(video.id, e, label).then(setView, (err: Error) => {
        setError(err.message);
      });
    },
    [video.id, view],
  );
  const gotoStep = useCallback(
    (pos: number) => {
      if (!view || pos < 0 || pos >= view.states.length || pos === view.pos) return;
      videoApi.goto(video.id, pos).then(setView, fail);
    },
    [video.id, view],
  );

  // The player: the proxy drawn through the look, cuts skipped by seeking.
  const renderer = useRef<ReturnType<typeof lookRenderer>>(null);
  useEffect(() => {
    if (!canvas.current) return;
    try {
      renderer.current = lookRenderer(canvas.current);
    } catch {
      renderer.current = null;
    }
    if (!renderer.current) setNoGL(true);
    return () => renderer.current?.dispose();
  }, []);
  const draw = useCallback(() => {
    const v = videoEl.current;
    const r = renderer.current;
    const e = shownRef.current;
    if (!v || !r || !e || v.readyState < 2) return;
    r.draw(v, cropBox(video.proxyW, video.proxyH, e.frame));
  }, [video.proxyW, video.proxyH]);

  // The LUT for the look shown: fetched once per look, the latest wins.
  const lutCache = useRef(new Map<string, { size: number; data: Uint8Array }>());
  const lookKey = shown ? JSON.stringify(normal(shown.look)) : "";
  useEffect(() => {
    if (!shown) return;
    const key = lookKey;
    const have = lutCache.current.get(key);
    if (have) {
      renderer.current?.setLUT(have.size, have.data);
      draw();
      return;
    }
    let live = true;
    const t = setTimeout(() => {
      videoApi.lut(shown.look).then((l) => {
        lutCache.current.set(key, l);
        if (lutCache.current.size > 24) lutCache.current.delete(lutCache.current.keys().next().value!);
        if (live) {
          renderer.current?.setLUT(l.size, l.data);
          draw();
        }
      }, fail);
    }, 40);
    return () => {
      live = false;
      clearTimeout(t);
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [lookKey, draw]);

  useEffect(() => {
    let raf = 0;
    const tick = () => {
      const v = videoEl.current;
      const e = shownRef.current;
      if (v && e && !v.paused) {
        const to = skipTo(e.cuts, v.currentTime);
        if (to !== null) {
          if (to >= dur - 0.02) {
            v.pause();
          } else v.currentTime = to;
        }
        setTime(v.currentTime);
        draw();
      }
      raf = requestAnimationFrame(tick);
    };
    raf = requestAnimationFrame(tick);
    return () => cancelAnimationFrame(raf);
  }, [draw, dur]);
  // A still picture changes with the frame and the look.
  useEffect(() => draw(), [draw, shown?.frame.aspect, shown?.frame.x, shown?.frame.y]);

  const seek = useCallback(
    (t: number) => {
      const v = videoEl.current;
      const c = Math.max(0, Math.min(dur, t));
      if (v) v.currentTime = c;
      setTime(c);
    },
    [dur],
  );
  const toggle = useCallback(() => {
    const v = videoEl.current;
    if (!v) return;
    if (v.paused) {
      const e = shownRef.current;
      if (e) {
        const to = skipTo(e.cuts, v.currentTime);
        if (v.currentTime >= dur - 0.05 || (to !== null && to >= dur - 0.02)) v.currentTime = e.cuts[0]?.start === 0 ? e.cuts[0].end : 0;
        else if (to !== null) v.currentTime = to;
      }
      void v.play();
    } else v.pause();
  }, [dur]);

  const cutSelection = useCallback(() => {
    if (!selection || !view) return;
    commit(withCut(view.edit, selection));
    seek(selection.end);
    setSelection(null);
  }, [selection, view, commit, seek]);

  useEffect(() => {
    const on = (e: KeyboardEvent) => {
      const t = e.target as HTMLElement;
      if (t.closest("input, textarea, select, [contenteditable]") || document.querySelector("[role=alertdialog]")) return;
      const u = undoKey(e);
      if (u && view) {
        e.preventDefault();
        gotoStep(u === "undo" ? view.pos - 1 : view.pos + 1);
      } else if (e.key === " " && !t.closest("button")) {
        e.preventDefault();
        toggle();
      } else if ((e.key === "Delete" || e.key === "Backspace") && selection) {
        e.preventDefault();
        cutSelection();
      } else if (e.key === "Escape") setSelection(null);
    };
    addEventListener("keydown", on);
    return () => removeEventListener("keydown", on);
  }, [view, gotoStep, toggle, selection, cutSelection]);

  const crop = shown ? cropBox(video.proxyW, video.proxyH, shown.frame) : { x: 0, y: 0, w: 1, h: 1 };
  const cw = Math.max(2, Math.round(video.proxyW * crop.w));
  const ch = Math.max(2, Math.round(video.proxyH * crop.h));
  const caption = shown ? captionAt(shown, time) : null;
  const len = shown ? editedLength(shown.cuts, dur) : dur;
  const inCut = shown ? cutAt(shown.cuts, time) : null;

  // The panel ends where the screen ends, so a conversation scrolls inside
  // it and the field to write in stays in view. On a narrow screen, while
  // talking, the editor is one screen tall: the video on top, the
  // conversation under it.
  const wide = useMedia("(min-width: 1024px)");
  const talking = tab === "agent" && !wide;
  const root = useRef<HTMLDivElement>(null);
  const side = useRef<HTMLElement>(null);
  const rootRoom = useRoom(root, wide ? 40 : 24, talking);
  const sideRoom = useRoom(side, 40, wide);

  return (
    <div ref={root} className={talking ? "flex flex-col gap-3" : "space-y-4"} style={talking && rootRoom ? { height: Math.max(rootRoom, 420) } : undefined}>
      <header className="flex shrink-0 flex-wrap items-center gap-2">
        <button type="button" className="btn btn-ghost btn-icon" aria-label="Back to the videos" onClick={onBack}>
          <ArrowLeft />
        </button>
        <h1 className="min-w-0 flex-1 truncate text-[17px] font-semibold" title={embed().embedded ? video.name : video.path}>
          {video.name}
        </h1>
        <span className="text-[12.5px] text-[var(--t2)]">
          {clock(len)} {len < dur - 0.05 && <span className="text-[var(--t3)]">of {clock(dur)}</span>}
        </span>
        <button type="button" className="btn btn-ghost btn-icon" aria-label="Undo" title="Undo (Ctrl/⌘ Z)" disabled={!view || view.pos === 0} onClick={() => view && gotoStep(view.pos - 1)}>
          <Undo2 />
        </button>
        <button type="button" className="btn btn-ghost btn-icon" aria-label="Redo" title="Redo (Ctrl/⌘ Shift Z)" disabled={!view || view.pos >= view.states.length - 1} onClick={() => view && gotoStep(view.pos + 1)}>
          <Redo2 />
        </button>
      </header>
      {error && (
        <p className="flex items-center gap-2 text-[13px] text-[var(--danger)]" role="alert">
          {error}
          <button type="button" className="btn btn-ghost btn-icon" aria-label="Dismiss" onClick={() => setError("")}>
            <X />
          </button>
        </p>
      )}
      <div className={talking ? "flex min-h-0 flex-1 flex-col gap-3" : "grid grid-cols-1 gap-4 lg:grid-cols-[minmax(0,1fr)_22rem] lg:grid-rows-[auto_1fr] lg:items-start"}>
        <section className={`min-w-0 space-y-2 lg:col-start-1 ${talking ? "shrink-0" : ""}`}>
          <div className={talking ? "" : "sticky top-0 z-10 -mx-4 bg-[var(--bg)] px-4 pt-1 pb-2 sm:static sm:mx-0 sm:px-0 sm:pt-0"}>
            <div className={`relative grid place-items-center overflow-hidden rounded-xl bg-black ${talking ? "h-[26dvh] min-h-32" : "h-[38vh] sm:h-[min(56vh,34rem)]"}`} onClick={toggle}>
              <video
                ref={videoEl}
                src={proxyURL(video.id)}
                preload="auto"
                playsInline
                className={noGL ? "max-h-full max-w-full" : "pointer-events-none absolute size-px opacity-0"}
                onPlay={() => setPlaying(true)}
                onPause={() => setPlaying(false)}
                onSeeked={() => {
                  setTime(videoEl.current?.currentTime ?? 0);
                  draw();
                }}
                onLoadedData={() => draw()}
              />
              {!noGL && <Picture canvas={canvas} w={cw} h={ch} caption={caption} />}
              {noGL && caption && (
                <p className={`absolute rounded bg-black/60 px-2 text-white ${caption.position === "top" ? "top-6" : caption.position === "middle" ? "top-1/2 -translate-y-1/2" : "bottom-6"} ${caption.style === "title" ? "text-[1.6em] font-semibold" : ""}`}>{caption.text}</p>
              )}
              {inCut && !playing && (
                <span className="pointer-events-none absolute top-3 left-3 rounded-full bg-[var(--danger)]/90 px-2.5 py-0.5 text-[11.5px] font-medium text-black">Cut: skipped when playing</span>
              )}
            </div>
            <div className="mt-2 flex flex-wrap items-center gap-2">
              <button type="button" className="btn btn-icon" aria-label={playing ? "Pause" : "Play"} title="Play or pause (Space)" onClick={toggle}>
                {playing ? <Pause /> : <Play />}
              </button>
              <span className="font-mono text-[12px] tabular-nums">
                {clock(shown ? outTime(shown.cuts, time) : time)} <span className="text-[var(--t3)]">/ {clock(len)}</span>
              </span>
              <span className="flex-1" />
              {selection && (
                <>
                  <span className="font-mono text-[11.5px] text-[var(--t2)]">
                    {clock(selection.start)}–{clock(selection.end)}
                  </span>
                  <button type="button" className="btn accent-ring" title="Cut the selection (Delete)" onClick={cutSelection}>
                    <Scissors /> Cut
                  </button>
                  <button
                    type="button"
                    className="btn"
                    onClick={() => {
                      if (!view) return;
                      commit({ ...view.edit, captions: [...view.edit.captions, { id: "", start: selection.start, end: selection.end, text: "New caption" }] });
                      setTab("captions");
                      setSelection(null);
                    }}
                  >
                    <Captions /> Caption
                  </button>
                </>
              )}
              {!selection && inCut && view && (
                <button type="button" className="btn" onClick={() => commit(withRestored(view.edit, inCut))}>
                  <RotateCcw /> Restore this cut
                </button>
              )}
              <label className="flex items-center gap-1.5 text-[12px] text-[var(--t2)]" title="Zoom the timeline">
                <ZoomIn className="size-3.5" />
                <input type="range" min={1} max={30} step={0.5} value={zoom} onChange={(e) => setZoom(Number(e.target.value))} className="w-20 accent-[var(--orange)]" aria-label="Zoom the timeline" />
              </label>
            </div>
          </div>
          {shown && !talking && (
            <Timeline
              video={video}
              edit={shown}
              time={time}
              zoom={zoom}
              levels={levels}
              silences={tab === "cuts" ? silences : []}
              selection={selection}
              playing={playing}
              onSeek={seek}
              onSelect={setSelection}
              onCaption={() => setTab("captions")}
            />
          )}
          <p className="hidden text-[11.5px] text-[var(--t3)] sm:block">Drag on the timeline to select, then Cut (Delete) or Caption. Space plays. Ctrl/⌘ Z undoes.</p>
        </section>
        <aside
          ref={side}
          className={`flex min-w-0 flex-col lg:sticky lg:top-0 lg:col-start-2 lg:row-span-2 lg:row-start-1 ${talking ? "min-h-0 flex-1" : ""}`}
          style={wide && sideRoom ? { maxHeight: Math.max(sideRoom, 360) } : undefined}
        >
          <nav className="mb-3 flex shrink-0 gap-1 overflow-x-auto pb-1 lg:flex-wrap" aria-label="Editor panels">
            {TABS.map((t) => (
              <button key={t.id} type="button" className="btn shrink-0 px-2.5" aria-pressed={tab === t.id} onClick={() => setTab(t.id)}>
                <t.icon /> {t.name}
              </button>
            ))}
          </nav>
          <div className={`card flex flex-col overflow-hidden ${wide && tab === "agent" ? "min-h-0 shrink grow basis-[100vh]" : wide || talking ? "min-h-0 flex-1" : "min-h-[24rem]"}`}>
            {!view || !shown ? (
              <p className="p-4 text-[13px] text-[var(--t2)]">Loading…</p>
            ) : tab === "agent" ? (
              <Chat
                messages={messages}
                run={run}
                placeholder="Ask for an edit…"
                intro={
                  <div className="space-y-2 text-[13px] text-[var(--t2)]">
                    <p>Ask the AI to edit: “cut the pauses”, “a warm film look”, “make it 9:16 for reels”, “add a title at the start”.</p>
                    <p>Each change shows at once and is a step you can undo.</p>
                  </div>
                }
                onSend={async (text, files) => {
                  await videoApi.ask(video.id, text, files).then((r) => setRun(r), fail);
                }}
                attach={{ scope: `video-${video.id}`, cli: models?.choice.cli, video: true }}
                onStop={() => void videoApi.cancel(video.id)}
                picker={<ModelPicker />}
                onContinue={async (c) => {
                  // The video's last request, asked again of the model that takes over.
                  const last = [...messages].reverse().find((m) => m.kind === "user");
                  await api.setModel(undefined, c).catch(fail);
                  if (last) await videoApi.ask(video.id, last.text).then((r) => setRun(r), fail);
                }}
              />
            ) : (
              <div className="min-h-0 flex-1 overflow-y-auto p-4">
                {tab === "cuts" && <CutsPanel video={video} edit={shown} onSilences={setSilences} onSeek={seek} onCommit={commit} onView={setView} onError={setError} />}
                {tab === "captions" && <CaptionsPanel edit={shown} time={time} dur={dur} onSeek={seek} onCommit={commit} />}
                {tab === "look" && (
                  <LookPanel edit={shown} presets={presets} sample={sample} presetName={view.presetName} onDraft={(l) => setDraft({ ...(draft ?? view.edit), look: l })} onCommit={(l) => commit({ ...view.edit, look: l })} />
                )}
                {tab === "frame" && <FramePanel video={video} edit={shown} onDraft={(f) => setDraft({ ...(draft ?? view.edit), frame: f })} onCommit={(f) => commit({ ...view.edit, frame: f })} />}
                {tab === "export" && <ExportPanel video={video} exports={exports.filter((x) => x.video === video.id)} onError={setError} />}
                {tab === "history" && <HistoryList view={view} onGoto={gotoStep} />}
              </div>
            )}
          </div>
        </aside>
      </div>
    </div>
  );
}

/** The picture: the canvas at the frame's shape, fitted, with the captions
 * over it at the export's proportions. */
function Picture(p: { canvas: React.RefObject<HTMLCanvasElement | null>; w: number; h: number; caption: Caption | null }) {
  const box = useRef<HTMLDivElement>(null);
  const [size, setSize] = useState({ w: 0, h: 0 });
  useEffect(() => {
    const el = box.current;
    if (!el) return;
    const ro = new ResizeObserver(() => setSize({ w: el.clientWidth, h: el.clientHeight }));
    ro.observe(el);
    return () => ro.disconnect();
  }, []);
  const st = captionStyle(size.w, size.h, p.caption ?? undefined);
  return (
    <div ref={box} className="relative max-h-full max-w-full" style={{ aspectRatio: `${p.w} / ${p.h}`, height: p.w >= p.h ? undefined : "100%", width: p.w >= p.h ? "100%" : undefined }}>
      <canvas ref={p.canvas} width={p.w} height={p.h} className="absolute inset-0 block size-full" />
      {p.caption && size.w > 0 && (
        <div className="pointer-events-none absolute inset-0 flex justify-center" style={st.place}>
          <p
            className="text-center text-white"
            style={{
              fontFamily: "'Vicent Caption', sans-serif",
              fontSynthesis: "none",
              fontSize: st.fontSize,
              lineHeight: st.lineHeight,
              padding: st.padding,
              borderRadius: st.borderRadius,
              maxWidth: st.maxWidth,
              background: st.background,
              display: "-webkit-box",
              WebkitLineClamp: 3,
              WebkitBoxOrient: "vertical",
              overflow: "hidden",
            }}
          >
            {p.caption.text}
          </p>
        </div>
      )}
    </div>
  );
}

/** The timeline: the filmstrip and the sound, cuts hatched over them,
 * captions in a lane below; drag to select a stretch. */
function Timeline(p: {
  video: Video;
  edit: Edit;
  time: number;
  zoom: number;
  levels: Uint8Array;
  silences: TimeRange[];
  selection: TimeRange | null;
  playing: boolean;
  onSeek: (t: number) => void;
  onSelect: (r: TimeRange | null) => void;
  onCaption: (id: string) => void;
}) {
  const dur = p.video.info.duration;
  const outer = useRef<HTMLDivElement>(null);
  const wave = useRef<HTMLCanvasElement>(null);
  const [width, setWidth] = useState(600);
  useEffect(() => {
    const el = outer.current;
    if (!el) return;
    const ro = new ResizeObserver(() => setWidth(el.clientWidth));
    ro.observe(el);
    return () => ro.disconnect();
  }, []);
  const inner = Math.round(Math.min(32000, width * p.zoom));
  const x = (t: number) => (t / dur) * inner;
  const tAt = (clientX: number) => {
    const r = outer.current!.getBoundingClientRect();
    return Math.max(0, Math.min(dur, ((clientX - r.left + outer.current!.scrollLeft) / inner) * dur));
  };
  useEffect(() => {
    const c = wave.current;
    if (!c) return;
    const dpr = Math.min(2, devicePixelRatio || 1);
    c.width = Math.round(inner * dpr);
    c.height = Math.round(36 * dpr);
    const g = c.getContext("2d")!;
    g.clearRect(0, 0, c.width, c.height);
    g.fillStyle = "#a3a3a3";
    const cols = Math.round(inner * dpr);
    const hs = waveform(p.levels, cols);
    for (let i = 0; i < cols; i++) {
      const h = Math.max(dpr, hs[i] * c.height);
      g.fillRect(i, (c.height - h) / 2, 1, h);
    }
  }, [p.levels, inner]);
  // Keep the playhead in view while playing.
  useEffect(() => {
    const el = outer.current;
    if (!el || !p.playing) return;
    const px = x(p.time);
    if (px < el.scrollLeft || px > el.scrollLeft + el.clientWidth - 20) el.scrollLeft = px - el.clientWidth * 0.2;
  });
  const drag = useRef<{ t0: number; moved: boolean } | null>(null);
  const step = useMemo(() => {
    const per = dur / (inner / 90);
    return [0.5, 1, 2, 5, 10, 15, 30, 60, 120, 300, 600].find((s) => s >= per) ?? 1200;
  }, [dur, inner]);
  const ticks: number[] = [];
  for (let t = 0; t <= dur && ticks.length < 400; t += step) ticks.push(t);
  return (
    <div
      ref={outer}
      className="relative touch-pan-x overflow-x-auto overflow-y-hidden rounded-xl border border-[var(--line)] bg-[var(--panel)] select-none"
      aria-label="Timeline"
      role="slider"
      aria-valuemin={0}
      aria-valuemax={dur}
      aria-valuenow={Math.round(p.time * 10) / 10}
      aria-valuetext={clock(p.time)}
      tabIndex={0}
      onKeyDown={(e) => {
        if (e.key === "ArrowLeft" || e.key === "ArrowRight") {
          e.preventDefault();
          p.onSeek(p.time + (e.key === "ArrowLeft" ? -1 : 1) * (e.shiftKey ? 5 : 1 / Math.max(1, p.video.info.fps)));
        }
      }}
    >
      <div
        className="relative"
        style={{ width: inner }}
        onPointerDown={(e) => {
          if ((e.target as HTMLElement).closest("[data-caption]")) return;
          // On a touch screen the ruler and the captions scroll; the
          // pictures and the sound select.
          if (e.pointerType === "touch" && !(e.target as HTMLElement).closest("[data-track]")) {
            p.onSeek(tAt(e.clientX));
            return;
          }
          const t = tAt(e.clientX);
          drag.current = { t0: t, moved: false };
          try {
            (e.currentTarget as HTMLElement).setPointerCapture(e.pointerId);
          } catch {
            /* a synthetic pointer */
          }
          p.onSeek(t);
        }}
        onPointerMove={(e) => {
          const d = drag.current;
          if (!d) return;
          const t = tAt(e.clientX);
          if (Math.abs(t - d.t0) * (inner / dur) > 4) {
            d.moved = true;
            p.onSelect({ start: Math.min(d.t0, t), end: Math.max(d.t0, t) });
          }
        }}
        onPointerUp={() => {
          const d = drag.current;
          drag.current = null;
          if (d && !d.moved) p.onSelect(null);
        }}
      >
        <div className="relative h-5 border-b border-[var(--line)] text-[10px] text-[var(--t3)]">
          {ticks.map((t) => (
            <span key={t} className="absolute top-0.5 border-l border-[var(--line-2)] pl-1" style={{ left: x(t) }}>
              {clock(t).replace(/\.0$/, "")}
            </span>
          ))}
        </div>
        <div data-track className="relative h-14 touch-none bg-cover" style={{ backgroundImage: `url(${stripURL(p.video.id)})`, backgroundSize: "100% 100%", opacity: 0.85 }} />
        <canvas data-track ref={wave} className="block h-9 w-full touch-none" style={{ width: inner }} />
        {p.silences.map((s, i) => (
          <span key={`s${i}`} className="pointer-events-none absolute top-5 h-[5.75rem] border-x border-[var(--orange)] bg-[var(--orange)]/35" style={{ left: x(s.start), width: Math.max(1, x(s.end) - x(s.start)) }} />
        ))}
        {p.edit.cuts.map((c, i) => (
          <span
            key={`c${i}`}
            className="pointer-events-none absolute top-5 h-[5.75rem] border-x border-[var(--danger)]"
            style={{ left: x(c.start), width: Math.max(2, x(c.end) - x(c.start)), background: "repeating-linear-gradient(135deg, rgba(251,113,133,.55) 0 4px, rgba(0,0,0,.55) 4px 8px)" }}
            title={`Cut ${clock(c.start)}–${clock(c.end)}`}
          />
        ))}
        {p.selection && (
          <span className="pointer-events-none absolute top-5 bottom-0 border-x-2 border-[var(--blue)] bg-[var(--blue)]/20" style={{ left: x(p.selection.start), width: Math.max(2, x(p.selection.end) - x(p.selection.start)) }} />
        )}
        <div className="relative h-7 border-t border-[var(--line)]">
          {p.edit.captions.map((c) => (
            <button
              key={c.id}
              type="button"
              data-caption
              className="absolute top-1 h-5 truncate rounded bg-[var(--panel-3)] px-1.5 text-left text-[10.5px] hover:bg-[var(--line-2)]"
              style={{ left: x(c.start), width: Math.max(6, x(c.end) - x(c.start)) }}
              title={c.text}
              onClick={() => {
                p.onSeek(c.start);
                p.onCaption(c.id);
              }}
            >
              {c.text}
            </button>
          ))}
        </div>
        <span className="pointer-events-none absolute top-0 bottom-0 w-0.5 bg-[var(--orange)]" style={{ left: x(p.time) }} />
      </div>
    </div>
  );
}

function CutsPanel(p: {
  video: Video;
  edit: Edit;
  onSilences: (r: TimeRange[]) => void;
  onSeek: (t: number) => void;
  onCommit: (e: Edit) => void;
  onView: (v: EditView) => void;
  onError: (m: string) => void;
}) {
  const [db, setDb] = useState(-40);
  const [min, setMin] = useState(0.6);
  const [pad, setPad] = useState(0.12);
  const [found, setFound] = useState<{ silences: TimeRange[]; total: number } | null>(null);
  const { onSilences, onError } = p;
  useEffect(() => {
    if (!p.video.info.audio) return;
    let live = true;
    const t = setTimeout(() => {
      videoApi.silences(p.video.id, db, min, pad).then((r) => {
        if (!live) return;
        setFound(r);
        onSilences(r.silences);
      }, (e: Error) => onError(e.message));
    }, 120);
    return () => {
      live = false;
      clearTimeout(t);
    };
  }, [p.video.id, p.video.info.audio, db, min, pad, onSilences, onError]);
  useEffect(() => () => onSilences([]), [onSilences]);
  // Silences cut already are not offered again.
  const fresh = (found?.silences ?? []).filter((s) => !p.edit.cuts.some((c) => c.start <= s.start + 0.01 && c.end >= s.end - 0.01));
  const total = p.edit.cuts.reduce((s, c) => s + c.end - c.start, 0);
  return (
    <div className="space-y-5">
      <section>
        <h3 className="label mb-1">Silences</h3>
        {!p.video.info.audio ? (
          <p className="text-[12.5px] text-[var(--t2)]">This video has no sound.</p>
        ) : (
          <>
            <Slide label="Quieter than" value={db} min={-70} max={-20} step={1} shown={`${db} dB`} onChange={setDb} />
            <Slide label="For at least" value={min} min={0.2} max={3} step={0.1} shown={`${min.toFixed(1)} s`} onChange={setMin} />
            <Slide label="Keep around words" value={pad} min={0} max={0.5} step={0.02} shown={`${pad.toFixed(2)} s`} onChange={setPad} />
            <p className="my-2 text-[12.5px] text-[var(--t2)]">
              {!found
                ? "Looking…"
                : !found.silences.length
                  ? "No silence that long and that quiet."
                  : fresh.length
                    ? `${found.silences.length} silences, ${found.total.toFixed(1)} s in all (orange on the timeline)${fresh.length < found.silences.length ? `: ${fresh.length} not cut yet` : ""}.`
                    : `${found.silences.length} silences, all cut.`}
            </p>
            <button
              type="button"
              className="btn accent-ring w-full justify-center"
              disabled={!fresh.length}
              onClick={() => videoApi.cutSilences(p.video.id, db, min, pad).then(p.onView, (e: Error) => p.onError(e.message))}
            >
              <Scissors /> Cut {fresh.length === 1 ? "1 silence" : `${fresh.length} silences`}
            </button>
          </>
        )}
      </section>
      <section>
        <h3 className="label mb-1">Cuts {p.edit.cuts.length > 0 && <span className="normal-case">· {total.toFixed(1)} s</span>}</h3>
        {p.edit.cuts.length === 0 ? (
          <p className="text-[12.5px] text-[var(--t2)]">None yet. Drag on the timeline to select a stretch, then Cut.</p>
        ) : (
          <>
            <ul className="divide-y divide-[var(--line)] text-[12.5px]">
              {p.edit.cuts.map((c, i) => (
                <li key={i} className="flex items-center gap-2 py-1">
                  <button type="button" className="min-w-0 flex-1 text-left font-mono text-[12px] hover:text-[var(--orange)]" onClick={() => p.onSeek(Math.max(0, c.start - 1))}>
                    {clock(c.start)}–{clock(c.end)}
                  </button>
                  <span className="text-[var(--t3)]">{(c.end - c.start).toFixed(1)} s</span>
                  <button type="button" className="btn btn-ghost btn-icon" aria-label={`Restore ${clock(c.start)}`} title="Put back" onClick={() => p.onCommit(withRestored(p.edit, c))}>
                    <RotateCcw />
                  </button>
                </li>
              ))}
            </ul>
            <button type="button" className="btn btn-ghost mt-2" onClick={() => p.onCommit({ ...p.edit, cuts: [] })}>
              <RotateCcw /> Restore all
            </button>
          </>
        )}
      </section>
    </div>
  );
}

function Slide(p: { label: string; value: number; min: number; max: number; step: number; shown: string; onChange: (v: number) => void }) {
  return (
    <label className="block py-1">
      <span className="flex items-baseline justify-between text-[12.5px] text-[var(--t2)]">
        {p.label} <span className="font-mono text-[11.5px] tabular-nums">{p.shown}</span>
      </span>
      <input type="range" className="w-full accent-[var(--orange)]" min={p.min} max={p.max} step={p.step} value={p.value} onChange={(e) => p.onChange(Number(e.target.value))} />
    </label>
  );
}

function CaptionsPanel(p: { edit: Edit; time: number; dur: number; onSeek: (t: number) => void; onCommit: (e: Edit) => void }) {
  const set = (id: string, c: Partial<Caption>) => p.onCommit({ ...p.edit, captions: p.edit.captions.map((x) => (x.id === id ? { ...x, ...c } : x)) });
  const restyle = (id: string, to: Parameters<typeof restyled>[1]) => p.onCommit({ ...p.edit, captions: p.edit.captions.map((x) => (x.id === id ? restyled(x, to) : x)) });
  return (
    <div className="space-y-3">
      <button
        type="button"
        className="btn w-full justify-center"
        onClick={() => p.onCommit({ ...p.edit, captions: [...p.edit.captions, { id: "", start: p.time, end: Math.min(p.dur, p.time + 2.5), text: "New caption" }] })}
      >
        <Plus /> Caption or title at {clock(p.time)}
      </button>
      {p.edit.captions.length === 0 && <p className="text-[12.5px] text-[var(--t2)]">No captions or titles yet. Add one here, select a stretch on the timeline, or ask Claude. Each can show at the top, in the middle or at the bottom.</p>}
      <ul className="space-y-2">
        {p.edit.captions.map((c) => (
          <li key={c.id} className={`rounded-xl border p-2 ${p.time >= c.start && p.time < c.end ? "border-[var(--orange)]" : "border-[var(--line)]"}`}>
            <div className="mb-1 flex items-center gap-1 font-mono text-[11.5px] text-[var(--t2)]">
              <button type="button" className="hover:text-[var(--orange)]" onClick={() => p.onSeek(c.start)}>
                {clock(c.start)}
              </button>
              –
              <span>{clock(c.end)}</span>
              <span className="flex-1" />
              <button type="button" className="btn btn-ghost h-6 px-2 text-[11px]" title="Start here" onClick={() => set(c.id, { start: Math.min(p.time, c.end - 0.2) })}>
                In
              </button>
              <button type="button" className="btn btn-ghost h-6 px-2 text-[11px]" title="End here" onClick={() => set(c.id, { end: Math.max(p.time, c.start + 0.2) })}>
                Out
              </button>
              <button type="button" className="btn btn-ghost btn-icon size-6" aria-label="Remove the caption" onClick={() => p.onCommit({ ...p.edit, captions: p.edit.captions.filter((x) => x.id !== c.id) })}>
                <Trash2 />
              </button>
            </div>
            <textarea
              key={c.text}
              className="input min-h-0 resize-none py-1.5 text-[13px]"
              rows={2}
              maxLength={240}
              defaultValue={c.text}
              aria-label={`Caption at ${clock(c.start)}`}
              onBlur={(e) => {
                const t = e.target.value.trim();
                if (t && t !== c.text) set(c.id, { text: t });
              }}
              onKeyDown={(e) => {
                if (e.key === "Enter" && !e.shiftKey) {
                  e.preventDefault();
                  (e.target as HTMLTextAreaElement).blur();
                }
              }}
            />
            <div className="mt-1.5 flex flex-wrap items-center gap-x-3 gap-y-1.5">
              <span className="flex items-center rounded-full border border-[var(--line)]" role="group" aria-label="Where it shows">
                {(["top", "middle", "bottom"] as const).map((pos) => (
                  <button key={pos} type="button" className="seg capitalize" aria-pressed={(c.position ?? "bottom") === pos} onClick={() => restyle(c.id, { position: pos })}>
                    {pos}
                  </button>
                ))}
              </span>
              <span className="flex items-center rounded-full border border-[var(--line)]" role="group" aria-label="Size">
                {(["caption", "title"] as const).map((st) => (
                  <button key={st} type="button" className="seg capitalize" aria-pressed={(c.style ?? "caption") === st} onClick={() => restyle(c.id, { style: st })}>
                    {st}
                  </button>
                ))}
              </span>
            </div>
          </li>
        ))}
      </ul>
    </div>
  );
}

function LookPanel(p: { edit: Edit; presets: Preset[]; sample: string; presetName?: string; onDraft: (r: Recipe) => void; onCommit: (r: Recipe) => void }) {
  const look = p.edit.look;
  const latest = useRef(look);
  latest.current = look;
  return (
    <div className="space-y-4">
      <PresetPicker photo={p.sample} presets={p.presets} value={look.preset} onPick={(id) => p.onCommit(id ? { ...look, preset: id, amount: look.preset ? look.amount : 100 } : { ...look, preset: undefined, amount: 100 })} />
      {look.preset && (
        <Range
          s={{ key: "exposure", name: "Strength", min: 0, max: 100, step: 1 }}
          value={look.amount}
          shown={`${Math.round(look.amount)}%`}
          reset={100}
          onInput={(v) => p.onDraft({ ...look, amount: v })}
          onCommit={(v) => p.onCommit(v === undefined ? latest.current : { ...latest.current, amount: v })}
        />
      )}
      {VIDEO_GROUPS.map((g) => (
        <section key={g.name}>
          <h3 className="label mb-1">{g.name}</h3>
          {g.sliders.map((s) => (
            <Range
              key={s.key}
              s={s}
              value={look.adjust[s.key] ?? 0}
              shown={formatValue(s.key, look.adjust[s.key])}
              reset={0}
              onInput={(v) => p.onDraft(withAdjust(look, s.key as AdjustKey, v))}
              onCommit={(v) => p.onCommit(v === undefined ? latest.current : withAdjust(latest.current, s.key as AdjustKey, v))}
            />
          ))}
        </section>
      ))}
      <p className="text-[11.5px] text-[var(--t3)]">On video the look is color only: clarity, grain and vignette are for photos.</p>
    </div>
  );
}

function FramePanel(p: { video: Video; edit: Edit; onDraft: (f: Edit["frame"]) => void; onCommit: (f: Edit["frame"]) => void }) {
  const f = p.edit.frame;
  const latest = useRef(f);
  latest.current = f;
  const box = cropBox(p.video.info.width, p.video.info.height, f);
  return (
    <div className="space-y-4">
      <div className="grid grid-cols-3 gap-2">
        {ASPECTS.map((a) => (
          <button key={a.id || "original"} type="button" className="btn justify-center" aria-pressed={(f.aspect ?? "") === a.id} title={a.hint} onClick={() => p.onCommit({ aspect: a.id as Aspect, x: 0.5, y: 0.5 })}>
            {a.name}
          </button>
        ))}
      </div>
      {f.aspect && box.w < 0.999 && (
        <Range
          s={{ key: "exposure", name: "Left – right", min: 0, max: 100, step: 1 }}
          value={Math.round(f.x * 100)}
          shown={`${Math.round(f.x * 100)}%`}
          reset={50}
          onInput={(v) => p.onDraft({ ...f, x: v / 100 })}
          onCommit={(v) => p.onCommit(v === undefined ? latest.current : { ...latest.current, x: v / 100 })}
        />
      )}
      {f.aspect && box.h < 0.999 && (
        <Range
          s={{ key: "contrast", name: "Top – bottom", min: 0, max: 100, step: 1 }}
          value={Math.round(f.y * 100)}
          shown={`${Math.round(f.y * 100)}%`}
          reset={50}
          onInput={(v) => p.onDraft({ ...f, y: v / 100 })}
          onCommit={(v) => p.onCommit(v === undefined ? latest.current : { ...latest.current, y: v / 100 })}
        />
      )}
      <p className="text-[12px] text-[var(--t2)]">
        {p.video.info.width}×{p.video.info.height} → {Math.round(p.video.info.width * box.w)}×{Math.round(p.video.info.height * box.h)}
      </p>
    </div>
  );
}

/**
 * Taking an exported video to the person's own device: a download, and on a
 * phone that can, its share sheet (which has "Save Video", to the gallery).
 * The share sheet opens only right after a tap, so the video is fetched
 * first and a second tap opens the sheet.
 */
function TakeHome({ url, name }: { url: string; name: string }) {
  const [file, setFile] = useState<File | null>(null);
  const [state, setState] = useState<"" | "getting" | "failed">("");
  const canShare = useMemo(() => {
    try {
      // The share sheet is the way to a phone's gallery. A computer has Download, and a folder to find it in.
      if (!matchMedia("(hover: none) and (pointer: coarse)").matches) return false;
      return !!navigator.canShare?.({ files: [new File([], "a.mp4", { type: "video/mp4" })] });
    } catch {
      return false;
    }
  }, []);
  const get = async () => {
    setState("getting");
    try {
      const res = await fetch(url, { credentials: "same-origin" });
      if (!res.ok) throw new Error(String(res.status));
      setFile(new File([await res.blob()], name, { type: "video/mp4" }));
      setState("");
    } catch {
      setState("failed");
    }
  };
  const share = async () => {
    if (!file) return;
    try {
      await navigator.share({ files: [file] });
    } catch (e) {
      if ((e as Error).name !== "AbortError") setState("failed");
    }
  };
  return (
    <div className="flex flex-wrap items-center gap-2 pt-1">
      <a className="btn btn-primary" href={url} download={name}>
        <Download /> Download
      </a>
      {canShare &&
        (file ? (
          <button type="button" className="btn" onClick={() => void share()}>
            <Share2 /> Save or share…
          </button>
        ) : (
          <button type="button" className="btn" disabled={state === "getting"} onClick={() => void get()}>
            <Share2 /> {state === "getting" ? "Getting it ready…" : "Save to this phone"}
          </button>
        ))}
      {state === "failed" && (
        <p className="w-full text-[11.5px] text-[var(--danger)]" role="alert">
          That did not work here. Use Download instead.
        </p>
      )}
    </div>
  );
}

const HIDE_MACHINE = "vicent.machineNoticeHidden";

/**
 * What this machine can do with this video, measured: said only when
 * exporting it here is slow, with the reason, and a smaller size to choose.
 * A notice, never a block. On the Videos page the person can hide it.
 */
function MachineNotice(p: { video: Video; short: number; onSmaller?: (short: number) => void; page?: boolean }) {
  const [est, setEst] = useState<Estimate | null>(null);
  const [hidden, setHidden] = useState(() => !!p.page && localStorage.getItem(HIDE_MACHINE) === "1");
  useEffect(() => {
    if (hidden) return;
    let stop = false;
    let timer = 0;
    const load = () =>
      videoApi.estimate(p.video.id, p.short).then(
        (e) => {
          if (stop) return;
          setEst(e);
          if (e.measuring) timer = window.setTimeout(load, 4000);
        },
        () => {},
      );
    void load();
    return () => {
      stop = true;
      clearTimeout(timer);
    };
  }, [p.video.id, p.short, hidden]);
  if (hidden || !est || (!est.notice && !est.disk)) return null;
  return (
    <div className="card space-y-2 border-[var(--orange)]/40 px-4 py-3 text-[13px]" role="note">
      {est.notice && <p>{est.notice}</p>}
      {est.disk && <p className="text-[var(--orange)]">{est.disk}</p>}
      {(p.onSmaller || p.page) && (
        <div className="flex flex-wrap gap-2">
          {p.onSmaller &&
            est.smaller?.map((s) => (
              <button key={s.short} type="button" className="btn" onClick={() => p.onSmaller!(s.short)}>
                Export at {s.short}p instead ({s.words})
              </button>
            ))}
          {p.page && (
            <button
              type="button"
              className="btn btn-ghost"
              onClick={() => {
                localStorage.setItem(HIDE_MACHINE, "1");
                setHidden(true);
              }}
            >
              Hide this
            </button>
          )}
        </div>
      )}
    </div>
  );
}

function ExportPanel(p: { video: Video; exports: VideoExport[]; onError: (m: string) => void }) {
  const [short, setShort] = useState(0);
  const [out, setOut] = useState(defaultExportDir(p.video.path));
  const running = p.exports.some((x) => x.running);
  // Inside Brine the export stays with Vicent and the person takes it with Download.
  const inBrine = embed().embedded;
  return (
    <div className="space-y-4">
      <p className="text-[12.5px] text-[var(--t2)]">
        Rendered from your original at full quality, into a new MP4: nothing is written over.{inBrine ? " When it is done, download it to this device." : ""}
      </p>
      <label className="block">
        <span className="label mb-1 block">Size</span>
        <select className="input" value={short} onChange={(e) => setShort(Number(e.target.value))}>
          {SIZES.map((s) => (
            <option key={s.short} value={s.short}>
              {s.name}
            </option>
          ))}
        </select>
      </label>
      {!inBrine && (
        <label className="block">
          <span className="label mb-1 block">Into the folder</span>
          <input className="input font-mono text-[12px]" value={out} onChange={(e) => setOut(e.target.value)} />
          <span className="mt-1 block text-[11.5px] text-[var(--t3)]">Inside an allowed folder. Made if it is not there.</span>
        </label>
      )}
      <MachineNotice video={p.video} short={short} onSmaller={setShort} />
      <button type="button" className="btn btn-primary w-full justify-center" disabled={running || !out.trim()} onClick={() => videoApi.startExport(p.video.id, out, short).catch((e: Error) => p.onError(e.message))}>
        <Download /> Export
      </button>
      {p.exports.length > 0 && (
        <ul className="divide-y divide-[var(--line)] text-[12.5px]">
          {p.exports.map((x) => (
            <li key={x.id} className="space-y-1 py-2">
              <div className="flex items-center gap-2">
                <span className="min-w-0 flex-1 truncate font-mono text-[11.5px]" title={inBrine ? undefined : (x.file?.path ?? x.out)}>
                  {x.file ? x.file.path.split(/[/\\]/).pop() : inBrine ? x.name : x.out}
                </span>
                <span className={x.error ? "text-[var(--danger)]" : "text-[var(--t2)]"}>{exportLabel(x)}</span>
                {x.running && (
                  <button type="button" className="btn btn-ghost btn-icon" aria-label="Stop the export" onClick={() => videoApi.stopExport(x.id).catch((e: Error) => p.onError(e.message))}>
                    <Square />
                  </button>
                )}
                {!x.running && x.file && !x.undone && (
                  <button
                    type="button"
                    className="btn btn-ghost"
                    onClick={async () => {
                      const ok = await ask({
                        title: "Take back this export?",
                        body: inBrine ? "The exported video is removed from Vicent. A copy you downloaded stays on your device, and your original is not touched." : `${x.file!.path} is removed, unless it changed since. Your original is not touched.`,
                        confirm: "Take back",
                        danger: true,
                      });
                      if (ok) videoApi.undoExport(x.id).catch((e: Error) => p.onError(e.message));
                    }}
                  >
                    <Undo2 /> Take back
                  </button>
                )}
              </div>
              {x.running && <progress className="block h-1.5 w-full accent-[var(--orange)]" max={1} value={x.progress} />}
              {x.error && <p className="text-[11.5px] text-[var(--danger)]">{x.error}</p>}
              {inBrine && !x.running && x.file && !x.undone && <TakeHome url={`/api/video/exports/${x.id}/file`} name={x.file.path.split(/[/\\]/).pop() ?? "video.mp4"} />}
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

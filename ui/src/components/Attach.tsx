import { useCallback, useEffect, useRef, useState, type ClipboardEvent, type DragEvent } from "react";
import { FileText, Paperclip, Type, X } from "lucide-react";
import { go } from "../App";
import { ACCEPT, ACCEPT_PHOTOS, attachURL, guessUse, kindOf, MAX_FILES, nameOf, reads, refusal, USES, type Kind, type Use } from "../lib/attach";
import { Cancelled, send, sizeText } from "../lib/upload";

export interface Attached {
  key: number;
  name: string;
  size: number;
  kind?: Kind;
  state: "sending" | "ready" | "failed";
  part: number;
  id?: string;
  /** The person's choice of what it is for. */
  use?: Use;
  /** A picture's thumbnail before it is sent (a blob: address, never decoded on the main thread). */
  preview?: string;
  error?: string;
  /** A video, kept to be handed to the Videos page. */
  video?: File;
}

interface Sent {
  files: { id: string; name: string; kind: Kind; size: number }[];
  refused?: { name: string; why: string }[] | null;
}

/** Videos dropped where the AI is asked, handed to the Videos page. */
export const handedVideos: File[] = [];

/**
 * Files attached to a message before it is sent: each sent at once, with
 * its progress and an "x"; the message then takes the ones that are ready.
 */
export function useAttach(scope: string | undefined, photosOnly = false) {
  const [list, setList] = useState<Attached[]>([]);
  const next = useRef(1);
  const cancels = useRef(new Map<number, () => void>()).current;
  const now = useRef<Attached[]>([]);
  now.current = list;
  const patch = (key: number, a: Partial<Attached>) => setList((l) => l.map((x) => (x.key === key ? { ...x, ...a } : x)));

  const add = useCallback(
    (files: FileList | File[]) => {
      if (!scope) return;
      const all = [...files];
      const room = MAX_FILES - now.current.filter((x) => x.state !== "failed").length;
      const items: Attached[] = all.map((f, i) => {
        const key = next.current++;
        const name = nameOf(f, key);
        const kind = kindOf(name);
        const no = i >= room ? `At most ${MAX_FILES} files in one message.` : refusal(name, f.size, photosOnly);
        const shows = kind === "image" && /\.(png|jpe?g|webp|svg)$/i.test(name);
        return {
          key,
          name,
          size: f.size,
          kind,
          state: no ? "failed" : "sending",
          part: 0,
          error: no || undefined,
          preview: !no && shows ? URL.createObjectURL(f) : undefined,
          video: kind === "video" && !photosOnly ? f : undefined,
        };
      });
      now.current = [...now.current, ...items];
      setList((l) => [...l, ...items]);
      items.forEach((it, i) => it.state === "sending" && start(it, all[i]));
    },
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [scope, photosOnly],
  );

  const start = (it: Attached, f: File) => {
    const s = send<Sent>(`/api/attach/${encodeURIComponent(scope!)}?name=${encodeURIComponent(it.name)}`, f, (part) => patch(it.key, { part }));
    cancels.set(it.key, s.cancel);
    s.done.then(
      (r) => {
        cancels.delete(it.key);
        const left = r.refused?.length ? `Left out of ${it.name}: ${r.refused.map((x) => `${x.name} (${x.why})`).join("; ")}` : undefined;
        setList((l) =>
          l.flatMap((x) => {
            if (x.key !== it.key) return [x];
            const got: Attached[] = r.files.map((g, i) => ({
              key: i === 0 ? x.key : next.current++,
              name: g.name,
              size: g.size,
              kind: g.kind,
              state: "ready",
              part: 1,
              id: g.id,
              preview: r.files.length === 1 ? x.preview : g.kind === "image" ? attachURL(scope!, g.id) : undefined,
            }));
            if (left) got.push({ key: next.current++, name: it.name, size: 0, state: "failed", part: 0, error: left });
            return got;
          }),
        );
      },
      (e: Error) => {
        cancels.delete(it.key);
        if (e instanceof Cancelled) setList((l) => l.filter((x) => x.key !== it.key));
        else patch(it.key, { state: "failed", error: e.message });
      },
    );
  };

  const remove = (key: number) => {
    const it = list.find((x) => x.key === key);
    cancels.get(key)?.();
    if (it?.id && scope) void fetch(attachURL(scope, it.id), { method: "DELETE" }).catch(() => undefined);
    if (it?.preview?.startsWith("blob:")) URL.revokeObjectURL(it.preview);
    setList((l) => l.filter((x) => x.key !== key));
  };
  const setUse = (key: number, use: Use) => patch(key, { use });
  /** After sending: the tray empties; the files stay, they belong to the message now. */
  const clear = () => {
    list.forEach((x) => x.preview?.startsWith("blob:") && URL.revokeObjectURL(x.preview));
    setList([]);
  };
  useEffect(() => () => cancels.forEach((c) => c()), [cancels]);

  const ready = list.filter((x) => x.state === "ready");
  return {
    scope,
    photosOnly,
    list,
    add,
    remove,
    setUse,
    clear,
    busy: list.some((x) => x.state === "sending"),
    ready,
    /** Paste of files (a picture copied) into the field; text pastes as text. */
    onPaste: (e: ClipboardEvent) => {
      const files = [...e.clipboardData.files];
      if (files.length && scope) {
        e.preventDefault();
        add(files);
      }
    },
  };
}

export type AttachState = ReturnType<typeof useAttach>;

/** What each ready file is for, from the person's choice or a clear guess; undefined when one must be asked. */
export function uses(a: AttachState, text: string, choose: boolean): { id: string; use?: Use }[] | undefined {
  const out: { id: string; use?: Use }[] = [];
  // The message's words decide only for a message with one file: with
  // several, "use our logo" says nothing of the other picture.
  const one = a.ready.length === 1;
  for (const x of a.ready) {
    const use = choose ? (x.use ?? guessUse(x.name, "") ?? (one ? guessUse(x.name, text) : undefined)) : undefined;
    if (choose && !use) return undefined;
    out.push({ id: x.id!, use });
  }
  return out;
}

/** The paperclip: a computer's files, or a phone's camera, photo library and files. */
export function AttachButton({ a, disabled }: { a: AttachState; disabled?: boolean }) {
  const input = useRef<HTMLInputElement>(null);
  if (!a.scope) return null;
  return (
    <>
      <button
        type="button"
        className="btn btn-ghost btn-icon shrink-0"
        aria-label={a.photosOnly ? "Attach photos" : "Attach files"}
        title={a.photosOnly ? "Attach photos" : "Attach files (or paste, or drop them here)"}
        disabled={disabled}
        onClick={() => input.current?.click()}
      >
        <Paperclip />
      </button>
      <input
        ref={input}
        type="file"
        multiple
        hidden
        accept={a.photosOnly ? ACCEPT_PHOTOS : ACCEPT}
        onChange={(e) => {
          if (e.target.files) a.add(e.target.files);
          e.target.value = "";
        }}
      />
    </>
  );
}

/**
 * The files attached, above the field: a thumbnail, the name, how far it
 * got, what it is for (when it may be either), and an "x".
 */
export function AttachTray({ a, choose, cli, video, asking }: { a: AttachState; choose?: boolean; cli?: string; video?: boolean; asking?: boolean }) {
  if (!a.list.length) return null;
  return (
    <ul className="mb-1 max-h-[40vh] space-y-1.5 overflow-y-auto" aria-label="Attached files">
      {a.list.map((x) => (
        <li
          key={x.key}
          className={`flex items-start gap-2 rounded-xl border px-2 py-1.5 text-[12.5px] ${x.state === "failed" ? "border-[var(--danger)]/40" : "border-[var(--line)] bg-[var(--panel-2)]"}`}
        >
          <Thumb kind={x.kind} src={x.preview} />
          <div className="min-w-0 flex-1">
            <p className="truncate font-medium" title={x.name}>
              {x.name}
            </p>
            {x.state === "sending" && (
              <>
                <progress className="mt-1 block h-1.5 w-full accent-[var(--orange)]" max={1} value={x.part} aria-label={`Sending ${x.name}`} />
                <p className="text-[11.5px] text-[var(--t3)] tabular-nums">{x.part > 0 ? `${Math.floor(x.part * 100)}% of ${sizeText(x.size)}` : "Waiting…"}</p>
              </>
            )}
            {x.state === "failed" && (
              <p className="text-[var(--danger)]" role="alert">
                {x.error}{" "}
                {x.video && (
                  <button
                    type="button"
                    className="link text-[var(--t1)]"
                    onClick={() => {
                      handedVideos.push(x.video!);
                      go("/videos");
                    }}
                  >
                    Open it on the Videos page
                  </button>
                )}
              </p>
            )}
            {x.state === "ready" && x.kind === "pdf" && !reads(cli, "pdf", video) && (
              <p className="text-[var(--t2)]">
                This model cannot read PDFs{video ? " here" : ""}. {video ? "Claude can in a design's chat; Gemini can here." : "Claude or Gemini can."}
              </p>
            )}
            {x.state === "ready" && choose && (
              <label className="mt-1 block">
                <span className="sr-only">What is {x.name} for?</span>
                <select
                  className={`input py-1 text-[12.5px] ${asking && !x.use && !guessUse(x.name, "") ? "border-[var(--orange)]" : ""}`}
                  value={x.use ?? ""}
                  aria-invalid={asking && !x.use && !guessUse(x.name, "") ? true : undefined}
                  onChange={(e) => a.setUse(x.key, e.target.value as Use)}
                >
                  <option value="">{guessUse(x.name, "") ? `For: ${USES.find((u) => u.use === guessUse(x.name, ""))!.label.toLowerCase()}` : "What is it for?"}</option>
                  {USES.map((u) => (
                    <option key={u.use} value={u.use}>
                      {u.label}
                    </option>
                  ))}
                </select>
              </label>
            )}
          </div>
          <button
            type="button"
            className="btn btn-ghost btn-icon btn-small shrink-0"
            aria-label={x.state === "sending" ? `Cancel sending ${x.name}` : `Remove ${x.name}`}
            onClick={() => a.remove(x.key)}
          >
            <X />
          </button>
        </li>
      ))}
    </ul>
  );
}

function Thumb({ kind, src }: { kind?: Kind; src?: string }) {
  if (src) return <img src={src} alt="" decoding="async" loading="lazy" className="size-10 shrink-0 rounded-lg border border-[var(--line)] bg-white object-cover" />;
  const Icon = kind === "font" ? Type : FileText;
  return (
    <span className="grid size-10 shrink-0 place-items-center rounded-lg border border-[var(--line)] bg-[var(--panel-3)] text-[var(--t3)]" aria-hidden>
      <Icon className="size-4" />
    </span>
  );
}

/** The files of a sent message. */
export function SentFiles({ scope, files }: { scope?: string; files: { id: string; name: string; kind: string; use?: string }[] }) {
  const use = (u?: string) => USES.find((x) => x.use === u)?.label;
  return (
    <ul className="mt-2 flex flex-wrap gap-1.5" aria-label="Attached files">
      {files.map((f) => (
        <li key={f.id} className="flex max-w-full items-center gap-2 rounded-lg bg-[var(--panel-2)] py-1 pr-2 pl-1 text-[12px]" title={use(f.use)}>
          <Thumb kind={f.kind as Kind} src={scope && f.kind === "image" ? attachURL(scope, f.id) : undefined} />
          <span className="min-w-0">
            <span className="block truncate">{f.name}</span>
            {use(f.use) && <span className="block truncate text-[11px] text-[var(--t3)]">{use(f.use)}</span>}
          </span>
        </li>
      ))}
    </ul>
  );
}

/** Makes an element a place to drop files on, while the agent is asked there. */
export function useDropFiles(a: AttachState) {
  const [over, setOver] = useState(false);
  return {
    over,
    props: a.scope
      ? {
          onDragOver: (e: DragEvent) => {
            if ([...e.dataTransfer.types].includes("Files")) {
              e.preventDefault();
              setOver(true);
            }
          },
          onDragLeave: (e: DragEvent) => {
            if (!e.currentTarget.contains(e.relatedTarget as Node)) setOver(false);
          },
          onDrop: (e: DragEvent) => {
            if (!e.dataTransfer.files.length) return;
            e.preventDefault();
            setOver(false);
            a.add(e.dataTransfer.files);
          },
        }
      : {},
  };
}

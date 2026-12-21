import { useCallback, useEffect, useRef, useState, type DragEvent } from "react";
import { Check, X } from "lucide-react";
import { Cancelled, refusal, send, sizeText } from "../lib/upload";

export interface Transfer {
  key: number;
  name: string;
  size: number;
  part: number;
  state: "sending" | "done" | "failed";
  error?: string;
}

export interface SendRules<T> {
  /** Where a file goes. */
  path: (file: File) => string;
  /** The largest file taken, in bytes. */
  limit: (file: File) => number;
  accepts: (name: string) => boolean;
  /** "a video Vicent opens": completes "This is not …". */
  kinds: string;
  onSent?: (answer: T, file: File) => void;
  /** After the last file of a batch ended, however it ended. */
  onIdle?: () => void;
}

/**
 * Files on their way to Vicent: each with how far it got and a way to stop
 * it. A file that is too big or of the wrong kind is refused before any of
 * it is sent, with the reason next to its name.
 */
export function useSending<T>(rules: SendRules<T>) {
  const [list, setList] = useState<Transfer[]>([]);
  const cancels = useRef(new Map<number, () => void>()).current;
  const next = useRef(1);
  const live = useRef(rules);
  live.current = rules;
  const patch = (key: number, t: Partial<Transfer>) => setList((l) => l.map((x) => (x.key === key ? { ...x, ...t } : x)));

  const add = useCallback(
    async (files: FileList | File[]) => {
      const all = [...files];
      if (!all.length) return;
      const items = all.map((f) => ({ f, key: next.current++ }));
      setList((l) => [...l.filter((x) => x.state !== "done"), ...items.map(({ f, key }) => ({ key, name: f.name, size: f.size, part: 0, state: "sending" as const }))]);
      // One at a time: a phone's connection is shared between them otherwise.
      for (const { f, key } of items) {
        const r = live.current;
        const no = refusal(f, r.limit(f), r.accepts, r.kinds);
        if (no) {
          patch(key, { state: "failed", error: no });
          continue;
        }
        const s = send<T>(r.path(f), f, (part) => patch(key, { part }));
        cancels.set(key, s.cancel);
        try {
          const answer = await s.done;
          patch(key, { state: "done", part: 1 });
          live.current.onSent?.(answer, f);
        } catch (e) {
          if (e instanceof Cancelled) setList((l) => l.filter((x) => x.key !== key));
          else patch(key, { state: "failed", error: (e as Error).message });
        } finally {
          cancels.delete(key);
        }
      }
      live.current.onIdle?.();
    },
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [],
  );
  const cancel = (key: number) => {
    const c = cancels.get(key);
    if (c) c();
    else setList((l) => l.filter((x) => x.key !== key));
  };
  // Leaving the page stops what is on its way.
  useEffect(() => () => cancels.forEach((c) => c()), [cancels]);
  return { list, add, cancel, busy: list.some((t) => t.state === "sending") };
}

/** The files on their way, under whatever started them. */
export function SendingList({ list, onCancel }: { list: Transfer[]; onCancel: (key: number) => void }) {
  if (!list.length) return null;
  return (
    <ul className="mb-4 space-y-2" aria-label="Files being sent">
      {list.map((t) => (
        <li key={t.key} className={`card px-4 py-3 text-[13px] ${t.state === "failed" ? "border-[var(--danger)]/40" : ""}`}>
          <div className="flex items-center gap-3">
            <span className="min-w-0 flex-1 truncate" title={t.name}>
              {t.name}
            </span>
            <span className="shrink-0 text-[12px] text-[var(--t2)] tabular-nums" role={t.state === "sending" ? undefined : "status"}>
              {t.state === "sending" ? (t.part > 0 ? `${Math.floor(t.part * 100)}% of ${sizeText(t.size)}` : "Waiting…") : t.state === "done" ? "Sent" : "Not sent"}
            </span>
            {t.state === "done" ? (
              <Check className="size-4 shrink-0 text-[var(--green)]" strokeWidth={2} aria-hidden />
            ) : (
              <button type="button" className="btn btn-small" onClick={() => onCancel(t.key)} aria-label={t.state === "sending" ? `Cancel sending ${t.name}` : `Dismiss ${t.name}`}>
                <X /> {t.state === "sending" ? "Cancel" : "Dismiss"}
              </button>
            )}
          </div>
          {t.state === "sending" && <progress className="mt-2 block h-1.5 w-full accent-[var(--orange)]" max={1} value={t.part} aria-label={`Sending ${t.name}`} />}
          {t.error && (
            <p className="mt-1 text-[12.5px] text-[var(--danger)]" role="alert">
              {t.error}
            </p>
          )}
        </li>
      ))}
    </ul>
  );
}

/** Makes an element a place to drop files on. */
export function useDrop(onFiles: (files: FileList) => void) {
  const [over, setOver] = useState(false);
  return {
    over,
    props: {
      onDragOver: (e: DragEvent) => {
        if ([...e.dataTransfer.types].includes("Files")) {
          e.preventDefault();
          setOver(true);
        }
      },
      onDragLeave: (e: DragEvent) => {
        if (e.currentTarget === e.target) setOver(false);
      },
      onDrop: (e: DragEvent) => {
        e.preventDefault();
        setOver(false);
        if (e.dataTransfer.files.length) onFiles(e.dataTransfer.files);
      },
    },
  };
}

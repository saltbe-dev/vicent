import { Check, ChevronDown } from "lucide-react";
import { useCallback, useEffect, useId, useRef, useState } from "react";
import { api, onEvent, type Choice, type CLI, type Message, type Models } from "../lib/api";
import { tellBrine } from "../lib/embed";

/** A time a model comes back, in the person's own clock: "19:20", or "tomorrow at 07:20". */
export function backAt(iso?: string): string {
  if (!iso) return "";
  const t = new Date(iso);
  if (Number.isNaN(t.getTime())) return "";
  const clock = t.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
  const today = new Date();
  return t.toDateString() === today.toDateString() ? clock : `${t.toLocaleDateString([], { weekday: "long" })} at ${clock}`;
}

/** One event stream for every picker on the page (a browser keeps few open at once). */
const watchers = new Set<() => void>();
let stopListening: (() => void) | null = null;
function watchModels(on: () => void): () => void {
  watchers.add(on);
  stopListening ??= onEvent((e) => {
    if (e.type === "models") watchers.forEach((w) => w());
  });
  return () => {
    watchers.delete(on);
    if (watchers.size === 0 && stopListening) {
      stopListening();
      stopListening = null;
    }
  };
}

/** The CLIs, the choice for a project (or for photos and videos: none), kept fresh. */
export function useModels(project?: string) {
  const [models, setModels] = useState<Models | null>(null);
  const load = useCallback(() => {
    api.models(project).then(setModels, () => undefined);
  }, [project]);
  useEffect(() => {
    load();
    return watchModels(load);
  }, [load]);
  const choose = (c: Choice) =>
    api.setModel(project, c).then((r) => {
      setModels((m) => (m ? { ...m, choice: r.choice, name: r.name } : m));
    });
  return { models, choose, reload: load };
}

/** Which CLIs could take over now: connected, not at their limit, not the one that stopped. */
export function others(clis: CLI[], stopped?: string): CLI[] {
  return clis.filter((c) => c.connected && !c.limited && c.id !== stopped && c.models.length > 0);
}

/** The model a CLI takes over with: its first that is not the cheap one. */
function takeoverModel(c: CLI): string {
  return (c.models.find((m) => !m.cheap) ?? c.models[0]).id;
}

/**
 * The model the AI uses here, small, next to where the person writes; a
 * press opens the list of the CLIs and their models. A CLI that is not
 * connected says how to connect it. It counts from the next message.
 */
export function ModelPicker({ project, disabled, up = true }: { project?: string; disabled?: boolean; up?: boolean }) {
  const { models, choose } = useModels(project);
  const [open, setOpen] = useState(false);
  const [err, setErr] = useState("");
  const btn = useRef<HTMLButtonElement>(null);
  const list = useRef<HTMLDivElement>(null);
  const id = useId();
  useEffect(() => {
    if (!open) return;
    (list.current?.querySelector<HTMLButtonElement>('[aria-checked="true"]') ?? list.current?.querySelector<HTMLButtonElement>("[role=menuitemradio]"))?.focus();
    const away = (e: PointerEvent) => {
      if (!list.current?.contains(e.target as Node) && !btn.current?.contains(e.target as Node)) setOpen(false);
    };
    document.addEventListener("pointerdown", away);
    return () => document.removeEventListener("pointerdown", away);
  }, [open]);
  if (!models) return null;
  const { clis, choice, embedded } = models;
  const short = shortName(models);
  const close = () => {
    setOpen(false);
    btn.current?.focus();
  };
  const onKey = (e: React.KeyboardEvent) => {
    const all = [...(list.current?.querySelectorAll<HTMLButtonElement>("button:not([disabled])") ?? [])];
    const at = all.indexOf(document.activeElement as HTMLButtonElement);
    if (e.key === "Escape") {
      e.preventDefault();
      e.stopPropagation();
      close();
    } else if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault();
      all[(at + (e.key === "ArrowDown" ? 1 : all.length - 1)) % all.length]?.focus();
    } else if (e.key === "Tab") setOpen(false);
  };
  return (
    <div className="relative min-w-0">
      <button
        ref={btn}
        type="button"
        className="model-btn"
        aria-haspopup="menu"
        aria-expanded={open}
        aria-controls={open ? id : undefined}
        aria-label={`AI model: ${models.name}. Change`}
        title={models.name}
        disabled={disabled}
        onClick={() => {
          setErr("");
          setOpen((o) => !o);
        }}
      >
        <span className="truncate">{short}</span>
        <ChevronDown className="size-3.5 shrink-0" aria-hidden />
      </button>
      {open && (
        <div
          ref={list}
          id={id}
          role="menu"
          aria-label="AI model"
          onKeyDown={onKey}
          className={`card absolute left-0 z-40 max-h-[min(28rem,60vh)] w-[min(20rem,calc(100vw-1.5rem))] overflow-y-auto p-1 shadow-xl ${up ? "bottom-full mb-1" : "top-full mt-1"}`}
        >
          <p className="px-3 pt-2 pb-1 text-[12px] text-[var(--t3)]">From your next message</p>
          {clis.map((c) => (
            <div key={c.id} role="group" aria-label={c.name} className="border-t border-[var(--line)] py-1 first-of-type:border-t-0">
              <p className="flex items-baseline justify-between gap-2 px-3 pt-1.5 pb-0.5 text-[12px] font-semibold text-[var(--t2)]">
                <span>{c.name}</span>
                {c.connected && c.limited && <span className="font-normal text-[var(--t3)]">{c.resets_at ? `At its limit until ${backAt(c.resets_at)}` : "At its limit for now"}</span>}
              </p>
              {c.connected ? (
                c.models.map((m) => {
                  const on = choice.cli === c.id && choice.model === m.id;
                  return (
                    <button
                      key={m.id || "default"}
                      type="button"
                      role="menuitemradio"
                      aria-checked={on}
                      className="flex min-h-11 w-full items-center gap-2 rounded-lg px-3 text-left text-[13px] hover:bg-[var(--panel-2)] focus-visible:bg-[var(--panel-2)] md:min-h-9"
                      onClick={() => {
                        close();
                        if (!on) choose({ cli: c.id, model: m.id }).catch((e: Error) => setErr(e.message));
                      }}
                    >
                      <Check className={`size-3.5 shrink-0 ${on ? "" : "invisible"}`} aria-hidden />
                      {m.name}
                    </button>
                  );
                })
              ) : embedded ? (
                <button
                  type="button"
                  role="menuitem"
                  className="flex min-h-11 w-full items-center rounded-lg px-3 text-left text-[13px] text-[var(--accent)] hover:bg-[var(--panel-2)] focus-visible:bg-[var(--panel-2)] md:min-h-9"
                  onClick={() => {
                    close();
                    tellBrine({ vicentConnect: { cli: c.id } });
                  }}
                >
                  Connect in Brine
                </button>
              ) : (
                <p className="px-3 pb-1.5 text-[12.5px] text-[var(--t3)]">Not on this computer. Install it and sign in to use it here.</p>
              )}
            </div>
          ))}
        </div>
      )}
      {err && (
        <p role="alert" className="absolute bottom-full left-0 mb-1 w-64 rounded-lg bg-[var(--panel-3)] px-3 py-2 text-[12px] text-[var(--danger)]">
          {err}
        </p>
      )}
    </div>
  );
}

/** "Opus", or "Codex · GPT-6.2" when it is not Claude Code: short enough for the field's corner. */
function shortName(m: Models): string {
  const cli = m.clis.find((c) => c.id === m.choice.cli);
  const model = cli?.models.find((x) => x.id === m.choice.model)?.name ?? m.choice.model;
  if (!cli) return m.name;
  if (cli.id === "claude") return model || cli.name;
  return model && !model.endsWith("default") ? `${cli.name} · ${model}` : cli.name;
}

/**
 * What the chat shows when the model reached its plan's limit: when it
 * comes back, and the other connected models that can take the
 * conversation over and finish the same request. Nothing happens by itself.
 */
export function LimitCard({ m, project, onContinue }: { m: Message; project?: string; onContinue?: (c: Choice) => Promise<void> }) {
  const { models } = useModels(project);
  const [busy, setBusy] = useState(false);
  const stopped = models?.clis.find((c) => m.model?.startsWith(c.name))?.id;
  const can = models ? others(models.clis, stopped) : [];
  const back = backAt(m.resets);
  return (
    <div className="rounded-2xl border border-[var(--line-2)] bg-[var(--panel-2)] px-3.5 py-3 text-[13px]" role="status">
      <p className="font-semibold">{m.text}</p>
      <p className="mt-1 text-[var(--t2)]">{back ? `It comes back at ${back}.` : "It comes back later."} Nothing was lost: what it did so far is kept.</p>
      {onContinue && can.length > 0 && (
        <div className="mt-2.5 flex flex-wrap gap-2">
          {can.map((c) => (
            <button
              key={c.id}
              type="button"
              className="btn"
              disabled={busy}
              onClick={() => {
                setBusy(true);
                onContinue({ cli: c.id, model: takeoverModel(c) }).finally(() => setBusy(false));
              }}
            >
              Continue with {c.name}
            </button>
          ))}
        </div>
      )}
      {onContinue && models && can.length === 0 && <p className="mt-1 text-[var(--t2)]">{models.embedded ? "To go on now, connect another AI in Brine." : "Ask again when it is back."}</p>}
    </div>
  );
}

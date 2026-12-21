import { useEffect, useRef, useState, type ReactNode } from "react";
import { ArrowUp, Check, ChevronRight, Square } from "lucide-react";
import { Markdown } from "./Markdown";
import type { Choice, Message, RunInfo } from "../lib/api";
import { LimitCard } from "./ModelPicker";

/** The conversation with the agent about this project. */
export function Chat(p: { messages: Message[]; run?: RunInfo; onSend: (text: string) => Promise<void>; onStop: () => void; intro?: ReactNode; placeholder?: string; starters?: string[]; onSelect?: () => void; /** Why the agent is working, when the person did not ask it in the chat. */ working?: string;
  /** The model picker, in the field's corner. */ picker?: ReactNode;
  /** The project, for the limit card's list of who can take over. */ project?: string;
  /** Another model takes the stopped request over. */ onContinue?: (c: Choice) => Promise<void>;
  /** The agent asked for the brand's repo: show where to give one. */ onLookRepo?: () => void;
  /** The agent made a brand sheet: open it to check. */ onBrand?: () => void;
}) {
  const [text, setText] = useState("");
  const field = useRef<HTMLTextAreaElement>(null);
  const end = useRef<HTMLDivElement>(null);
  useEffect(() => {
    end.current?.scrollIntoView({ block: "end" });
  }, [p.messages.length, p.run]);
  const send = async () => {
    const t = text.trim();
    if (!t || p.run) return;
    setText("");
    await p.onSend(t);
  };
  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <div className="relative min-h-0 flex-1 space-y-4 overflow-y-auto p-4">
        {p.messages.length === 0 && p.intro}
        {p.messages.length === 0 && !p.intro && (
          <div className="space-y-4 text-[13px]">
            <div>
              <p className="font-semibold">Say what you want to see.</p>
              <p className="mt-1 text-[var(--t2)]">The agent writes the code and every frame updates as it works. Each change can be undone.</p>
            </div>
            {p.starters && p.starters.length > 0 && (
              <div>
                <p className="label mb-2">Try one</p>
                <ul className="space-y-1.5">
                  {p.starters.map((t) => (
                    <li key={t}>
                      <button
                        type="button"
                        className="w-full rounded-xl border border-[var(--line)] bg-[var(--panel-2)] px-3 py-2.5 text-left text-[var(--t1)] transition-colors hover:border-[var(--line-2)] hover:bg-[var(--panel-3)]"
                        onClick={() => {
                          setText(t);
                          field.current?.focus();
                        }}
                      >
                        {t}
                      </button>
                    </li>
                  ))}
                </ul>
              </div>
            )}
            {p.onSelect && (
              <p className="text-[var(--t2)]">
                To change one thing,{" "}
                <button type="button" className="link" onClick={p.onSelect}>
                  turn on Select
                </button>{" "}
                and point at it. Drag an element to move it.
              </p>
            )}
          </div>
        )}
        {p.messages.map((m, i) =>
          m.kind === "limit" ? (
            <LimitCard key={i} m={m} project={p.project} onContinue={i === p.messages.length - 1 && !p.run ? p.onContinue : undefined} />
          ) : (m.kind === "offer" && p.onLookRepo) || (m.kind === "brand" && p.onBrand) ? (
            <div key={i} className="rounded-2xl border border-[var(--line-2)] px-3.5 py-3 text-[13px]">
              <Markdown text={m.text} />
              <button type="button" className="btn btn-small mt-2" onClick={m.kind === "offer" ? p.onLookRepo : p.onBrand}>
                {m.kind === "offer" ? "Look in a repo" : "Check the brand sheet"}
              </button>
            </div>
          ) : (
            <Bubble key={i} m={m} />
          ),
        )}
        {p.run && (
          <p className={`chip chip-orange ${p.working ? "items-start rounded-xl py-1.5 text-left whitespace-normal [&>.live-dot]:mt-1" : ""}`} role="status">
            <span className="live-dot" /> {p.working ?? "Working on it."} You can stop it below.
          </p>
        )}
        <div ref={end} />
      </div>
      <form
        className="field-box m-3 flex flex-col gap-1 p-2"
        onSubmit={(e) => {
          e.preventDefault();
          void send();
        }}
      >
        <textarea
          ref={field}
          rows={2}
          aria-label="Message to the agent"
          className="field-text quiet w-full resize-none bg-transparent px-2 py-1 text-[13px] placeholder:text-[var(--t3)]"
          placeholder={p.run ? "Wait for the agent, or stop it" : (p.placeholder ?? "Ask for a change…")}
          value={text}
          onChange={(e) => setText(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Enter" && !e.shiftKey) {
              e.preventDefault();
              void send();
            }
          }}
        />
        <div className="flex items-center justify-between gap-2">
          <div className="min-w-0">{p.picker}</div>
          {p.run ? (
            <button type="button" className="btn" onClick={p.onStop}>
              <Square /> Stop
            </button>
          ) : (
            <button className="btn btn-primary btn-icon" disabled={!text.trim()} aria-label="Send">
              <ArrowUp />
            </button>
          )}
        </div>
      </form>
    </div>
  );
}

function Bubble({ m }: { m: Message }) {
  switch (m.kind) {
    case "user":
      return <p className="ml-8 rounded-2xl rounded-br-md bg-[var(--panel-3)] px-3.5 py-2.5 text-[13px] whitespace-pre-wrap [overflow-wrap:anywhere]">{m.text}</p>;
    case "tool":
      return <Step m={m} />;
    case "error":
      return <p className="rounded-2xl border border-[var(--danger)]/40 px-3.5 py-2.5 text-[13px] [overflow-wrap:anywhere] text-[var(--danger)]">{m.text}</p>;
    case "done":
      return (
        <>
          {m.text && <Markdown text={m.text} />}
          {m.model && <p className="text-[11.5px] text-[var(--t3)]">{m.model}</p>}
        </>
      );
    default:
      return <Markdown text={m.text} className="text-[var(--t2)]" />;
  }
}

/** One thing the agent did, in a sentence. The tool and the file are a press away. */
function Step({ m }: { m: Message }) {
  const [open, setOpen] = useState(false);
  if (!m.detail || m.detail === m.text)
    return (
      <p className="flex items-center gap-2 text-[12.5px] text-[var(--t3)]">
        <Check className="size-3.5 shrink-0" strokeWidth={1.8} /> <span className="truncate">{m.text}</span>
      </p>
    );
  return (
    <div className="text-[12.5px] text-[var(--t3)]">
      <button type="button" className="step flex max-w-full items-center gap-2 rounded-md text-left hover:text-[var(--t2)]" aria-expanded={open} onClick={() => setOpen((o) => !o)}>
        <Check className="size-3.5 shrink-0" strokeWidth={1.8} />
        <span className="truncate">{m.text}</span>
        <ChevronRight className={`size-3 shrink-0 transition-transform ${open ? "rotate-90" : ""}`} strokeWidth={1.8} aria-hidden />
        <span className="sr-only">{open ? "Hide the details" : "Show the details"}</span>
      </button>
      {open && <p className="mt-1 ml-[1.375rem] font-mono text-[11.5px] [overflow-wrap:anywhere]">{m.detail}</p>}
    </div>
  );
}

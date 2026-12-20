import { useEffect, useRef, useState, type ReactNode } from "react";
import { ArrowUp, Square, Wrench } from "lucide-react";
import type { Message, RunInfo } from "../lib/api";

/** The conversation with the agent about this project. */
export function Chat(p: { messages: Message[]; run?: RunInfo; onSend: (text: string) => Promise<void>; onStop: () => void; intro?: ReactNode; placeholder?: string; starters?: string[]; onSelect?: () => void }) {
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
      <div className="min-h-0 flex-1 space-y-4 overflow-y-auto p-4">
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
        {p.messages.map((m, i) => (
          <Bubble key={i} m={m} />
        ))}
        {p.run && (
          <p className="chip chip-orange" role="status">
            <span className="live-dot" /> Working on it. You can stop it below.
          </p>
        )}
        <div ref={end} />
      </div>
      <form
        className="field-box m-3 flex items-end gap-2 p-2"
        onSubmit={(e) => {
          e.preventDefault();
          void send();
        }}
      >
        <textarea
          ref={field}
          rows={2}
          aria-label="Message to the agent"
          className="field-text quiet min-h-0 flex-1 resize-none bg-transparent px-2 py-1 text-[13px] placeholder:text-[var(--t3)]"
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
        {p.run ? (
          <button type="button" className="btn" onClick={p.onStop}>
            <Square /> Stop
          </button>
        ) : (
          <button className="btn btn-primary btn-icon" disabled={!text.trim()} aria-label="Send">
            <ArrowUp />
          </button>
        )}
      </form>
    </div>
  );
}

function Bubble({ m }: { m: Message }) {
  switch (m.kind) {
    case "user":
      return <p className="ml-8 rounded-2xl rounded-br-md bg-[var(--panel-3)] px-3.5 py-2.5 text-[13px] whitespace-pre-wrap">{m.text}</p>;
    case "tool":
      return (
        <p className="flex items-center gap-2 truncate font-mono text-[11.5px] text-[var(--t3)]">
          <Wrench className="size-3 shrink-0" strokeWidth={1.6} /> {m.text}
        </p>
      );
    case "error":
      return <p className="rounded-2xl border border-[var(--danger)]/40 px-3.5 py-2.5 text-[13px] text-[var(--danger)]">{m.text}</p>;
    case "done":
      return m.text ? <p className="text-[13px] whitespace-pre-wrap">{m.text}</p> : null;
    default:
      return <p className="text-[13px] whitespace-pre-wrap text-[var(--t2)]">{m.text}</p>;
  }
}

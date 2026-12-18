import { useEffect, useRef, useState } from "react";
import type { Message, RunInfo } from "../lib/api";

/** The conversation with the agent about this project. */
export function Chat(p: { messages: Message[]; run?: RunInfo; onSend: (text: string) => Promise<void>; onStop: () => void }) {
  const [text, setText] = useState("");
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
      <div className="min-h-0 flex-1 space-y-3 overflow-y-auto p-3">
        {p.messages.length === 0 && (
          <div className="text-sm text-[var(--t3)]">
            <p className="mb-2">Ask for anything: “make a to-do app with 5 screens”, “dark mode everywhere”.</p>
            <p>Or turn on Select, point at an element in a frame and say what to change. Drag an element to move it.</p>
          </div>
        )}
        {p.messages.map((m, i) => (
          <Bubble key={i} m={m} />
        ))}
        {p.run && (
          <p className="flex items-center gap-2 text-sm text-[var(--t2)]">
            <span className="live-dot" /> Working…
          </p>
        )}
        <div ref={end} />
      </div>
      <form
        className="flex gap-2 border-t border-[var(--line)] p-3"
        onSubmit={(e) => {
          e.preventDefault();
          void send();
        }}
      >
        <textarea
          rows={2}
          className="input resize-none"
          placeholder={p.run ? "Wait for the agent, or stop it" : "Ask for a change…"}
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
          <button type="button" className="btn self-end" onClick={p.onStop}>
            Stop
          </button>
        ) : (
          <button className="btn btn-primary self-end" disabled={!text.trim()}>
            Send
          </button>
        )}
      </form>
    </div>
  );
}

function Bubble({ m }: { m: Message }) {
  switch (m.kind) {
    case "user":
      return <p className="ml-6 rounded-xl bg-[var(--panel-2)] px-3 py-2 text-sm whitespace-pre-wrap">{m.text}</p>;
    case "tool":
      return <p className="truncate font-mono text-xs text-[var(--t3)]">· {m.text}</p>;
    case "error":
      return <p className="rounded-lg border border-[var(--danger)]/40 bg-[var(--danger)]/10 px-3 py-2 text-sm">{m.text}</p>;
    case "done":
      return m.text ? <p className="text-sm whitespace-pre-wrap">{m.text}</p> : null;
    default:
      return <p className="text-sm whitespace-pre-wrap text-[var(--t2)]">{m.text}</p>;
  }
}

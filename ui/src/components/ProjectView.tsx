import { useCallback, useEffect, useRef, useState } from "react";
import { api, listen, type DevStatus, type Frame, type HistoryEntry, type Message, type ProjectView as PV, type RunInfo, type Token, type Component } from "../lib/api";
import { pickCommand, readPick, type PickCommand, type PickMessage } from "../lib/pick";
import { lastUndoable } from "../lib/history";
import { go } from "../App";
import { Canvas } from "./Canvas";
import { Chat } from "./Chat";
import { History } from "./History";
import { PickPanel } from "./PickPanel";
import { AddFrame } from "./AddFrame";
import { Library } from "./Library";
import { Export } from "./Export";

export type Pick = { frame: string; msg: Extract<PickMessage, { kind: "select" | "move" }> };

/** One project: the canvas of frames, the chat and the history. */
export function ProjectView({ id }: { id: string }) {
  const [pv, setPV] = useState<PV | null>(null);
  const [frames, setFrames] = useState<Frame[]>([]);
  const [dev, setDev] = useState<DevStatus>({ state: "stopped" });
  const [run, setRun] = useState<RunInfo | undefined>();
  const [messages, setMessages] = useState<Message[]>([]);
  const [history, setHistory] = useState<HistoryEntry[]>([]);
  const [error, setError] = useState("");
  const [selecting, setSelecting] = useState(false);
  const [pick, setPick] = useState<Pick | null>(null);
  const [waiting, setWaiting] = useState<string | null>(null); // a move sent to this frame
  const [tab, setTab] = useState<"chat" | "history" | "library">("chat");
  const [tokens, setTokens] = useState<Token[]>([]);
  const [components, setComponents] = useState<Component[]>([]);
  const [highlight, setHighlight] = useState<string[]>([]);
  const [panel, setPanel] = useState(true);
  const [adding, setAdding] = useState(false);
  const [exporting, setExporting] = useState(false);
  const [zoom, setZoom] = useState(0.5);
  const [fitSignal, setFitSignal] = useState(0);
  const [zoomSignal, setZoomSignal] = useState({ factor: 1, n: 0 });
  const frameEls = useRef(new Map<string, HTMLIFrameElement>()).current;
  const selectingRef = useRef(selecting);
  selectingRef.current = selecting;

  const fail = (e: unknown) => setError((e as Error).message);
  const loadHistory = useCallback(() => {
    api.history(id).then((r) => setHistory(r.history), fail);
    // Every change is a commit: the components may have changed too.
    api.components(id).then((r) => setComponents(r.components), () => {});
  }, [id]);

  useEffect(() => {
    api
      .open(id)
      .then((v) => {
        setPV(v);
        setFrames(v.config.frames);
        setDev(v.dev);
        setRun(v.run);
      })
      .catch(fail);
    api.chat(id).then((r) => setMessages(r.messages), fail);
    api.tokens(id).then((r) => setTokens(r.tokens), fail);
    loadHistory();
  }, [id, loadHistory]);

  const tell = useCallback(
    (frame: string | null, cmd: PickCommand) => {
      if (!pv?.preview) return;
      const send = (el: HTMLIFrameElement) => el.contentWindow?.postMessage(pickCommand(cmd), pv.preview!);
      if (frame) {
        const el = frameEls.get(frame);
        if (el) send(el);
      } else frameEls.forEach(send);
    },
    [pv?.preview, frameEls],
  );

  // Events from the daemon.
  useEffect(
    () =>
      listen((e) => {
        if (e.project !== id) return;
        switch (e.type) {
          case "frames":
            setFrames(e.data as Frame[]);
            break;
          case "dev":
            setDev(e.data as DevStatus);
            break;
          case "tokens":
            setTokens(e.data as Token[]);
            break;
          case "message":
            setMessages((m) => [...m, e.data as Message]);
            break;
          case "history":
            loadHistory();
            break;
          case "run": {
            const d = e.data as { state: string; run: RunInfo };
            setRun(d.state === "running" ? d.run : undefined);
            if (d.state !== "running") setWaiting(null);
            break;
          }
          case "config-error":
            setError(String(e.data));
            break;
        }
      }),
    [id, loadHistory],
  );

  // Messages from Brine's selector in the frames.
  useEffect(() => {
    const on = (e: MessageEvent) => {
      const m = readPick(e, pv?.preview);
      if (!m) return;
      let frame: string | undefined;
      frameEls.forEach((el, fid) => {
        if (el.contentWindow === e.source) frame = fid;
      });
      if (!frame) return;
      if (m.kind === "select" || m.kind === "move") {
        // One pick at a time: the others are cleared.
        frameEls.forEach((el, fid) => {
          if (fid !== frame) el.contentWindow?.postMessage(pickCommand("clear"), pv!.preview!);
        });
        setPick({ frame, msg: m });
      } else if (m.kind === "cancel") setPick((p) => (p?.frame === frame ? null : p));
      else if (m.kind === "applied") setWaiting((w) => (w === frame ? null : w));
    };
    addEventListener("message", on);
    return () => removeEventListener("message", on);
  }, [pv?.preview, frameEls]);

  // Select mode on and off, in every frame (and in each one that loads).
  useEffect(() => {
    tell(null, selecting ? "on" : "off");
    if (!selecting) setPick(null);
  }, [selecting, tell]);
  const onFrameLoad = (fid: string) => {
    if (selectingRef.current) tell(fid, "on");
  };

  // Keys: S toggles Select, Ctrl/⌘+Z undoes the last change, Esc drops a pick.
  useEffect(() => {
    const on = (e: KeyboardEvent) => {
      const t = e.target as HTMLElement;
      if (t.closest("input, textarea, select")) return;
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "z" && !e.shiftKey) {
        e.preventDefault();
        void undoLast();
      } else if (e.key === "s" && !e.metaKey && !e.ctrlKey) setSelecting((s) => !s);
      else if (e.key === "Escape") dropPick();
    };
    addEventListener("keydown", on);
    return () => removeEventListener("keydown", on);
  });

  const dropPick = () => {
    if (!pick) return;
    tell(pick.frame, pick.msg.kind === "move" ? "undo" : "clear");
    setPick(null);
  };

  const sendPick = async (note: string) => {
    if (!pick) return;
    setError("");
    try {
      await api.ask(id, { text: note, frame: pick.frame, pick: pick.msg });
      if (pick.msg.kind === "move") {
        // The page was never changed: it shows the old order until the
        // agent's edit reaches it, and the selector says when it does.
        tell(pick.frame, "sent");
        setWaiting(pick.frame);
      } else tell(pick.frame, "clear");
      setPick(null);
      setTab("chat");
    } catch (e) {
      fail(e);
    }
  };

  const undo = async (commit: string) => {
    setError("");
    try {
      await api.undo(id, commit);
    } catch (e) {
      fail(e);
    }
  };
  const undoLast = async () => {
    const e = lastUndoable(history);
    if (e && !run) await undo(e.commit);
  };

  const onMoveFrame = (fid: string, x: number, y: number) => {
    setFrames((fs) => fs.map((f) => (f.id === fid ? { ...f, x, y } : f)));
    api.updateFrame(id, fid, { x, y }).catch((e) => {
      fail(e);
      api.project(id).then((v) => setFrames(v.config.frames));
    });
  };
  const onFrameMenu = (fid: string, a: "remove" | "reload" | "tab") => {
    const f = frames.find((x) => x.id === fid);
    if (!f || !pv?.preview) return;
    if (a === "reload") {
      const el = frameEls.get(fid);
      if (el) el.src = pv.preview + f.path;
    } else if (a === "tab") window.open(pv.preview + f.path, "_blank", "noopener");
    else if (confirm(`Remove the frame “${f.name}” from the canvas? Its page stays in the code, and you can undo this.`))
      api.removeFrame(id, fid).catch(fail);
  };

  const ready = dev.state === "running";
  const last = lastUndoable(history);
  return (
    <div className="flex h-full flex-col">
      <header className="flex flex-wrap items-center gap-2 border-b border-[var(--line)] bg-[var(--panel)] px-3 py-2">
        <button type="button" className="btn" onClick={() => go("/")} aria-label="Projects">
          ←
        </button>
        <h1 className="mr-1 truncate font-semibold">{pv?.project.name ?? "…"}</h1>
        <DevChip dev={dev} />
        <span className="flex-1" />
        <button
          type="button"
          className="btn"
          aria-pressed={selecting}
          disabled={!ready}
          onClick={() => setSelecting((s) => !s)}
          title="Point at an element to ask for a change, or drag one to move it (S)"
        >
          Select
        </button>
        <button type="button" className="btn" onClick={() => setAdding(true)}>
          + Frame
        </button>
        <button type="button" className="btn" disabled={!frames.length} onClick={() => setExporting(true)}>
          Export
        </button>
        <span className="hidden items-center gap-1 sm:flex">
          <button type="button" className="btn" onClick={() => setZoomSignal((z) => ({ factor: 1 / 1.25, n: z.n + 1 }))} aria-label="Zoom out">
            −
          </button>
          <button type="button" className="btn w-16 justify-center" onClick={() => setFitSignal((n) => n + 1)} title="Fit every frame">
            {Math.round(zoom * 100)}%
          </button>
          <button type="button" className="btn" onClick={() => setZoomSignal((z) => ({ factor: 1.25, n: z.n + 1 }))} aria-label="Zoom in">
            +
          </button>
        </span>
        <button type="button" className="btn" disabled={!last || !!run} onClick={() => void undoLast()} title={last ? `Undo: ${last.subject.replace(/^vicent: /, "")} (Ctrl+Z)` : "Nothing to undo"}>
          ↶ Undo
        </button>
        <button type="button" className="btn md:hidden" onClick={() => setPanel((s) => !s)}>
          {panel ? "Canvas" : "Chat"}
        </button>
      </header>
      {error && (
        <div className="flex items-start justify-between gap-3 border-b border-[var(--danger)]/40 bg-[var(--danger)]/10 px-3 py-2 text-sm">
          <span>{error}</span>
          <button type="button" className="text-[var(--t2)]" onClick={() => setError("")}>
            ✕
          </button>
        </div>
      )}
      {pv?.tampered && (
        <div className="flex items-center justify-between gap-3 border-b border-[var(--danger)]/40 bg-[var(--danger)]/10 px-3 py-2 text-sm">
          <span>This project's .git folder changed outside Vicent, so Vicent does not run git there. Check .git/config and .git/hooks.</span>
          <button type="button" className="btn" onClick={() => api.trust(id).then(() => api.project(id).then(setPV), fail)}>
            I checked it
          </button>
        </div>
      )}
      <div className="relative flex min-h-0 flex-1">
        <div className={`relative min-w-0 flex-1 ${panel ? "hidden md:block" : ""}`}>
          <Canvas
            frames={frames}
            preview={pv?.preview}
            ready={ready}
            frameEls={frameEls}
            selected={pick?.frame ?? waiting ?? undefined}
            highlight={highlight}
            onFrameLoad={onFrameLoad}
            onMoveFrame={onMoveFrame}
            onFrameMenu={onFrameMenu}
            fitSignal={fitSignal}
            zoomSignal={zoomSignal}
            onZoom={setZoom}
          />
          {!ready && <DevOverlay dev={dev} />}
          {pick && (
            <PickPanel
              pick={pick}
              frameName={frames.find((f) => f.id === pick.frame)?.name ?? pick.frame}
              busy={!!run}
              onSend={sendPick}
              onCancel={dropPick}
            />
          )}
          {waiting && !pick && (
            <p className="absolute bottom-4 left-1/2 flex -translate-x-1/2 items-center gap-2 rounded-full border border-[var(--line)] bg-[var(--panel)] px-4 py-2 text-sm">
              <span className="live-dot" /> Sent. Waiting for the agent to move it…
            </p>
          )}
        </div>
        <aside data-canvas-cover className={`flex min-h-0 w-full flex-col border-l border-[var(--line)] bg-[var(--panel)] md:w-[380px] ${panel ? "" : "hidden md:flex"}`}>
          <nav className="flex border-b border-[var(--line)]">
            {(["chat", "history", "library"] as const).map((t) => (
              <button
                key={t}
                type="button"
                className={`flex-1 py-2 text-sm font-medium capitalize ${tab === t ? "border-b-2 border-[var(--t1)] text-[var(--t1)]" : "text-[var(--t3)]"}`}
                onClick={() => setTab(t)}
              >
                {t}
              </button>
            ))}
          </nav>
          {tab === "chat" ? (
            <Chat
              messages={messages}
              run={run}
              onSend={(text) => api.ask(id, { text }).then(() => undefined, fail)}
              onStop={() => api.cancel(id).catch(fail)}
            />
          ) : tab === "history" ? (
            <History entries={history} busy={!!run} onUndo={undo} />
          ) : (
            <Library
              tokens={tokens}
              components={components}
              frames={frames}
              onHighlight={setHighlight}
              busy={!!run}
              onSet={(path, value) =>
                api.setToken(id, path, value).then(
                  (t) => setTokens((list) => list.map((x) => (x.path === t.path ? t : x))),
                  (e) => {
                    fail(e);
                    throw e;
                  },
                )
              }
            />
          )}
        </aside>
      </div>
      {exporting && pv && <Export project={id} name={pv.project.name} frames={frames} onClose={() => setExporting(false)} />}
      {adding && pv && (
        <AddFrame
          presets={pv.presets}
          taken={frames.map((f) => f.id)}
          onClose={() => setAdding(false)}
          onAdd={async (f) => {
            await api.addFrame(id, f);
            setAdding(false);
          }}
          onFigma={async (url, name) => {
            await api.importFigma(id, url, name);
            setAdding(false);
            setTab("chat");
            setPanel(true);
          }}
        />
      )}
    </div>
  );
}

function DevChip({ dev }: { dev: DevStatus }) {
  const text: Record<DevStatus["state"], string> = {
    stopped: "Stopped",
    installing: "Installing packages…",
    starting: "Starting…",
    running: "Live",
    failed: "Dev server failed",
  };
  const color = dev.state === "running" ? "bg-emerald-400" : dev.state === "failed" ? "bg-[var(--danger)]" : "bg-[var(--accent)]";
  return (
    <span className="flex items-center gap-1.5 text-xs text-[var(--t2)]" title={dev.error}>
      <span className={`inline-block h-2 w-2 rounded-full ${color}`} />
      {text[dev.state]}
    </span>
  );
}

function DevOverlay({ dev }: { dev: DevStatus }) {
  if (dev.state !== "failed") return null;
  return (
    <div className="absolute inset-x-4 bottom-4 rounded-xl border border-[var(--danger)]/40 bg-[var(--panel)] p-4 text-sm">
      <p className="mb-2 font-medium">The project's dev server is not running.</p>
      <p className="text-[var(--t2)]">{dev.error}</p>
    </div>
  );
}

import { ask } from "../lib/ask";
import { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
import { ArrowLeft, Download, Frame as FrameIcon, History as HistoryIcon, MessageSquare, Maximize, Minus, Palette, Keyboard, LayoutGrid, MousePointer2, Plus, Send, Shapes, Undo2, X } from "lucide-react";
import { api, listen, type DevStatus, type Frame, type HistoryEntry, type Message, type ProjectView as PV, type RunInfo, type Token, type Component, type Screen, type SessionLink } from "../lib/api";
import { pickBody, pickCommand, pickStep, readPick, type Box, type PickCommand, type PickMessage, type PickRect, type PickStep } from "../lib/pick";
import { lastUndoable } from "../lib/history";
import { starters } from "../lib/starters";
import { embed, readWatch, returnedFromBrine, reviewClosedFromBrine, tellBrine } from "../lib/embed";
import { go } from "../App";
import { Canvas, type FrameAction } from "./Canvas";
import { Chat } from "./Chat";
import { History } from "./History";
import { PickPanel, type QuickOp } from "./PickPanel";
import { AddFrame } from "./AddFrame";
import { Library } from "./Library";
import { Export } from "./Export";
import { fullScreen, Present } from "./Present";
import { ModelPicker, useModels } from "./ModelPicker";
import { Feed } from "./Feed";
import { BrandPanel, useLookInRepo } from "./Brand";
import { posts } from "../lib/feed";
import { Modal } from "./Modal";

/** What is picked in a frame, and where it is in that frame's page. */
export type Pick = { frame: string; msg: Extract<PickMessage, { kind: "select" | "move" }>; rect: PickRect };

/** The keys of a project, as a person reads them (? shows them). */
const KEYS: [string, string][] = [
  ["S", "Turn Select on or off"],
  ["↑ ↓", "In Select: the element around, or the first one inside"],
  ["← →", "In Select: the element before or after"],
  ["Shift click", "In Select: add an element to the selection"],
  ["Enter", "Write the request for what is selected, then send it"],
  ["Esc", "Let go of the selection, then leave Select"],
  ["Ctrl Z", "Undo the last change (⌘ Z on a Mac)"],
  ["F", "Show a frame in full screen (← → the others, Esc to come back)"],
  ["+ −", "Zoom in or out"],
  ["0", "Fit every frame"],
  ["?", "Show this list"],
];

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
  const [more, setMore] = useState(false); // taps add to the selection
  const [focusSignal, setFocusSignal] = useState(0);
  const [viewTick, setViewTick] = useState(0);
  const [place, setPlace] = useState<{ target: Box | null; frame: Box | null; area: { width: number; height: number } }>({ target: null, frame: null, area: { width: 0, height: 0 } });
  const card = useRef<HTMLDivElement>(null);
  const waitingRef = useRef(waiting);
  waitingRef.current = waiting;
  const [tab, setTab] = useState<"chat" | "history" | "library" | "brand">("chat");
  const lookRepo = useLookInRepo(id);
  const { models } = useModels(id);
  const [tokens, setTokens] = useState<Token[]>([]);
  const [components, setComponents] = useState<Component[]>([]);
  const [highlight, setHighlight] = useState<string[]>([]);
  const [panel, setPanel] = useState(true);
  const [adding, setAdding] = useState(false);
  const [exporting, setExporting] = useState(false);
  // The frame shown in full screen.
  const [presenting, setPresenting] = useState<string | null>(null);
  const present = (fid: string) => {
    fullScreen();
    setPresenting(fid);
  };
  const [feed, setFeed] = useState(false);
  const [keys, setKeys] = useState(false);
  const [zoom, setZoom] = useState(0.5);
  const [fitSignal, setFitSignal] = useState(0);
  const [zoomSignal, setZoomSignal] = useState({ factor: 1, n: 0 });
  // Inside Brine one project at a time has the frames: the name of the one that took them from this one.
  const [taken, setTaken] = useState<string | null>(null);
  const inBrine = embed().embedded;
  // The copy of a Brine session's app: where it came from and what is not sent yet.
  const [link, setLink] = useState<SessionLink | undefined>();
  const [screens, setScreens] = useState<Record<string, Screen>>({});
  // The session's server came (the tunnel) or its settings did: the frames
  // that could not get their data load again.
  const [recheck, setRecheck] = useState<{ ids?: string[] } | null>(null);
  const afterSettings = useRef(false);
  const [peek, setPeek] = useState<string[]>([]); // frames shown live whatever their page's state
  const [sent, setSent] = useState<"" | "asked" | "returned">("");
  const [about, setAbout] = useState(false);
  const [hideMissing, setHideMissing] = useState(false);
  /** A small edit went to the agent, because the code did not say plainly where it is written. */
  const [handed, setHanded] = useState(false);
  useEffect(() => {
    if (!run) setHanded(false);
  }, [run]);
  const frameEls = useRef(new Map<string, HTMLIFrameElement>()).current;
  const selectingRef = useRef(selecting);
  selectingRef.current = selecting;

  const fail = (e: unknown) => setError((e as Error).message);
  const loadHistory = useCallback(() => {
    api.history(id).then((r) => setHistory(r.history), fail);
    // Every change is a commit: the components may have changed too.
    api.components(id).then((r) => setComponents(r.components), () => {});
  }, [id]);

  const byId = (list: Screen[] | undefined) => Object.fromEntries((list ?? []).map((x) => [x.id, x]));
  const refreshLink = useCallback(() => {
    api.project(id).then(
      (v) => {
        setLink(v.brine);
        setScreens(byId(v.screens));
      },
      () => {},
    );
  }, [id]);

  useEffect(() => {
    api
      .open(id)
      .then((v) => {
        setPV(v);
        setFrames(v.config.frames);
        setDev(v.dev);
        setRun(v.run);
        setLink(v.brine);
        setScreens(byId(v.screens));
      })
      .catch(fail);
    api.chat(id).then((r) => setMessages(r.messages), fail);
    api.tokens(id).then((r) => setTokens(r.tokens), fail);
    loadHistory();
  }, [id, loadHistory]);

  const tell = useCallback(
    (frame: string | null, cmd: PickCommand | PickCommand["cmd"]) => {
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
        if (e.type === "open") {
          const d = e.data as { project: string; name: string };
          if (d.project === id) setTaken(null);
          else {
            setTaken(d.name);
            setSelecting(false);
            setPV((v) => (v ? { ...v, preview: undefined } : v));
          }
          return;
        }
        if (e.project !== id) return;
        switch (e.type) {
          case "frames":
            setFrames(e.data as Frame[]);
            break;
          case "dev":
            setDev(e.data as DevStatus);
            if (afterSettings.current && (e.data as DevStatus).state === "running") {
              afterSettings.current = false;
              setRecheck({});
            }
            break;
          case "tokens":
            setTokens(e.data as Token[]);
            break;
          case "message":
            setMessages((m) => [...m, e.data as Message]);
            break;
          case "history":
            loadHistory();
            refreshLink();
            setSent("");
            break;
          case "brine":
            refreshLink();
            if (e.data === "returned") setSent("returned");
            if (e.data === "undone") setSent("");
            if (e.data === "repaired") setRepaired((n) => n + 1);
            if (e.data === "settings") afterSettings.current = true;
            break;
          case "recheck":
            setRecheck({ ids: e.data as string[] });
            break;
          case "screens":
            setScreens(byId(e.data as Screen[]));
            break;
          case "run": {
            const d = e.data as { state: string; run: RunInfo };
            setRun(d.state === "running" ? d.run : undefined);
            if (d.state !== "running") {
              // A move still shown as sent: the page is what counts now.
              if (waitingRef.current) tell(waitingRef.current, "clear");
              setWaiting(null);
            }
            break;
          }
          case "config-error":
            setError(String(e.data));
            break;
        }
      }),
    [id, loadHistory, tell, refreshLink],
  );

  // The watch in each frame's page says how the page came up; the daemon
  // decides how the frame is shown. Brine says when the person accepted.
  useEffect(() => {
    const told = new Map<string, string>();
    const on = (e: MessageEvent) => {
      if (returnedFromBrine(e) === id) {
        setSent("returned");
        refreshLink();
        return;
      }
      if (reviewClosedFromBrine(e) === id) {
        setSent((s) => (s === "returned" ? s : ""));
        refreshLink();
        return;
      }
      const report = readWatch(e, pv?.preview);
      if (!report) return;
      let frame: string | undefined;
      frameEls.forEach((el, fid) => {
        if (el.contentWindow === e.source) frame = fid;
      });
      const text = JSON.stringify(report);
      if (!frame || told.get(frame) === text || text.length > 20000) return;
      told.set(frame, text);
      const fid = frame;
      api.health(id, fid, report).then(
        (r) => r.screen && setScreens((all) => ({ ...all, [fid]: r.screen! })),
        () => {},
      );
    };
    const askAll = () => pv?.preview && frameEls.forEach((el) => el.contentWindow?.postMessage({ vicentWatch: "report" }, pv.preview!));
    addEventListener("message", on);
    const t = setInterval(askAll, 3000);
    return () => {
      removeEventListener("message", on);
      clearInterval(t);
    };
  }, [id, pv?.preview, frameEls, refreshLink]);

  // Messages from Vicent's selector in the frames.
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
          if (fid === frame) return;
          el.contentWindow?.postMessage(pickCommand("clear"), pv!.preview!);
          el.contentWindow?.postMessage(pickCommand("leave"), pv!.preview!);
        });
        setPick({ frame, msg: m, rect: m.rect });
      } else if (m.kind === "rect") setPick((p) => (p && p.frame === frame ? { ...p, rect: m.rect } : p));
      else if (m.kind === "cancel") setPick((p) => (p?.frame === frame ? null : p));
      else if (m.kind === "applied") setWaiting((w) => (w === frame ? null : w));
      else if (m.kind === "exit") setSelecting(false);
      else if (m.kind === "focus") setFocusSignal((n) => n + 1);
    };
    addEventListener("message", on);
    return () => removeEventListener("message", on);
  }, [pv?.preview, frameEls]);

  // Select mode on and off, in every frame (and in each one that loads).
  useEffect(() => {
    tell(null, selecting ? "on" : "off");
    if (!selecting) {
      setPick(null);
      setMore(false);
    }
  }, [selecting, tell]);
  // The pointer is in one frame at most: what the others showed under it goes.
  const onFramePointer = (fid: string, inside: boolean) => {
    if (!selectingRef.current) return;
    frameEls.forEach((_el, other) => {
      if (inside ? other !== fid : other === fid) tell(other, "leave");
    });
  };
  const onFrameLoad = (fid: string) => {
    if (selectingRef.current) tell(fid, "on");
    if (pv?.preview) frameEls.get(fid)?.contentWindow?.postMessage({ vicentWatch: "report" }, pv.preview);
  };
  // After a repair the pages load again, with what now stands in.
  const reloadFrames = () => {
    if (!pv?.preview) return;
    frameEls.forEach((el, fid) => {
      const f = frames.find((x) => x.id === fid);
      if (f) el.src = pv.preview + f.path;
    });
  };
  const [repaired, setRepaired] = useState(0);
  useEffect(() => {
    if (repaired) reloadFrames();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [repaired]);
  const screensRef = useRef(screens);
  screensRef.current = screens;
  useEffect(() => {
    if (!recheck || !pv?.preview) return;
    frameEls.forEach((el, fid) => {
      const f = frames.find((x) => x.id === fid);
      const sc = screensRef.current[fid];
      const again = recheck.ids ? recheck.ids.includes(fid) : !!sc && (!!sc.trouble || sc.view !== "live");
      if (f && again) el.src = pv.preview + f.path;
    });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [recheck]);
  const onScreen = (fid: string, a: "again" | "live" | "still" | "stop" | "nosamples") => {
    if (a === "live") setPeek((l) => [...l.filter((x) => x !== fid), fid]);
    else setPeek((l) => l.filter((x) => x !== fid));
    if (a === "stop") {
      api.stopRepair(id).catch(fail);
      return;
    }
    if (a === "nosamples") {
      ask({ title: "Show without sample data?", body: "Screens that need data the app cannot get here will show a picture from the session again. Your changes stay as they are.", confirm: "Show without it" }).then((yes) => {
        if (yes) api.removeSamples(id).catch(fail);
      });
      return;
    }
    if (a === "again") {
      if (link) api.repair(id).catch(fail);
      const el = frameEls.get(fid);
      const f = frames.find((x) => x.id === fid);
      if (el && f && pv?.preview) el.src = pv.preview + f.path;
      else api.open(id).then(setPV, fail);
    }
  };
  const sendToBrine = () => {
    tellBrine({ vicentSend: { project: id } });
    setSent("asked");
  };
  useEffect(() => {
    tell(null, { cmd: "more", on: more });
  }, [more, tell]);

  // Keys (the list a person sees is KEYS, below): S toggles Select, Ctrl/⌘+Z undoes the last change. In Select the
  // arrows walk the page's hierarchy, Enter goes to the request, Esc drops
  // what is picked and then leaves Select.
  useEffect(() => {
    const on = (e: KeyboardEvent) => {
      const t = e.target as HTMLElement;
      if (t.closest("input, textarea, select, [role=dialog], [role=alertdialog]")) return;
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "z" && !e.shiftKey) {
        e.preventDefault();
        void undoLast();
        return;
      }
      if (e.metaKey || e.ctrlKey) return;
      if (presenting) return; // its own keys
      if (e.key === "?") setKeys(true);
      else if (e.key === "f" && pv?.preview && frames.length) present(pick?.frame ?? frames[0].id);
      else if (e.key === "0" || e.key === "1") setFitSignal((n) => n + 1);
      else if (e.key === "+" || e.key === "=") setZoomSignal((z) => ({ factor: 1.25, n: z.n + 1 }));
      else if (e.key === "-") setZoomSignal((z) => ({ factor: 1 / 1.25, n: z.n + 1 }));
      else if (e.key === "s") setSelecting((s) => !s);
      else if (e.key === "Escape") {
        if (pick) dropPick();
        else setSelecting(false);
      } else if (selecting) {
        const step = pickStep(e.key, e.altKey, false);
        if (step || e.key === "Enter") {
          if (t.closest("button, a") && e.key === "Enter") return; // Enter presses the button
          e.preventDefault();
          if (pick && step) go1(step);
          else if (pick) setFocusSignal((n) => n + 1);
          else if (frames[0]) tell(frames[0].id, "first");
        }
      }
    };
    addEventListener("keydown", on);
    return () => removeEventListener("keydown", on);
  });

  const go1 = (to: PickStep | number) => pick && tell(pick.frame, { cmd: "go", to });

  // Where the picked element is on the canvas: its panel goes next to it.
  useLayoutEffect(() => {
    const box = card.current?.getBoundingClientRect();
    if (!box) return;
    let target: Box | null = null;
    let frame: Box | null = null;
    const el = pick && frameEls.get(pick.frame);
    const f = pick && frames.find((x) => x.id === pick.frame);
    if (pick && el && f) {
      const r = el.getBoundingClientRect();
      const k = r.width / f.width;
      frame = { x: r.left - box.left, y: r.top - box.top, width: r.width, height: r.height };
      if (pick.rect.w > 0 && pick.rect.h > 0) target = { x: frame.x + pick.rect.x * k, y: frame.y + pick.rect.y * k, width: pick.rect.w * k, height: pick.rect.h * k };
    }
    const next = { target, frame, area: { width: box.width, height: box.height } };
    setPlace((was) => (JSON.stringify(was) === JSON.stringify(next) ? was : next));
  }, [pick, frames, viewTick, panel, frameEls]);

  const dropPick = () => {
    if (!pick) return;
    tell(pick.frame, pick.msg.kind === "move" ? "undo" : "clear");
    setPick(null);
    setMore(false);
  };

  const sendPick = async (note: string, files?: { id: string; use?: string }[]) => {
    if (!pick) return;
    setError("");
    try {
      await api.ask(id, { text: note, frame: pick.frame, pick: pickBody(pick.msg), files });
      if (pick.msg.kind === "move") {
        // The page was never changed: it shows the old order until the
        // agent's edit reaches it, and the selector says when it does.
        tell(pick.frame, "sent");
        setWaiting(pick.frame);
      } else tell(pick.frame, "clear");
      setPick(null);
      setMore(false);
      setTab("chat");
    } catch (e) {
      fail(e);
    }
  };

  // A click's worth of change: Vicent writes it itself when the code makes
  // it certain, and the element stays picked for the next one; else it
  // becomes a request to the agent.
  const quick = async (op: QuickOp) => {
    if (!pick || pick.msg.kind !== "select") return "direct" as const;
    const r = await api.quick(id, { frame: pick.frame, pick: pickBody(pick.msg), op });
    if (r.how === "agent") {
      setHanded(true);
      tell(pick.frame, "clear");
      setPick(null);
      setMore(false);
      setTab("chat");
    }
    return r.how;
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
  const onFrameMenu = (fid: string, a: FrameAction) => {
    const f = frames.find((x) => x.id === fid);
    if (!f || !pv?.preview) return;
    if (a === "present") present(fid);
    else if (a === "reload") {
      const el = frameEls.get(fid);
      if (el) el.src = pv.preview + f.path;
    } else if (a === "tab") window.open(pv.preview + f.path, "_blank", "noopener");
    else
      void ask({ title: `Remove “${f.name}”?`, body: "The frame leaves the canvas. Its page stays in the code, and you can undo this.", confirm: "Remove", danger: true }).then((yes) => {
        if (yes) api.removeFrame(id, fid).catch(fail);
      });
  };

  const ready = dev.state === "running";
  const last = lastUndoable(history);
  const tools = (
    <>
      <button
        type="button"
        className={`btn ${selecting ? "accent-ring" : ""}`}
        aria-pressed={selecting}
        disabled={!ready}
        onClick={() => setSelecting((s) => !s)}
        title="Select (S): click an element to change it, Shift+click for several, drag one to move it"
      >
        <MousePointer2 /> Select
      </button>
      <button type="button" className="btn" onClick={() => setAdding(true)} title="Add a frame">
        <Plus /> Frame
      </button>
      <span className="ml-auto flex items-center rounded-full border border-[var(--line)] bg-[var(--panel-2)] md:ml-0" role="group" aria-label="Zoom">
        <button type="button" className="btn btn-ghost btn-icon" onClick={() => setZoomSignal((z) => ({ factor: 1 / 1.25, n: z.n + 1 }))} aria-label="Zoom out">
          <Minus />
        </button>
        <button
          type="button"
          className="min-w-12 self-stretch rounded-md text-center text-[12px] text-[var(--t2)] tabular-nums hover:text-[var(--t1)]"
          onClick={() => setFitSignal((n) => n + 1)}
          title="Fit every frame"
          aria-label={`Zoom ${Math.round(zoom * 100)}%. Fit every frame`}
        >
          {Math.round(zoom * 100)}%
        </button>
        <button type="button" className="btn btn-ghost btn-icon" onClick={() => setZoomSignal((z) => ({ factor: 1.25, n: z.n + 1 }))} aria-label="Zoom in">
          <Plus />
        </button>
      </span>
    </>
  );
  return (
    <div className="flex h-full flex-col">
      <header className={`flex shrink-0 items-center gap-1.5 px-2 py-1.5 sm:px-3 md:h-12 md:py-0 ${inBrine ? "-order-2" : ""}`}>
        <button type="button" className="btn btn-ghost btn-icon shrink-0" onClick={() => go("/")} aria-label="Back to projects" title="Back to projects">
          <ArrowLeft />
        </button>
        {link ? (
          // The name is the way to "where this came from": on a phone there is no room for the session's chip.
          <h1 className="flex min-w-0 text-[14px] font-semibold">
            <button
              type="button"
              className="flex min-h-11 min-w-0 items-center gap-1.5 rounded-lg text-left md:min-h-0"
              onClick={() => setAbout(true)}
              title="Where this project came from"
              aria-label={`${pv?.project.name ?? ""}, from the session ${link.session || "in Brine"}. About this copy`}
            >
              <span className="truncate">{pv?.project.name ?? "…"}</span>
              <span className="chip chip-blue hidden min-w-0 shrink font-normal sm:inline-flex">
                <span className="truncate">{link.session || "From Brine"}</span>
              </span>
            </button>
          </h1>
        ) : (
          <h1 className="min-w-0 truncate text-[14px] font-semibold">{pv?.project.name ?? "…"}</h1>
        )}
        <DevChip dev={dev} compact={!!link} />
        <span className="flex-1" />
        {/* The canvas' tools: on a phone they float over the canvas, in reach of the thumb. */}
        <div className="hidden items-center gap-1.5 md:flex">{tools}</div>
        <button
          type="button"
          className="btn btn-icon shrink-0"
          disabled={!last || !!run}
          onClick={() => void undoLast()}
          aria-label={last ? `Undo: ${last.subject.replace(/^vicent: /, "")}` : "Undo"}
          title={last ? `Undo: ${last.subject.replace(/^vicent: /, "")} (Ctrl+Z)` : "Nothing to undo"}
        >
          <Undo2 />
        </button>
        <button
          type="button"
          className="btn btn-ghost btn-icon shrink-0"
          disabled={!frames.length || !pv?.preview}
          onClick={() => present(pick?.frame ?? frames[0].id)}
          aria-label="Full screen"
          title="Full screen (F)"
        >
          <Maximize />
        </button>
        <button type="button" className="btn btn-ghost btn-icon hidden md:inline-flex" onClick={() => setKeys(true)} aria-label="Keyboard shortcuts" title="Keyboard shortcuts (?)">
          <Keyboard />
        </button>
        {posts(frames).length > 0 && (
          <button type="button" className="btn btn-icon shrink-0" onClick={() => setFeed(true)} aria-label="Feed" title="Feed: the posts as on your profile">
            <LayoutGrid />
          </button>
        )}
        {link ? (
          <>
            <button type="button" className="btn btn-icon shrink-0" disabled={!frames.length} onClick={() => setExporting(true)} aria-label="Export" title="Export">
              <Download />
            </button>
            <SendButton link={link} busy={!!run} sent={sent} onSend={sendToBrine} />
          </>
        ) : (
          <button type="button" className="btn btn-primary" disabled={!frames.length} onClick={() => setExporting(true)} aria-label="Export">
            <Download /> <span className="hidden sm:inline">Export</span>
          </button>
        )}
      </header>
      {link && sent && (
        <p className={`mx-2 mb-2 rounded-xl px-4 py-2 text-[13px] ${inBrine ? "-order-1" : ""} ${sent === "returned" ? "bg-[var(--green)]/10 text-[var(--green)]" : "bg-[var(--panel-2)] text-[var(--t2)]"}`} role="status">
          {sent === "returned"
            ? "Your changes are in the session now."
            : "Brine is showing your changes for review. Nothing enters the session until you accept them there."}
        </p>
      )}
      {link && link.missing.length > 0 && link.settings === 0 && !hideMissing && !sent && (
        <div className={`card mx-2 mb-2 flex items-start justify-between gap-3 px-4 py-2.5 text-[13px] ${inBrine ? "-order-1" : ""}`} role="note">
          <span>
            The app's settings ({words(link.missing)}) did not come with the copy, so some screens may show sample data or a picture.
            {inBrine ? (
              <>
                {" "}
                <button type="button" className="btn btn-small mt-1.5" onClick={() => tellBrine({ type: "vicentSettings", project: id })}>
                  Use the app's settings
                </button>
              </>
            ) : (
              " To lend them, open the app from Brine again and allow it."
            )}
          </span>
          <button type="button" className="btn btn-ghost btn-icon -my-1.5 -mr-2 shrink-0" onClick={() => setHideMissing(true)} aria-label="Dismiss">
            <X className="size-4" strokeWidth={1.6} />
          </button>
        </div>
      )}
      {error && (
        <div className="card mx-2 mb-2 flex items-start justify-between gap-3 border-[var(--danger)]/40 px-4 py-2.5 text-[13px] text-[var(--danger)]" role="alert">
          <span>{error}</span>
          <button type="button" className="btn btn-ghost btn-icon -my-1.5 -mr-2 shrink-0" onClick={() => setError("")} aria-label="Dismiss">
            <X className="size-4" strokeWidth={1.6} />
          </button>
        </div>
      )}
      {pv?.tampered && (
        <div className="card mx-2 mb-2 flex items-center justify-between gap-3 border-[var(--danger)]/40 px-4 py-2.5 text-[13px]">
          <span className="chip chip-red">Git paused</span>
          <span className="flex-1">This project's .git folder changed outside Vicent, so Vicent does not run git there. Check .git/config and .git/hooks.</span>
          <button type="button" className="btn" onClick={() => api.trust(id).then(() => api.project(id).then(setPV), fail)}>
            I checked it
          </button>
        </div>
      )}
      <div className="relative flex min-h-0 flex-1 gap-2 px-2 pb-2">
        <div ref={card} className={`card relative min-w-0 flex-1 overflow-hidden ${panel ? "hidden md:block" : ""}`}>
          <Canvas
            frames={frames}
            preview={pv?.preview}
            ready={ready}
            frameEls={frameEls}
            selected={pick?.frame ?? waiting ?? undefined}
            highlight={highlight}
            onFrameLoad={onFrameLoad}
            onFramePointer={onFramePointer}
            onMoveFrame={onMoveFrame}
            onFrameMenu={onFrameMenu}
            fitSignal={fitSignal}
            zoomSignal={zoomSignal}
            onZoom={setZoom}
            onView={() => setViewTick((n) => n + 1)}
            screens={screens}
            stillSrc={(fid) => `/api/projects/${id}/frames/${fid}/still`}
            peek={peek}
            onScreen={onScreen}
            waiting={waitingWords(dev, !!link)}
          />
          {/* On a phone the canvas' tools are here, over its lower edge. */}
          {!pick && !taken && <div className="absolute inset-x-2 bottom-2 flex items-center gap-1.5 md:hidden">{tools}</div>}
          {!ready && !taken && <DevOverlay dev={dev} onRetry={() => api.open(id).then(setPV, fail)} />}
          {taken && (
            <div className="absolute inset-0 grid place-items-center bg-[var(--panel)] p-6">
              <div className="max-w-sm text-center text-[13px]" role="status">
                <p className="mb-1 text-[15px] font-semibold">“{taken}” is open now</p>
                <p className="mb-4 text-[var(--t2)]">Vicent shows the frames of one project at a time. Nothing here was lost: open this project again to go on with it.</p>
                <button
                  type="button"
                  className="btn btn-primary"
                  onClick={() => {
                    setError("");
                    api.open(id).then((v) => {
                      setPV(v);
                      setDev(v.dev);
                      setTaken(null);
                    }, fail);
                  }}
                >
                  Open this project here
                </button>
              </div>
            </div>
          )}
          {pick && (
            <PickPanel
              pick={pick}
              frameName={frames.find((f) => f.id === pick.frame)?.name ?? pick.frame}
              busy={!!run}
              tokens={tokens}
              target={place.target}
              frame={place.frame}
              area={place.area}
              more={more}
              focusSignal={focusSignal}
              onSend={sendPick}
              attach={{ scope: id, cli: models?.choice.cli }}
              picker={<ModelPicker project={id} />}
              onCancel={dropPick}
              onGo={go1}
              onPeek={(up) => tell(pick.frame, { cmd: "peek", up })}
              onDrop={(index) => tell(pick.frame, { cmd: "drop", index })}
              onMore={setMore}
              onQuick={quick}
            />
          )}
          {waiting && !pick && (
            <p className="chip chip-orange absolute bottom-4 left-1/2 -translate-x-1/2 px-3 py-1.5 text-[12.5px]">
              <span className="live-dot" /> Sent. Waiting for the agent to move it…
            </p>
          )}
        </div>
        <aside data-canvas-cover className={`card flex min-h-0 w-full flex-col overflow-hidden md:w-[380px] ${panel ? "" : "hidden md:flex"}`}>
          <nav className="hidden gap-1 border-b border-[var(--line)] p-2 md:flex" aria-label="Panel">
            {(
              [
                ["chat", "Chat", MessageSquare],
                ["history", "History", HistoryIcon],
                ["library", "Library", Shapes],
                ["brand", "Brand", Palette],
              ] as const
            ).map(([t, label, Icon]) => (
              <button key={t} type="button" className="nav-item flex-1 justify-center" aria-current={tab === t} onClick={() => setTab(t)}>
                <Icon /> {label}
              </button>
            ))}
          </nav>
          {tab === "chat" ? (
            <Chat
              messages={messages}
              run={run}
              starters={starters(frames, history.length)}
              working={handed ? "Vicent could not make this change in the code itself, so the agent is making it." : undefined}
              onSelect={
                ready
                  ? () => {
                      setPanel(false);
                      setSelecting(true);
                    }
                  : undefined
              }
              onSend={(text, files) => api.ask(id, { text, files }).then(() => undefined, fail)}
              attach={{ scope: id, choose: true, cli: models?.choice.cli }}
              onStop={() => api.cancel(id).catch(fail)}
              picker={<ModelPicker project={id} />}
              project={id}
              onContinue={(c) => api.continueWith(id, c).then(() => undefined, fail)}
              onLookRepo={lookRepo.look}
              onBrand={() => setTab("brand")}
            />
          ) : tab === "brand" ? (
            <BrandPanel project={id} onError={fail} />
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
      {/* On a phone: the canvas and the panel's tabs, one at a time, under the thumb. */}
      {/* Inside Brine, whose own tabs are down there, they go on top instead. */}
      <nav
        aria-label="Views"
        className={`grid shrink-0 grid-cols-5 gap-1 border-[var(--line)] px-2 md:hidden ${inBrine ? "-order-1 mb-1.5 border-b pb-1.5" : "border-t pt-1.5 pb-[max(0.375rem,env(safe-area-inset-bottom))]"}`}
      >
        <button type="button" className={`nav-item ${inBrine ? "nav-row justify-center" : ""}`} aria-current={!panel} onClick={() => setPanel(false)}>
          <FrameIcon /> Design
        </button>
        {(
          [
            ["chat", "Chat", MessageSquare],
            ["history", "History", HistoryIcon],
            ["library", "Library", Shapes],
            ["brand", "Brand", Palette],
          ] as const
        ).map(([t, label, Icon]) => (
          <button
            key={t}
            type="button"
            className={`nav-item relative ${inBrine ? "nav-row justify-center" : ""}`}
            aria-current={panel && tab === t}
            onClick={() => {
              setTab(t);
              setPanel(true);
            }}
          >
            <Icon /> {label}
            {t === "chat" && run && <span className="live-dot absolute top-1.5 right-[calc(50%-1.1rem)] text-[var(--orange)]" aria-label="The agent is working" />}
          </button>
        ))}
      </nav>
      {lookRepo.dialog}
      {keys && (
        <Modal title="Keyboard shortcuts" onClose={() => setKeys(false)}>
          <dl className="grid grid-cols-[auto_1fr] items-baseline gap-x-4 gap-y-2.5 text-[13px]">
            {KEYS.map(([k, what]) => (
              <div key={k} className="contents">
                <dt className="flex gap-1">
                  {k.split(" ").map((x) => (
                    <kbd key={x} className="rounded-md border border-[var(--line-2)] bg-[var(--panel-2)] px-1.5 py-0.5 font-sans text-[12px]">
                      {x}
                    </kbd>
                  ))}
                </dt>
                <dd className="text-[var(--t2)]">{what}</dd>
              </div>
            ))}
          </dl>
        </Modal>
      )}
      {about && link && (
        <Modal title="From a Brine session" onClose={() => setAbout(false)}>
          <AboutSession link={link} name={pv?.project.name ?? ""} />
        </Modal>
      )}
      {feed && <Feed project={id} frames={frames} onClose={() => setFeed(false)} />}
      {presenting && pv?.preview && <Present frames={frames} start={presenting} preview={pv.preview} onClose={() => setPresenting(null)} />}
      {exporting && pv && <Export project={id} name={pv.project.name} frames={frames} onClose={() => setExporting(false)} />}
      {adding && pv && (
        <AddFrame
          presets={pv.presets}
          taken={frames.map((f) => f.id)}
          app={pv.brine ? id : undefined}
          have={frames.map((f) => f.path)}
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

/** "a", "a and b", "a, b and c". */
function words(list: string[]) {
  if (list.length < 2) return list.join("");
  return list.slice(0, -1).join(", ") + " and " + list[list.length - 1];
}

/** What an empty frame says while the app is not up. */
function waitingWords(dev: DevStatus, guest: boolean) {
  if (dev.state === "installing") return guest ? "Installing this app's packages. The first time takes a minute or two." : "Installing packages…";
  if (dev.state === "failed") return "The app did not start here.";
  return guest ? "Starting the app…" : "Starting…";
}

/** The main button of a project that came from a session, when there is something to send. */
function SendButton({ link, busy, sent, onSend }: { link: SessionLink; busy: boolean; sent: string; onSend: () => void }) {
  const n = link.unsent.files;
  if (n === 0)
    return (
      <span className="chip shrink-0" title={sent === "returned" || link.returned ? "The session has everything you changed here" : "Nothing changed here yet"}>
        {sent === "returned" || link.returned ? "Sent" : "No changes"}
      </span>
    );
  return (
    <button
      type="button"
      className="btn btn-primary shrink-0"
      disabled={busy}
      onClick={onSend}
      title={busy ? "The agent is working: send when it is done" : `Send ${n} changed ${n === 1 ? "file" : "files"} to the session, for you to review there`}
    >
      <Send /> <span className="hidden sm:inline">Send to Brine</span>
      <span className="sm:hidden">Send</span>
      <span className="rounded-full bg-black/15 px-1.5 text-[12px] tabular-nums" aria-label={`${n} changed ${n === 1 ? "file" : "files"}`}>
        {n}
      </span>
    </button>
  );
}

/** What a project that came from a session is, in a person's words. */
function AboutSession({ link, name }: { link: SessionLink; name: string }) {
  const up = link.tunnel.ports.filter((p) => p.ok).map((p) => String(p.port));
  const down = link.tunnel.ports.filter((p) => !p.ok);
  const n = link.unsent.files;
  return (
    <div className="space-y-3 text-[13px] text-[var(--t2)]">
      <p>
        “{name}” is a copy of the app in your session <strong className="text-[var(--t1)]">{link.session || "in Brine"}</strong>
        {link.app ? ` (${link.app})` : ""}. You change the copy here. Nothing enters the session's code until you send it and accept it there.
      </p>
      <p>
        {n === 0
          ? "There is nothing to send now."
          : `${n} changed ${n === 1 ? "file" : "files"} not sent yet (+${link.unsent.additions} −${link.unsent.deletions}): ${link.unsent.names.slice(0, 6).join(", ")}${n > 6 ? "…" : ""}`}
      </p>
      <p>
        {link.tunnel.connected && up.length > 0
          ? `The copy talks to the session's own services (${up.length === 1 ? "port" : "ports"} ${words(up)}), so its screens show the same data.`
          : "The copy is not connected to the session's services now. A screen that needs them shows sample data or a picture from the session."}
        {down.map((p) => ` Port ${p.port} is not connected: ${p.reason ?? "it is in use"}.`).join("")}
      </p>
      <p>
        {link.settings > 0
          ? `The app's settings (${link.settings}) are lent to it while Vicent runs. They are not saved here, and the agent does not get them.`
          : link.missing.length > 0
            ? `The app's settings (${words(link.missing)}) are not here. Open the app from Brine again to allow them.`
            : "The app has no settings files."}
      </p>
      {!link.direct && <p>Small edits (a text, a color) are made at once when Vicent finds where they are written; otherwise it asks the agent, and says so.</p>}
    </div>
  );
}

function DevChip({ dev, compact }: { dev: DevStatus; compact?: boolean }) {
  const text: Record<DevStatus["state"], string> = {
    stopped: "Stopped",
    installing: "Installing packages",
    starting: "Starting",
    running: "Live",
    failed: "Dev server failed",
  };
  const kind = dev.state === "running" ? "chip-green" : dev.state === "failed" ? "chip-red" : dev.state === "stopped" ? "" : "chip-orange";
  return (
    <span className={`chip shrink-0 ${kind} ${compact ? "max-sm:[&>span:last-child]:hidden" : ""}`} title={dev.error ?? text[dev.state]}>
      <span className={dev.state === "running" ? "inline-block size-1.5 rounded-full bg-current" : dev.state === "failed" || dev.state === "stopped" ? "inline-block size-1.5 rounded-full bg-current" : "live-dot"} />
      <span>{text[dev.state]}</span>
    </span>
  );
}

function DevOverlay({ dev, onRetry }: { dev: DevStatus; onRetry: () => void }) {
  if (dev.state !== "failed") return null;
  return (
    <div className="card absolute inset-x-4 bottom-4 border-[var(--danger)]/40 p-4 text-[13px]" role="alert">
      <p className="mb-1 font-semibold">Your app did not start, so the frames are empty.</p>
      <p className="mb-3 text-[var(--t2)]">You can ask the agent in the chat to fix it, or start it again.</p>
      <pre className="mb-3 max-h-32 overflow-auto rounded-lg bg-[#0c0c0c] p-2.5 font-mono text-[11.5px] whitespace-pre-wrap text-[var(--t2)]">{dev.error}</pre>
      <button type="button" className="btn" onClick={onRetry}>
        Start again
      </button>
    </div>
  );
}

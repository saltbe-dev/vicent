import { useCallback, useEffect, useLayoutEffect, useRef, useState, type PointerEvent as RPointerEvent } from "react";
import type { Frame, Screen } from "../lib/api";
import { fit, fitPad, inside, openArea, pinch, showsSize, troubleWords, visible, zoomAt, zoomIn, type Point, type Rect, type View } from "../lib/canvas";

/** The sandbox of a frame: the page runs, but cannot reach the UI around it. */
export const SANDBOX = "allow-scripts allow-same-origin allow-forms allow-modals allow-popups allow-downloads";

interface Props {
  frames: Frame[];
  preview?: string;
  ready: boolean;
  frameEls: Map<string, HTMLIFrameElement>;
  selected?: string;
  /** Frames to point out (those that use a component). */
  highlight?: string[];
  onFrameLoad: (id: string) => void;
  /** The pointer came into a frame's page, or left it. */
  onFramePointer?: (id: string, inside: boolean) => void;
  onMoveFrame: (id: string, x: number, y: number) => void;
  onFrameMenu: (id: string, action: FrameAction) => void;
  fitSignal: number;
  onZoom: (z: number) => void;
  /** Told whenever what the canvas shows moved (a pan, a zoom, a new size). */
  onView?: () => void;
  zoomSignal: { factor: number; n: number };
  /** How each frame is shown (a picture from the session while its page is not up, a mark on sample data). */
  screens?: Record<string, Screen>;
  /** The address of a frame's picture from the session. */
  stillSrc?: (id: string) => string;
  /** Frames the person asked to see live, whatever state their page is in. */
  peek?: string[];
  /** "again": load the page again. "live": show the page as it is. "still": back to the picture. */
  onScreen?: (id: string, action: "again" | "live" | "still" | "stop" | "nosamples") => void;
  /** What stands in an empty frame while the app is not up. */
  waiting?: string;
}

/** What a frame's menu does. */
export type FrameAction = "present" | "reload" | "tab" | "remove";

type Drag =
  | { kind: "pan"; sx: number; sy: number; vx: number; vy: number }
  | { kind: "pinch"; ids: [number, number]; from: [Point, Point]; view: View }
  | { kind: "frame"; id: string; sx: number; sy: number; fx: number; fy: number; moved: boolean };

/**
 * The canvas: every frame an iframe at its real size, scaled with the view.
 * Inside a frame the page sees its own size, so its layout and Vicent's
 * selector work as on a real device.
 */
export function Canvas(p: Props) {
  const box = useRef<HTMLDivElement>(null);
  const [view, setView] = useState<View>({ x: 40, y: 60, zoom: 0.5 });
  const [size, setSize] = useState({ w: 0, h: 0 });
  const [drag, setDrag] = useState<Drag | null>(null);
  const [moving, setMoving] = useState<{ id: string; x: number; y: number } | null>(null);
  const fitted = useRef(false);
  // Whether the person moved the view since it was last fitted: until then
  // a new size (a turned phone, a panel opened) fits the frames again.
  const touched = useRef(false);
  const fingers = useRef(new Map<number, Point>()).current;

  useLayoutEffect(() => {
    const el = box.current;
    if (!el) return;
    const ro = new ResizeObserver(() => setSize({ w: el.clientWidth, h: el.clientHeight }));
    ro.observe(el);
    return () => ro.disconnect();
  }, []);

  // The part of the canvas that can be seen: panels marked
  // data-canvas-cover (the chat) may lie over it.
  const area = useCallback((): Rect => {
    const el = box.current;
    if (!el) return { x: 0, y: 0, width: 0, height: 0 };
    const b = el.getBoundingClientRect();
    const covers = [...document.querySelectorAll("[data-canvas-cover]")].map((c) => c.getBoundingClientRect());
    return openArea({ x: b.left, y: b.top, width: b.width, height: b.height }, covers);
  }, []);

  const doFit = useCallback(() => {
    if (!size.w) return;
    const a = area();
    touched.current = false;
    setView(fit(p.frames, a, fitPad(a)));
  }, [p.frames, size, area]);

  // Fit once the frames and the size are known, and on request.
  useEffect(() => {
    if (!fitted.current && size.w && p.frames.length) {
      fitted.current = true;
      doFit();
    }
  }, [doFit, size.w, p.frames.length]);
  useEffect(() => {
    if (fitted.current && !touched.current && size.w && p.frames.length) doFit();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [size.w, size.h]);
  useEffect(() => {
    if (p.fitSignal) doFit();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [p.fitSignal]);
  useEffect(() => {
    if (!p.zoomSignal.n) return;
    touched.current = true;
    setView((v) => zoomIn(v, p.zoomSignal.factor, area()));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [p.zoomSignal.n]);
  // New frames (the agent made screens) that land out of sight bring every
  // frame into view.
  const known = useRef<Set<string> | null>(null);
  useEffect(() => {
    const ids = new Set(p.frames.map((f) => f.id));
    const before = known.current;
    known.current = ids;
    if (!before || !fitted.current || !size.w) return;
    const added = p.frames.filter((f) => !before.has(f.id));
    if (added.length && added.some((f) => !inside(f, view, area()))) doFit();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [p.frames]);
  const onZoom = useRef(p.onZoom);
  onZoom.current = p.onZoom;
  useEffect(() => {
    onZoom.current(view.zoom);
  }, [view.zoom]);
  const onView = useRef(p.onView);
  onView.current = p.onView;
  useLayoutEffect(() => {
    onView.current?.();
  }, [view, size, moving]);

  // Wheel: pinch or Ctrl/⌘ zooms at the pointer, otherwise it pans.
  useEffect(() => {
    const el = box.current;
    if (!el) return;
    const on = (e: WheelEvent) => {
      e.preventDefault();
      const r = el.getBoundingClientRect();
      touched.current = true;
      if (e.ctrlKey || e.metaKey) {
        setView((v) => zoomAt(v, Math.exp(-e.deltaY * 0.01), e.clientX - r.left, e.clientY - r.top));
      } else {
        setView((v) => ({ ...v, x: v.x - e.deltaX, y: v.y - e.deltaY }));
      }
    };
    el.addEventListener("wheel", on, { passive: false });
    return () => el.removeEventListener("wheel", on);
  }, []);

  const down = (e: RPointerEvent) => {
    if (e.button !== 0 && e.button !== 1) return;
    (e.target as Element).setPointerCapture?.(e.pointerId);
    fingers.set(e.pointerId, at(e));
    if (fingers.size === 2) {
      // Two fingers: they zoom and move the view together.
      const [a, b] = [...fingers.entries()];
      setDrag({ kind: "pinch", ids: [a[0], b[0]], from: [a[1], b[1]], view });
      return;
    }
    setDrag({ kind: "pan", sx: e.clientX, sy: e.clientY, vx: view.x, vy: view.y });
  };
  /** Where a pointer is, in the canvas' own coordinates. */
  const at = (e: RPointerEvent): Point => {
    const r = box.current?.getBoundingClientRect();
    return { x: e.clientX - (r?.left ?? 0), y: e.clientY - (r?.top ?? 0) };
  };
  const frameDown = (e: RPointerEvent, f: Frame) => {
    if (e.button !== 0) return;
    e.stopPropagation();
    (e.target as Element).setPointerCapture?.(e.pointerId);
    setDrag({ kind: "frame", id: f.id, sx: e.clientX, sy: e.clientY, fx: f.x, fy: f.y, moved: false });
  };
  const move = (e: RPointerEvent) => {
    if (fingers.has(e.pointerId)) fingers.set(e.pointerId, at(e));
    if (!drag) return;
    if (drag.kind === "pinch") {
      const [a, b] = [fingers.get(drag.ids[0]), fingers.get(drag.ids[1])];
      if (a && b) {
        touched.current = true;
        setView(pinch(drag.view, drag.from, [a, b]));
      }
      return;
    }
    const dx = e.clientX - drag.sx;
    const dy = e.clientY - drag.sy;
    if (drag.kind === "pan") {
      if (dx || dy) touched.current = true;
      setView((v) => ({ ...v, x: drag.vx + dx, y: drag.vy + dy }));
    } else {
      if (!drag.moved && Math.abs(dx) + Math.abs(dy) < 4) return;
      drag.moved = true;
      setMoving({ id: drag.id, x: Math.round(drag.fx + dx / view.zoom), y: Math.round(drag.fy + dy / view.zoom) });
    }
  };
  const up = (e: RPointerEvent) => {
    fingers.delete(e.pointerId);
    if (drag?.kind === "frame" && moving) p.onMoveFrame(moving.id, moving.x, moving.y);
    else if (drag?.kind === "frame" && !drag.moved) {
      // A tap on a frame's name: that frame, as large as it fits.
      const f = p.frames.find((x) => x.id === drag.id);
      const a = area();
      if (f && size.w) {
        touched.current = true;
        setView(fit([f], a, fitPad(a)));
      }
    }
    setDrag(null);
    setMoving(null);
  };

  const label = Math.max(11, 12 / view.zoom);
  return (
    <div
      ref={box}
      className="relative h-full w-full touch-none overflow-hidden bg-[radial-gradient(circle,#1f1f1f_1px,transparent_1px)] [background-size:24px_24px]"
      style={{ cursor: drag?.kind === "pan" ? "grabbing" : "default" }}
      onPointerDown={down}
      onPointerMove={move}
      onPointerUp={up}
      onPointerCancel={up}
    >
      <div className="absolute top-0 left-0 origin-top-left" style={{ transform: `translate(${view.x}px, ${view.y}px) scale(${view.zoom})` }}>
        {p.frames.map((f) => {
          const at = moving?.id === f.id ? moving : f;
          const show = visible({ ...f, ...at }, view, size.w, size.h);
          const sc = p.screens?.[f.id];
          const peeking = p.peek?.includes(f.id);
          // The picture from the session covers the page while the page is not a screen.
          const still = sc?.still && p.stillSrc && !peeking && (sc.view === "still" || !p.ready);
          // In trouble with no picture and nobody working on it: a card, never a white page or the app's raw error.
          const card = !!sc?.trouble && !still && !sc.repairing && !peeking;
          return (
            <div key={f.id} className="absolute" style={{ left: at.x, top: at.y, width: f.width, height: f.height }}>
              <div
                className="absolute bottom-full left-0 flex w-full cursor-grab items-center justify-between gap-2 pb-[0.4em] text-[var(--t2)] select-none"
                style={{ fontSize: label }}
                onPointerDown={(e) => frameDown(e, f)}
                title={`${f.name}, ${f.width}×${f.height}. Click to zoom to this frame, drag to move it`}
              >
                <span className={`truncate font-medium ${p.selected === f.id ? "text-[var(--blue)]" : ""}`}>{f.name}</span>
                <span className="flex shrink-0 items-center gap-[0.6em] text-[var(--t3)]">
                  {showsSize(f.name, `${f.width}×${f.height}`, f.width * view.zoom, label * view.zoom) && `${f.width}×${f.height}`}
                  <FrameMenu onAction={(a) => p.onFrameMenu(f.id, a)} />
                </span>
              </div>
              <div
                className={`relative h-full w-full overflow-hidden bg-white shadow-[0_8px_40px_rgba(0,0,0,.45)] ${p.selected === f.id || p.highlight?.includes(f.id) ? "outline-2 outline-[var(--blue)]" : "outline-1 outline-[var(--line)]"}`}
                style={{ outlineStyle: "solid" }}
              >
                {p.preview && p.ready && show ? (
                  <iframe
                    ref={(el) => {
                      if (el) p.frameEls.set(f.id, el);
                      else p.frameEls.delete(f.id);
                    }}
                    title={f.name}
                    src={p.preview + f.path}
                    sandbox={SANDBOX}
                    width={f.width}
                    height={f.height}
                    className="block border-0"
                    style={{ pointerEvents: drag ? "none" : "auto" }}
                    onLoad={() => p.onFrameLoad(f.id)}
                    onPointerEnter={() => p.onFramePointer?.(f.id, true)}
                    onPointerLeave={() => p.onFramePointer?.(f.id, false)}
                  />
                ) : (
                  !still &&
                  !card && (
                    <div className="grid h-full place-items-center bg-[var(--panel-2)] p-[2em] text-center text-[var(--t2)]" style={{ fontSize: label * 1.2 }}>
                      {p.ready ? "" : (sc?.reason ?? p.waiting ?? "Starting…")}
                    </div>
                  )
                )}
                {still && <img src={p.stillSrc!(f.id)} alt={`${f.name}, as the session shows it`} draggable={false} className="absolute inset-0 h-full w-full bg-white object-cover object-top" />}
                {card && <FrameTrouble screen={sc!} name={f.name} size={label} small={f.width * view.zoom < 200} onAction={(a) => p.onScreen?.(f.id, a)} />}
                {sc && !card && (still || (sc.reason && sc.view === "live" && p.ready && !peeking) || peeking || sc.repairing) && (
                  <FrameNote screen={sc} still={!!still} peeking={!!peeking} size={label} small={f.width * view.zoom < 200 ? "tiny" : f.width * view.zoom < 420} onAction={(a) => p.onScreen?.(f.id, a)} />
                )}
                {sc?.view === "sample" && <SampleMark screen={sc} size={label} onRemove={() => p.onScreen?.(f.id, "nosamples")} />}
              </div>
            </div>
          );
        })}
      </div>
      {p.frames.length === 0 && (
        <p className="absolute inset-0 grid place-items-center text-[13px] text-[var(--t2)]">No frames yet: add one, or ask for screens in the chat.</p>
      )}
    </div>
  );
}

/** Under a frame that is not plainly live: why, and what can be done. Sized like the frame's name, so it reads at any zoom. */
function FrameNote({
  screen,
  still,
  peeking,
  size,
  small,
  onAction,
}: {
  screen: Screen;
  still: boolean;
  peeking: boolean;
  size: number;
  /** The frame is small on the screen: the short words only, the reason on hover (zoom in to read it). */
  small: boolean | "tiny";
  onAction: (a: "again" | "live" | "still" | "stop" | "nosamples") => void;
}) {
  // Too small to hold words and buttons: one short word, the rest once the person zooms in.
  if (small === "tiny")
    return (
      <div className="absolute inset-x-0 bottom-0 truncate bg-[#0c0c0cee] px-[0.6em] py-[0.3em] text-center text-white" style={{ fontSize: size }} role="status" title={screen.reason}>
        {screen.repairing ? "Working…" : peeking ? "As it is here" : still ? "Picture" : "Not live"}
      </div>
    );
  const btn = "rounded-[0.6em] border border-white/25 px-[0.8em] py-[0.45em] font-medium hover:bg-white/10";
  return (
    <div
      className="absolute inset-x-0 bottom-0 flex flex-wrap items-center gap-x-[0.9em] gap-y-[0.5em] bg-[#0c0c0cee] px-[1em] py-[0.7em] text-left text-white"
      style={{ fontSize: size }}
      role="status"
      title={screen.reason}
      onPointerDown={(e) => e.stopPropagation()}
    >
      <span className={`min-w-0 ${small ? "w-full truncate" : "flex-1 basis-[14em]"}`}>
        <strong className="font-semibold">
          {screen.repairing ? "Vicent is working on this screen. " : peeking ? "The page as it is here. " : still ? "A picture from the session. " : "Not live yet. "}
        </strong>
        {!small && <span className="text-white/75">{screen.reason}</span>}
      </span>
      {screen.repairing ? (
        <button type="button" className={btn} onClick={() => onAction("stop")}>
          Stop
        </button>
      ) : peeking ? (
        <button type="button" className={btn} onClick={() => onAction("still")}>
          {screen.still ? "Back to the picture" : "Hide the page"}
        </button>
      ) : (
        <>
          <button type="button" className={btn} onClick={() => onAction("again")}>
            Try again
          </button>
          {still && (
            <button type="button" className={btn} onClick={() => onAction("live")}>
              {screen.trouble === "sign-in" ? "Sign in here" : "See the page"}
            </button>
          )}
        </>
      )}
    </div>
  );
}

/** Covers a frame in trouble that has no picture: its name, what happened, and what to do. */
function FrameTrouble({
  screen,
  name,
  size,
  small,
  onAction,
}: {
  screen: Screen;
  name: string;
  size: number;
  small: boolean;
  onAction: (a: "again" | "live") => void;
}) {
  const [details, setDetails] = useState(false);
  const btn = "rounded-[0.6em] border border-[var(--line)] px-[0.9em] py-[0.5em] font-medium hover:bg-white/5";
  return (
    <div
      className="absolute inset-0 grid place-items-center overflow-auto bg-[var(--panel-2)] p-[1.5em] text-left text-[var(--t1)]"
      style={{ fontSize: size * 1.1 }}
      role="status"
      onPointerDown={(e) => e.stopPropagation()}
    >
      <div className="w-full max-w-[26em]">
        <p className="truncate font-semibold">{name}</p>
        <p className="mt-[0.4em] text-[var(--t2)]">{troubleWords(screen)}</p>
        {!small && screen.no_cli && (
          <p className="mt-[0.4em] text-[var(--t2)]">No AI is signed in, so Vicent cannot look for sample data to show it with.</p>
        )}
        {!small && (
          <div className="mt-[1em] flex flex-wrap gap-[0.6em]">
            <button type="button" className={btn} onClick={() => onAction("again")}>
              Try again
            </button>
            <button type="button" className={btn} aria-expanded={details} onClick={() => setDetails((d) => !d)}>
              {details ? "Hide details" : "Show details"}
            </button>
          </div>
        )}
        {details && !small && (
          <div className="mt-[1em] space-y-[0.5em] text-[0.9em] text-[var(--t2)]">
            {screen.reason && <p>{screen.reason}</p>}
            {screen.detail && <p className="font-mono break-words whitespace-pre-wrap">{screen.detail}</p>}
            {(screen.failed ?? []).length > 0 && (
              <ul className="font-mono break-all">
                {screen.failed!.map((f, i) => (
                  <li key={i}>
                    {f.method} {f.url} {f.status ? f.status : "(no answer)"}
                  </li>
                ))}
              </ul>
            )}
            <button type="button" className={btn} onClick={() => onAction("live")}>
              {screen.trouble === "sign-in" ? "Sign in here" : "See the page anyway"}
            </button>
          </div>
        )}
      </div>
    </div>
  );
}

/** A small mark on a frame that shows sample data, with what was replaced. */
function SampleMark({ screen, size, onRemove }: { screen: Screen; size: number; onRemove: () => void }) {
  const [open, setOpen] = useState(false);
  return (
    <div className="absolute top-[0.6em] right-[0.6em] max-w-[80%] text-left" style={{ fontSize: size }} onPointerDown={(e) => e.stopPropagation()}>
      <button
        type="button"
        className="ml-auto block rounded-full bg-[#0c0c0cdd] px-[0.9em] py-[0.35em] font-medium text-[#fbbf24]"
        aria-expanded={open}
        onClick={() => setOpen((o) => !o)}
        title="Sample data stands in for what the app could not get here. It is not part of what you send to Brine."
      >
        Sample data
      </button>
      {open && (
        <div className="mt-[0.4em] rounded-[0.8em] bg-[#0c0c0cee] p-[0.9em] text-white">
          <p className="mb-[0.5em] text-white/75">Stands in for what the app could not get here. It is not part of what you send to Brine.</p>
          <ul className="space-y-[0.2em] font-mono text-[0.92em]">
            {(screen.samples ?? []).map((x) => (
              <li key={x} className="break-all">
                {x}
              </li>
            ))}
          </ul>
          <button type="button" className="mt-[0.7em] rounded-[0.6em] border border-white/25 px-[0.8em] py-[0.45em] font-medium hover:bg-white/10" onClick={onRemove}>
            Show without sample data
          </button>
        </div>
      )}
    </div>
  );
}

function FrameMenu({ onAction }: { onAction: (a: FrameAction) => void }) {
  const [open, setOpen] = useState(false);
  return (
    <span className="relative" onPointerDown={(e) => e.stopPropagation()}>
      <button type="button" className="-my-[0.5em] px-[0.5em] py-[0.5em] hover:text-[var(--t1)]" aria-label="Frame menu" aria-expanded={open} onClick={() => setOpen((o) => !o)}>
        •••
      </button>
      {open && (
        <span
          className="absolute top-full right-0 z-10 flex min-w-[9em] flex-col rounded-[0.9em] border border-[var(--line)] bg-[var(--panel)] p-[0.3em] text-[var(--t1)]"
          role="menu"
          onMouseLeave={() => setOpen(false)}
          onKeyDown={(e) => {
            if (e.key === "Escape") setOpen(false);
          }}
        >
          {(
            [
              ["present", "Full screen"],
              ["reload", "Reload"],
              ["tab", "Open in a tab"],
              ["remove", "Remove frame"],
            ] as const
          ).map(([a, l]) => (
            <button
              key={a}
              type="button"
              role="menuitem"
              className="rounded-[0.6em] px-[0.8em] py-[0.55em] text-left hover:bg-[var(--panel-2)]"
              onClick={() => {
                setOpen(false);
                onAction(a);
              }}
            >
              {l}
            </button>
          ))}
        </span>
      )}
    </span>
  );
}

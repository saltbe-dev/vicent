import { useCallback, useEffect, useLayoutEffect, useRef, useState, type PointerEvent as RPointerEvent } from "react";
import type { Frame } from "../lib/api";
import { fit, inside, openArea, visible, zoomAt, zoomIn, type Rect, type View } from "../lib/canvas";

/** The sandbox of a frame: the page runs, but cannot reach the UI around it. */
const SANDBOX = "allow-scripts allow-same-origin allow-forms allow-modals allow-popups allow-downloads";

interface Props {
  frames: Frame[];
  preview?: string;
  ready: boolean;
  frameEls: Map<string, HTMLIFrameElement>;
  selected?: string;
  /** Frames to point out (those that use a component). */
  highlight?: string[];
  onFrameLoad: (id: string) => void;
  onMoveFrame: (id: string, x: number, y: number) => void;
  onFrameMenu: (id: string, action: "remove" | "reload" | "tab") => void;
  fitSignal: number;
  onZoom: (z: number) => void;
  /** Told whenever what the canvas shows moved (a pan, a zoom, a new size). */
  onView?: () => void;
  zoomSignal: { factor: number; n: number };
}

type Drag =
  | { kind: "pan"; sx: number; sy: number; vx: number; vy: number }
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
    if (size.w) setView(fit(p.frames, area()));
  }, [p.frames, size, area]);

  // Fit once the frames and the size are known, and on request.
  useEffect(() => {
    if (!fitted.current && size.w && p.frames.length) {
      fitted.current = true;
      doFit();
    }
  }, [doFit, size.w, p.frames.length]);
  useEffect(() => {
    if (p.fitSignal) doFit();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [p.fitSignal]);
  useEffect(() => {
    if (p.zoomSignal.n) setView((v) => zoomIn(v, p.zoomSignal.factor, area()));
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
    setDrag({ kind: "pan", sx: e.clientX, sy: e.clientY, vx: view.x, vy: view.y });
  };
  const frameDown = (e: RPointerEvent, f: Frame) => {
    if (e.button !== 0) return;
    e.stopPropagation();
    (e.target as Element).setPointerCapture?.(e.pointerId);
    setDrag({ kind: "frame", id: f.id, sx: e.clientX, sy: e.clientY, fx: f.x, fy: f.y, moved: false });
  };
  const move = (e: RPointerEvent) => {
    if (!drag) return;
    const dx = e.clientX - drag.sx;
    const dy = e.clientY - drag.sy;
    if (drag.kind === "pan") setView((v) => ({ ...v, x: drag.vx + dx, y: drag.vy + dy }));
    else {
      if (!drag.moved && Math.abs(dx) + Math.abs(dy) < 4) return;
      drag.moved = true;
      setMoving({ id: drag.id, x: Math.round(drag.fx + dx / view.zoom), y: Math.round(drag.fy + dy / view.zoom) });
    }
  };
  const up = () => {
    if (drag?.kind === "frame" && moving) p.onMoveFrame(moving.id, moving.x, moving.y);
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
          return (
            <div key={f.id} className="absolute" style={{ left: at.x, top: at.y, width: f.width, height: f.height }}>
              <div
                className="absolute bottom-full left-0 flex w-full cursor-grab items-center justify-between gap-2 pb-[0.4em] text-[var(--t2)] select-none"
                style={{ fontSize: label }}
                onPointerDown={(e) => frameDown(e, f)}
                title="Drag to move the frame"
              >
                <span className={`truncate font-medium ${p.selected === f.id ? "text-[var(--blue)]" : ""}`}>{f.name}</span>
                <span className="flex shrink-0 items-center gap-[0.6em] text-[var(--t3)]">
                  {f.width}×{f.height}
                  <FrameMenu onAction={(a) => p.onFrameMenu(f.id, a)} />
                </span>
              </div>
              <div
                className={`h-full w-full overflow-hidden bg-white shadow-[0_8px_40px_rgba(0,0,0,.45)] ${p.selected === f.id || p.highlight?.includes(f.id) ? "outline-2 outline-[var(--blue)]" : "outline-1 outline-[var(--line)]"}`}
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
                  />
                ) : (
                  <div className="grid h-full place-items-center bg-[var(--panel-2)] text-[var(--t3)]" style={{ fontSize: label * 1.2 }}>
                    {p.ready ? "" : "Starting…"}
                  </div>
                )}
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

function FrameMenu({ onAction }: { onAction: (a: "remove" | "reload" | "tab") => void }) {
  const [open, setOpen] = useState(false);
  return (
    <span className="relative" onPointerDown={(e) => e.stopPropagation()}>
      <button type="button" className="px-[0.3em] hover:text-[var(--t1)]" aria-label="Frame menu" onClick={() => setOpen((o) => !o)}>
        •••
      </button>
      {open && (
        <span
          className="absolute top-full right-0 z-10 flex min-w-[9em] flex-col rounded-[0.9em] border border-[var(--line)] bg-[var(--panel)] p-[0.3em] text-[var(--t1)]"
          onMouseLeave={() => setOpen(false)}
        >
          {(
            [
              ["reload", "Reload"],
              ["tab", "Open in a tab"],
              ["remove", "Remove frame"],
            ] as const
          ).map(([a, l]) => (
            <button
              key={a}
              type="button"
              className="rounded-[0.6em] px-[0.8em] py-[0.35em] text-left hover:bg-[var(--panel-2)]"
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

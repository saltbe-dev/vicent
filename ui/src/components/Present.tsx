import { useEffect, useRef, useState } from "react";
import { ChevronLeft, ChevronRight, X } from "lucide-react";
import type { Frame } from "../lib/api";
import { SANDBOX } from "./Canvas";

/** How big a frame is shown in a w×h screen: as large as fits, never cut. */
export function presentScale(f: { width: number; height: number }, w: number, h: number): number {
  if (f.width <= 0 || f.height <= 0 || w <= 0 || h <= 0) return 1;
  return Math.min(w / f.width, h / f.height);
}

/**
 * Asks the browser for the whole screen. Call it in the click or key that
 * opens Present: a browser grants it only there. When it is not given (an
 * old browser, a frame without the right), Present fills the window.
 */
export function fullScreen() {
  void document.documentElement.requestFullscreen?.().catch(() => {});
}

/**
 * A frame alone, filling the screen: to present it or watch it play.
 * ← → go to the other frames; Esc (or leaving full screen) comes back.
 */
export function Present(p: { frames: Frame[]; start: string; preview: string; onClose: () => void }) {
  const box = useRef<HTMLDivElement>(null);
  const close = useRef(p.onClose);
  close.current = p.onClose;
  const [i, setI] = useState(() => Math.max(0, p.frames.findIndex((f) => f.id === p.start)));
  const [size, setSize] = useState({ w: innerWidth, h: innerHeight });
  const [shown, setShown] = useState(true); // the bar on top, hidden while the pointer rests
  const f = p.frames[Math.min(i, p.frames.length - 1)];
  const many = p.frames.length > 1;
  const go = (d: number) => setI((n) => (n + d + p.frames.length) % p.frames.length);

  // Leaving the whole screen (Esc, the browser's own way out) comes back.
  // It is asked for by fullScreen(), in the click or key that opens this:
  // a browser gives it only then.
  useEffect(() => {
    const el = box.current;
    const back = document.activeElement as HTMLElement | null; // focus goes back there after
    el?.focus();
    let full = !!document.fullscreenElement;
    const changed = () => {
      if (document.fullscreenElement) full = true;
      else if (full) close.current();
    };
    document.addEventListener("fullscreenchange", changed);
    return () => {
      document.removeEventListener("fullscreenchange", changed);
      if (document.fullscreenElement) void document.exitFullscreen().catch(() => {});
      back?.focus?.();
    };
  }, []);

  useEffect(() => {
    const on = () => setSize({ w: innerWidth, h: innerHeight });
    addEventListener("resize", on);
    return () => removeEventListener("resize", on);
  }, []);

  // The bar goes away after a moment without the pointer moving.
  useEffect(() => {
    if (!shown) return;
    const t = setTimeout(() => setShown(false), 2500);
    return () => clearTimeout(t);
  }, [shown, i]);

  if (!f) return null;
  const z = presentScale(f, size.w, size.h);
  return (
    <div
      ref={box}
      role="dialog"
      aria-modal="true"
      aria-label={`${f.name}, full screen`}
      tabIndex={-1}
      className="fixed inset-0 z-50 grid place-items-center bg-black outline-none"
      onPointerMove={() => setShown(true)}
      onKeyDown={(e) => {
        if (e.key === "Escape") {
          e.preventDefault();
          p.onClose();
        } else if (many && (e.key === "ArrowRight" || e.key === "ArrowLeft")) {
          e.preventDefault();
          go(e.key === "ArrowRight" ? 1 : -1);
        }
      }}
    >
      <div style={{ width: f.width * z, height: f.height * z }} className="relative overflow-hidden bg-white">
        <iframe
          key={f.id}
          title={f.name}
          src={p.preview + f.path}
          sandbox={SANDBOX}
          width={f.width}
          height={f.height}
          className="absolute top-0 left-0 block origin-top-left border-0"
          style={{ transform: `scale(${z})` }}
        />
      </div>
      <div
        className={`absolute inset-x-0 top-0 flex items-center gap-2 bg-gradient-to-b from-black/70 to-transparent px-4 pt-3 pb-8 text-[13px] text-white motion-safe:transition-opacity motion-safe:duration-300 ${shown ? "opacity-100" : "pointer-events-none opacity-0"}`}
        onFocus={() => setShown(true)}
      >
        <span className="truncate font-medium">{f.name}</span>
        {many && (
          <span className="shrink-0 text-white/60">
            {i + 1} / {p.frames.length}
          </span>
        )}
        <span className="flex-1" />
        {many && (
          <>
            <button type="button" className="btn btn-icon border-white/20 bg-black/40 text-white" onClick={() => go(-1)} aria-label="Previous frame" title="Previous frame (←)">
              <ChevronLeft />
            </button>
            <button type="button" className="btn btn-icon border-white/20 bg-black/40 text-white" onClick={() => go(1)} aria-label="Next frame" title="Next frame (→)">
              <ChevronRight />
            </button>
          </>
        )}
        <button type="button" className="btn btn-icon border-white/20 bg-black/40 text-white" onClick={p.onClose} aria-label="Leave full screen" title="Leave full screen (Esc)">
          <X />
        </button>
      </div>
    </div>
  );
}

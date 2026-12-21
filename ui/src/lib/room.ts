import { useEffect, useLayoutEffect, useState, type RefObject } from "react";

/**
 * The height left for an element from its top to the bottom of the page's
 * scrolling area (the nearest <main>), less `pad`. A panel given this height
 * ends where the screen ends: what is in it scrolls inside, and a field at
 * its bottom is always in view.
 */
export function useRoom(ref: RefObject<HTMLElement | null>, pad: number, on = true): number | undefined {
  const [room, setRoom] = useState<number>();
  useLayoutEffect(() => {
    const el = ref.current;
    if (!el || !on) {
      setRoom(undefined);
      return;
    }
    const area = (el.closest("main") as HTMLElement | null) ?? document.documentElement;
    const measure = () => {
      const top = el.getBoundingClientRect().top - area.getBoundingClientRect().top + area.scrollTop;
      setRoom(Math.max(0, Math.floor(area.clientHeight - top - pad)));
    };
    measure();
    const ro = new ResizeObserver(measure);
    ro.observe(area);
    if (el.parentElement) ro.observe(el.parentElement);
    if (el.previousElementSibling) ro.observe(el.previousElementSibling);
    addEventListener("resize", measure);
    return () => {
      ro.disconnect();
      removeEventListener("resize", measure);
    };
  }, [ref, pad, on]);
  return room;
}

/** Whether a media query holds now. */
export function useMedia(query: string): boolean {
  const [yes, setYes] = useState(() => matchMedia(query).matches);
  useEffect(() => {
    const m = matchMedia(query);
    const on = () => setYes(m.matches);
    on();
    m.addEventListener("change", on);
    return () => m.removeEventListener("change", on);
  }, [query]);
  return yes;
}

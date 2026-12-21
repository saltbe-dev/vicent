import { useEffect, useState } from "react";
import { TriangleAlert } from "lucide-react";
import { api, type Need } from "../lib/api";

/**
 * What Vicent needs and does not have where it runs (Claude, its sign-in,
 * the video tool, a browser): what stops working, and what to do about it.
 * Nothing is shown when nothing is missing.
 */
export function Needs({ only }: { only?: string[] }) {
  const [needs, setNeeds] = useState<Need[]>([]);
  useEffect(() => {
    let live = true;
    const load = () => api.status().then((s) => live && setNeeds(s.needs), () => {});
    load();
    // Signing in happens in another tab of Brine: look again on the way back.
    const on = () => document.visibilityState === "visible" && load();
    document.addEventListener("visibilitychange", on);
    addEventListener("focus", on);
    return () => {
      live = false;
      document.removeEventListener("visibilitychange", on);
      removeEventListener("focus", on);
    };
  }, []);
  const shown = only ? needs.filter((n) => only.includes(n.id)) : needs;
  if (!shown.length) return null;
  return (
    <ul className="mb-6 space-y-2" aria-label="What Vicent needs">
      {shown.map((n) => (
        <li key={n.id} className="card flex items-start gap-3 border-[var(--orange)]/40 px-4 py-3 text-[13px]" role="status">
          <TriangleAlert className="mt-0.5 size-4 shrink-0 text-[var(--orange)]" strokeWidth={1.8} aria-hidden />
          <p>
            {n.what} <strong className="font-semibold">{n.do}</strong>
          </p>
        </li>
      ))}
    </ul>
  );
}

import { useId } from "react";

/**
 * Vicent's mark: the Saltbe family's cube with the near corner cut into a V
 * (docs/brand/facet, drawn by docs/brand/build.mjs). With `words` it is the
 * logotype, as Saltbe writes its products: "saltbe" quiet, the product strong.
 */
export function Logo({ size = 28, words = false, className = "" }: { size?: number; words?: boolean; className?: string }) {
  const tile = useId();
  const line = { stroke: "#1c0a13", strokeWidth: 2.3, strokeLinejoin: "round" as const };
  return (
    <span className={`inline-flex items-center gap-2 ${className}`}>
      <svg width={size} height={size} viewBox="0 0 64 64" aria-hidden="true" className="shrink-0">
        <defs>
          <radialGradient id={tile} cx="35%" cy="28%" r="85%">
            <stop offset="0" stopColor="#3b1530" />
            <stop offset="1" stopColor="#0e0509" />
          </radialGradient>
        </defs>
        <rect width="64" height="64" rx="14.08" fill={`url(#${CSS.escape(tile)})`} />
        <polygon points="32,11.1 50.62,21.85 41.31,27.23 22.69,27.23 13.38,21.85" fill="#ffd9bd" {...line} />
        <polygon points="13.38,21.85 22.69,27.23 32,43.35 32,54.1 13.38,43.35" fill="#fb923c" {...line} />
        <polygon points="50.62,21.85 50.62,43.35 32,54.1 32,43.35 41.31,27.23" fill="#f472b6" {...line} />
        <polygon points="22.69,27.23 41.31,27.23 32,43.35" fill="#fff7f1" {...line} />
      </svg>
      {words ? (
        <span className="text-[15px] leading-none tracking-[-0.01em]">
          <span className="font-medium text-[var(--t2)]">saltbe</span> <span className="font-semibold text-[var(--t1)]">vicent</span>
        </span>
      ) : (
        <span className="sr-only">Vicent</span>
      )}
    </span>
  );
}

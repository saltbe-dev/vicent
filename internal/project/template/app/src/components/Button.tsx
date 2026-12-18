import type { ButtonHTMLAttributes } from "react";

type Props = ButtonHTMLAttributes<HTMLButtonElement> & { variant?: "primary" | "secondary" };

/** The project's button: every frame uses it, so a change here changes every screen. */
export function Button({ variant = "primary", className = "", ...rest }: Props) {
  const look =
    variant === "primary"
      ? "bg-[var(--color-primary)] text-[var(--color-on-primary)]"
      : "bg-[var(--color-surface)] text-[var(--color-text)]";
  return (
    <button
      className={`rounded-[var(--radius-control)] px-4 py-2 font-medium ${look} ${className}`}
      {...rest}
    />
  );
}

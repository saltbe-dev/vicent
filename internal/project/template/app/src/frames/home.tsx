import { Button } from "../components/Button";

export default function Home() {
  return (
    <main className="flex min-h-screen flex-col items-center justify-center gap-6 bg-[var(--color-bg)] p-8">
      <h1 className="text-3xl font-semibold">__NAME__</h1>
      <p className="text-[var(--color-muted)]">Point at anything and ask Vicent to change it.</p>
      <div className="flex gap-3">
        <Button>Get started</Button>
        <Button variant="secondary">Learn more</Button>
      </div>
    </main>
  );
}

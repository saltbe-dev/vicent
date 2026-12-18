import { useCallback, useEffect, useState } from "react";
import { api, type ProjectInfo } from "../lib/api";
import { go } from "../App";

/** The projects, the allowed folders, and making a project. */
export function Projects() {
  const [projects, setProjects] = useState<ProjectInfo[]>([]);
  const [folders, setFolders] = useState<string[]>([]);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [name, setName] = useState("");
  const [parent, setParent] = useState("");
  const [folder, setFolder] = useState("");
  const [existing, setExisting] = useState("");

  const load = useCallback(() => {
    api.projects().then((r) => setProjects(r.projects), (e: Error) => setError(e.message));
    api.folders().then((r) => {
      setFolders(r.folders);
      setParent((p) => p || r.folders[0] || "");
    });
  }, []);
  useEffect(load, [load]);

  const act = async (f: () => Promise<unknown>) => {
    setBusy(true);
    setError("");
    try {
      await f();
      load();
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  };

  const slug = name
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-|-$/g, "");

  return (
    <main className="mx-auto max-w-3xl p-5 sm:p-8">
      <h1 className="mb-1 text-2xl font-semibold">Vicent</h1>
      <p className="mb-6 text-[var(--t2)]">Design by talking and pointing. Every frame is your app, running.</p>
      {error && <p className="mb-4 rounded-lg border border-[var(--danger)]/40 bg-[var(--danger)]/10 p-3 text-sm">{error}</p>}

      <section className="mb-8">
        <h2 className="mb-2 font-semibold">Projects</h2>
        {projects.length === 0 && <p className="text-[var(--t3)]">No projects yet.</p>}
        <ul className="divide-y divide-[var(--line)] overflow-hidden rounded-xl border border-[var(--line)]">
          {projects.map((p) => (
            <li key={p.id}>
              <button
                type="button"
                disabled={!p.allowed}
                className="flex w-full items-center justify-between gap-4 bg-[var(--panel)] px-4 py-3 text-left hover:bg-[var(--panel-2)] disabled:opacity-50"
                onClick={() => go(`/p/${p.id}`)}
              >
                <span className="font-medium">{p.name}</span>
                <span className="truncate text-xs text-[var(--t3)]">{p.allowed ? p.dir : `${p.dir} (folder not allowed)`}</span>
              </button>
            </li>
          ))}
        </ul>
      </section>

      <section className="mb-8 rounded-xl border border-[var(--line)] bg-[var(--panel)] p-4">
        <h2 className="mb-3 font-semibold">New project</h2>
        {folders.length === 0 ? (
          <p className="text-[var(--t3)]">Allow a folder first (below): Vicent only reads and writes in folders you allow.</p>
        ) : (
          <form
            className="grid gap-3 sm:grid-cols-[1fr_1fr_auto]"
            onSubmit={(e) => {
              e.preventDefault();
              if (!slug) return;
              void act(async () => {
                const p = await api.newProject(name.trim(), `${parent}/${slug}`);
                go(`/p/${p.id}`);
              });
            }}
          >
            <input className="input" placeholder="Name (Todo app)" value={name} onChange={(e) => setName(e.target.value)} />
            <select className="input" value={parent} onChange={(e) => setParent(e.target.value)} aria-label="Folder">
              {folders.map((f) => (
                <option key={f} value={f}>
                  {f}
                </option>
              ))}
            </select>
            <button className="btn btn-primary" disabled={busy || !slug}>
              Create
            </button>
            {slug && <p className="text-xs text-[var(--t3)] sm:col-span-3">In {`${parent}/${slug}`}: a React app with one phone frame.</p>}
          </form>
        )}
        <form
          className="mt-4 flex gap-2 border-t border-[var(--line)] pt-4"
          onSubmit={(e) => {
            e.preventDefault();
            void act(async () => {
              const p = await api.importProject(existing.trim());
              go(`/p/${p.id}`);
            });
          }}
        >
          <input className="input" placeholder="Or open an existing web project: /full/path" value={existing} onChange={(e) => setExisting(e.target.value)} />
          <button className="btn" disabled={busy || !existing.trim()}>
            Open
          </button>
        </form>
      </section>

      <section className="rounded-xl border border-[var(--line)] bg-[var(--panel)] p-4">
        <h2 className="mb-1 font-semibold">Allowed folders</h2>
        <p className="mb-3 text-sm text-[var(--t3)]">Vicent and its agent read and write only inside these.</p>
        <ul className="mb-3 space-y-1">
          {folders.map((f) => (
            <li key={f} className="flex items-center justify-between gap-2 text-sm">
              <code className="truncate">{f}</code>
              <button type="button" className="btn" disabled={busy} onClick={() => void act(() => api.removeFolder(f))}>
                Remove
              </button>
            </li>
          ))}
        </ul>
        <form
          className="flex gap-2"
          onSubmit={(e) => {
            e.preventDefault();
            void act(async () => {
              await api.allowFolder(folder.trim());
              setFolder("");
            });
          }}
        >
          <input className="input" placeholder="/home/you/design" value={folder} onChange={(e) => setFolder(e.target.value)} />
          <button className="btn" disabled={busy || !folder.trim()}>
            Allow
          </button>
        </form>
      </section>
    </main>
  );
}

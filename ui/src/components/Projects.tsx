import { useCallback, useEffect, useRef, useState } from "react";
import { Aperture, Clapperboard, FolderLock, Images, FolderOpen, LayoutGrid, Plus, Search, Trash2 } from "lucide-react";
import { api, type ProjectInfo } from "../lib/api";
import { go } from "../App";
import { Photos } from "./Photos";
import { Presets } from "./Presets";
import { Videos } from "./Video";

type Section = "projects" | "presets" | "photos" | "videos" | "folders";

/** The projects, the photo presets, the allowed folders, and making a project. */
export function Projects() {
  const [section, setSection] = useState<Section>("projects");
  const [projects, setProjects] = useState<ProjectInfo[]>([]);
  const [folders, setFolders] = useState<string[]>([]);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [query, setQuery] = useState("");
  const [creating, setCreating] = useState(false);
  const search = useRef<HTMLInputElement>(null);

  const load = useCallback(() => {
    api.projects().then((r) => setProjects(r.projects), (e: Error) => setError(e.message));
    api.folders().then((r) => setFolders(r.folders), (e: Error) => setError(e.message));
  }, []);
  useEffect(load, [load]);

  // ⌘K / Ctrl+K: search the projects.
  useEffect(() => {
    const on = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k") {
        e.preventDefault();
        setSection("projects");
        search.current?.focus();
      }
    };
    window.addEventListener("keydown", on);
    return () => window.removeEventListener("keydown", on);
  }, []);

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

  const q = query.trim().toLowerCase();
  const shown = projects.filter((p) => !q || p.name.toLowerCase().includes(q) || p.dir.toLowerCase().includes(q));
  const mac = /Mac|iPhone|iPad/.test(navigator.platform);

  return (
    <div className="flex h-full flex-col md:flex-row">
      <aside className="flex shrink-0 items-center gap-1 overflow-x-auto whitespace-nowrap border-b border-[var(--line)] px-3 py-2 md:w-60 md:flex-col md:items-stretch md:gap-1 md:border-r md:border-b-0 md:px-4 md:py-5">
        <div className="mr-3 flex items-center gap-2 md:mr-0 md:mb-6 md:px-2">
          <span className="grid size-7 place-items-center rounded-[9px] bg-[image:var(--gradient)] text-[13px] font-bold text-black">V</span>
          <span className="text-[15px] font-semibold">Vicent</span>
        </div>
        <button type="button" className="nav-item" aria-current={section === "projects"} onClick={() => setSection("projects")}>
          <LayoutGrid /> Projects
        </button>
        <button type="button" className="nav-item" aria-current={section === "presets"} onClick={() => setSection("presets")}>
          <Aperture /> Presets
        </button>
        <button type="button" className="nav-item" aria-current={section === "photos"} onClick={() => setSection("photos")}>
          <Images /> Photos
        </button>
        <button type="button" className="nav-item" aria-current={section === "videos"} onClick={() => setSection("videos")}>
          <Clapperboard /> Videos
        </button>
        <button type="button" className="nav-item" aria-current={section === "folders"} onClick={() => setSection("folders")}>
          <FolderLock /> Allowed folders
        </button>
      </aside>

      <main className="min-h-0 flex-1 overflow-y-auto">
        <div className={`mx-auto ${section === "videos" ? "max-w-7xl" : section === "photos" ? "max-w-6xl" : "max-w-5xl"} px-4 py-6 sm:px-8 sm:py-10`}>
          {error && (
            <p className="card mb-6 border-[var(--danger)]/40 px-4 py-3 text-[13px] text-[var(--danger)]" role="alert">
              {error}
            </p>
          )}
          {section === "projects" ? (
            <>
              <header className="mb-8 flex flex-wrap items-center gap-3">
                <div className="mr-auto">
                  <h1 className="text-xl font-semibold">Projects</h1>
                  <p className="mt-1 text-[13px] text-[var(--t2)]">Design by talking and pointing. Every frame is your app, running.</p>
                </div>
                <label className="flex h-[2.125rem] w-full items-center gap-2 rounded-full border border-[var(--line)] bg-[var(--panel)] px-3.5 sm:w-64">
                  <Search className="size-[15px] shrink-0 text-[var(--t3)]" strokeWidth={1.6} />
                  <input
                    ref={search}
                    className="min-w-0 flex-1 bg-transparent text-[13px] outline-none placeholder:text-[var(--t3)]"
                    placeholder="Search projects"
                    value={query}
                    onChange={(e) => setQuery(e.target.value)}
                    onKeyDown={(e) => {
                      if (e.key === "Escape") setQuery("");
                      if (e.key === "Enter" && shown[0]?.allowed) go(`/p/${shown[0].id}`);
                    }}
                  />
                  <kbd className="rounded-md border font-sans border-[var(--line)] px-1.5 text-[11px] text-[var(--t3)]">{mac ? "⌘K" : "Ctrl K"}</kbd>
                </label>
                <button type="button" className="btn btn-primary" onClick={() => setCreating((c) => !c)}>
                  <Plus /> New project
                </button>
              </header>

              {creating && <NewProject folders={folders} busy={busy} act={act} onFolders={() => setSection("folders")} />}

              {projects.length === 0 ? (
                <div className="card grid place-items-center px-6 py-16 text-center">
                  <p className="mb-1 font-semibold">No projects yet</p>
                  <p className="text-[13px] text-[var(--t2)]">Make one: a React app with a phone frame, ready to design.</p>
                </div>
              ) : shown.length === 0 ? (
                <p className="text-[13px] text-[var(--t2)]">No project matches “{query}”.</p>
              ) : (
                <ul className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
                  {shown.map((p) => (
                    <li key={p.id}>
                      <button
                        type="button"
                        disabled={!p.allowed}
                        className="card flex h-full w-full flex-col items-start gap-3 p-5 text-left transition-colors hover:border-[var(--line-2)] hover:bg-[var(--panel-2)] disabled:opacity-60"
                        onClick={() => go(`/p/${p.id}`)}
                      >
                        <span className="grid size-9 place-items-center rounded-xl border border-[var(--line)] bg-[var(--panel-2)]">
                          <FolderOpen className="size-4 text-[var(--t2)]" strokeWidth={1.6} />
                        </span>
                        <span className="text-[14px] font-semibold">{p.name}</span>
                        <span className="w-full truncate font-mono text-[11.5px] text-[var(--t3)]">{p.dir}</span>
                        {p.allowed ? (
                          <span className="chip">Created {new Date(p.created).toLocaleDateString()}</span>
                        ) : (
                          <span className="chip chip-orange">Folder not allowed</span>
                        )}
                      </button>
                    </li>
                  ))}
                </ul>
              )}
            </>
          ) : section === "presets" ? (
            <Presets />
          ) : section === "photos" ? (
            <Photos />
          ) : section === "videos" ? (
            <Videos />
          ) : (
            <Folders folders={folders} busy={busy} act={act} />
          )}
        </div>
      </main>
    </div>
  );
}

function NewProject(p: { folders: string[]; busy: boolean; act: (f: () => Promise<unknown>) => Promise<void>; onFolders: () => void }) {
  const [name, setName] = useState("");
  const [parent, setParent] = useState(p.folders[0] ?? "");
  const [existing, setExisting] = useState("");
  const slug = name
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-|-$/g, "");
  if (p.folders.length === 0)
    return (
      <div className="card mb-8 flex flex-wrap items-center gap-3 p-5">
        <p className="mr-auto text-[13px] text-[var(--t2)]">Allow a folder first: Vicent only reads and writes in folders you allow.</p>
        <button type="button" className="btn" onClick={p.onFolders}>
          <FolderLock /> Allowed folders
        </button>
      </div>
    );
  return (
    <section className="card mb-8 space-y-5 p-5">
      <form
        className="grid gap-3 sm:grid-cols-[1fr_1fr_auto]"
        onSubmit={(e) => {
          e.preventDefault();
          if (!slug) return;
          void p.act(async () => {
            const made = await api.newProject(name.trim(), `${parent || p.folders[0]}/${slug}`);
            go(`/p/${made.id}`);
          });
        }}
      >
        <input autoFocus className="input" placeholder="Name (Todo app)" value={name} onChange={(e) => setName(e.target.value)} />
        <select className="input" value={parent} onChange={(e) => setParent(e.target.value)} aria-label="Folder">
          {p.folders.map((f) => (
            <option key={f} value={f}>
              {f}
            </option>
          ))}
        </select>
        <button className="btn btn-primary justify-center" disabled={p.busy || !slug}>
          Create
        </button>
        {slug && (
          <p className="text-[12px] text-[var(--t3)] sm:col-span-3">
            In <span className="font-mono">{`${parent || p.folders[0]}/${slug}`}</span>: a React app with one phone frame.
          </p>
        )}
      </form>
      <form
        className="flex gap-2 border-t border-[var(--line)] pt-5"
        onSubmit={(e) => {
          e.preventDefault();
          void p.act(async () => {
            const made = await api.importProject(existing.trim());
            go(`/p/${made.id}`);
          });
        }}
      >
        <input className="input" placeholder="Or open an existing web project: /full/path" value={existing} onChange={(e) => setExisting(e.target.value)} />
        <button className="btn" disabled={p.busy || !existing.trim()}>
          Open
        </button>
      </form>
    </section>
  );
}

function Folders(p: { folders: string[]; busy: boolean; act: (f: () => Promise<unknown>) => Promise<void> }) {
  const [folder, setFolder] = useState("");
  return (
    <>
      <header className="mb-8">
        <h1 className="text-xl font-semibold">Allowed folders</h1>
        <p className="mt-1 text-[13px] text-[var(--t2)]">Vicent and its agent read and write only inside these.</p>
      </header>
      <section className="card p-2">
        {p.folders.length === 0 && <p className="px-3 py-4 text-[13px] text-[var(--t2)]">None yet.</p>}
        <ul>
          {p.folders.map((f) => (
            <li key={f} className="flex items-center gap-3 rounded-xl px-3 py-2.5 hover:bg-[var(--panel-2)]">
              <FolderLock className="size-4 shrink-0 text-[var(--t3)]" strokeWidth={1.6} />
              <code className="min-w-0 flex-1 truncate text-[12.5px]">{f}</code>
              <button type="button" className="btn btn-ghost btn-icon" aria-label={`Remove ${f}`} disabled={p.busy} onClick={() => void p.act(() => api.removeFolder(f))}>
                <Trash2 />
              </button>
            </li>
          ))}
        </ul>
        <form
          className="flex gap-2 border-t border-[var(--line)] p-3"
          onSubmit={(e) => {
            e.preventDefault();
            void p.act(async () => {
              await api.allowFolder(folder.trim());
              setFolder("");
            });
          }}
        >
          <input className="input" placeholder="/home/you/design" value={folder} onChange={(e) => setFolder(e.target.value)} />
          <button className="btn" disabled={p.busy || !folder.trim()}>
            <Plus /> Allow
          </button>
        </form>
      </section>
    </>
  );
}

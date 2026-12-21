import { useCallback, useEffect, useId, useRef, useState } from "react";
import { Aperture, Check, Clapperboard, FolderLock, FolderPlus, Images, FolderOpen, LayoutGrid, Plus, Search, Trash2, X } from "lucide-react";
import { api, type ProjectInfo, type SuggestedFolder } from "../lib/api";
import { shortPath } from "../lib/paths";
import { go, type Section } from "../App";
import { embed } from "../lib/embed";
import { Needs } from "./Needs";
import { CardMenu, ItemMenu, Rename } from "./CardMenu";
import { DeleteProject, RecentlyDeleted } from "./Trash";
import { type Trashed } from "../lib/api";
import { Logo } from "./Logo";
import { Photos } from "./Photos";
import { Presets } from "./Presets";
import { Videos } from "./Video";

const NAV: {
  id: Section;
  label: string;
  short: string;
  icon: typeof LayoutGrid;
}[] = [
  { id: "projects", label: "Projects", short: "Projects", icon: LayoutGrid },
  { id: "presets", label: "Presets", short: "Presets", icon: Aperture },
  { id: "photos", label: "Photos", short: "Photos", icon: Images },
  { id: "videos", label: "Videos", short: "Videos", icon: Clapperboard },
  {
    id: "folders",
    label: "Allowed folders",
    short: "Folders",
    icon: FolderLock,
  },
];

/** Runs one thing the person asked for, and keeps its error next to where they asked. */
function useAct(after: () => void) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const run = async (f: () => Promise<unknown>) => {
    setBusy(true);
    setError("");
    try {
      await f();
      after();
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  };
  return { busy, error, run };
}

function Problem({ id, children }: { id?: string; children: string }) {
  if (!children) return null;
  return (
    <p id={id} role="alert" className="text-[12.5px] text-[var(--danger)]">
      {children}
    </p>
  );
}

/** The projects, the photo presets, the allowed folders, and making a project. */
export function Projects(props: { section: Section }) {
  // Inside Brine the folders are Vicent's own, made and allowed already: there is nothing to manage.
  const inBrine = embed().embedded;
  const section: Section = inBrine && props.section === "folders" ? "projects" : props.section;
  const setSection = (s: Section) => go(s === "projects" ? "/" : `/${s}`);
  const nav = inBrine ? NAV.filter((n) => n.id !== "folders") : NAV;
  const [projects, setProjects] = useState<ProjectInfo[]>([]);
  const [folders, setFolders] = useState<string[]>([]);
  const [suggested, setSuggested] = useState<SuggestedFolder[]>([]);
  const [loaded, setLoaded] = useState(false);
  const [error, setError] = useState("");
  const [query, setQuery] = useState("");
  const [creating, setCreating] = useState(false);
  const search = useRef<HTMLInputElement>(null);
  const [renaming, setRenaming] = useState<ProjectInfo | null>(null);
  const [deleting, setDeleting] = useState<ProjectInfo | null>(null);
  /** What was just deleted, for Undo right away. */
  const [gone, setGone] = useState<Trashed | null>(null);
  const [trash, setTrash] = useState(false);

  const load = useCallback(() => {
    Promise.all([api.projects(), api.folders()]).then(
      ([p, f]) => {
        setProjects(p.projects);
        setFolders(f.folders);
        setSuggested(f.suggested ?? []);
        setError("");
        setLoaded(true);
      },
      (e: Error) => {
        setError(`Vicent could not load your projects (${e.message}).`);
        setLoaded(true);
      },
    );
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

  const q = query.trim().toLowerCase();
  const shown = projects.filter((p) => !q || p.name.toLowerCase().includes(q) || p.dir.toLowerCase().includes(q));
  const mac = /Mac|iPhone|iPad/.test(navigator.platform);

  const first = projects.length === 0;

  return (
    <div className={`flex h-full flex-col ${inBrine ? "" : "md:flex-row"}`}>
      {inBrine ? (
        // Inside Brine, which has its own frame and its own tabs: one compact
        // row on top of the content, on a phone too.
        <nav aria-label="Sections" className="flex shrink-0 gap-1 overflow-x-auto border-b border-[var(--line)] px-2 py-1.5 sm:px-4">
          {nav.map((n) => (
            <button key={n.id} type="button" className="nav-item nav-row" aria-current={section === n.id} onClick={() => setSection(n.id)}>
              <n.icon />
              {n.label}
            </button>
          ))}
        </nav>
      ) : (
        <>
          {/* On a phone: the logo on top, the sections in a bar under the thumb. */}
          <header className="flex shrink-0 items-center border-b border-[var(--line)] px-4 py-2.5 md:hidden">
            <Logo words />
          </header>
          <nav
            aria-label="Sections"
            className="order-last grid shrink-0 grid-cols-5 gap-1 border-t border-[var(--line)] bg-[var(--bg)] px-2 pt-1.5 pb-[max(0.375rem,env(safe-area-inset-bottom))] md:order-none md:flex md:w-60 md:flex-col md:items-stretch md:border-t-0 md:border-r md:px-4 md:py-5"
          >
            <div className="mb-6 hidden px-2 md:block">
              <Logo words />
            </div>
            {nav.map((n) => (
              <button key={n.id} type="button" className="nav-item" aria-current={section === n.id} onClick={() => setSection(n.id)}>
                <n.icon />
                <span className="md:hidden">{n.short}</span>
                <span className="hidden md:inline">{n.label}</span>
              </button>
            ))}
          </nav>
        </>
      )}

      <main className="min-h-0 flex-1 overflow-y-auto">
        <div className={`mx-auto ${section === "videos" ? "max-w-7xl" : section === "photos" ? "max-w-6xl" : "max-w-5xl"} px-4 py-6 sm:px-8 sm:py-10`}>
          {inBrine && <Needs />}
          {error && (
            <div className="card mb-6 flex flex-wrap items-center gap-3 border-[var(--danger)]/40 px-4 py-3 text-[13px]" role="alert">
              <p className="mr-auto text-[var(--danger)]">{error}</p>
              <button type="button" className="btn" onClick={load}>
                Try again
              </button>
            </div>
          )}
          {gone && (
            <div className="card mx-auto mb-4 flex max-w-5xl items-center gap-3 px-4 py-2 text-[13px]" role="status">
              <span className="min-w-0 flex-1">“{gone.name}” was deleted. It waits in Recently deleted for 30 days.</span>
              <button
                type="button"
                className="btn"
                onClick={() =>
                  api.restore(gone.id).then(
                    () => {
                      setGone(null);
                      load();
                    },
                    (e: Error) => setError(e.message),
                  )
                }
              >
                Undo
              </button>
              <button type="button" className="btn btn-ghost btn-icon" aria-label="Dismiss" onClick={() => setGone(null)}>
                <X />
              </button>
            </div>
          )}
          {renaming && <Rename name={renaming.name} what="project" onClose={() => setRenaming(null)} onSave={(n) => api.renameProject(renaming.id, n).then(load)} />}
          {deleting && (
            <DeleteProject
              p={deleting}
              onClose={() => setDeleting(null)}
              onDone={(t) => {
                setDeleting(null);
                setGone(t);
                load();
              }}
            />
          )}
          {trash && <RecentlyDeleted onClose={() => setTrash(false)} onChange={load} />}
          {section === "projects" ? (
            !loaded ? (
              <p className="text-[13px] text-[var(--t2)]" role="status">
                Loading your projects…
              </p>
            ) : first && !error && inBrine ? (
              <div className="mx-auto max-w-xl">
                <header className="mb-6">
                  <h1 className="text-2xl font-semibold tracking-[-0.01em]">Welcome to Vicent</h1>
                  <p className="mt-1.5 text-[14px] text-[var(--t2)]">Design an app by talking and pointing. Name your first project and you are in.</p>
                </header>
                <div className="card p-5">
                  <NameProject load={load} />
                </div>
                <button type="button" className="btn btn-ghost mt-6 text-[var(--t2)]" onClick={() => setTrash(true)}>
                  <Trash2 /> Recently deleted
                </button>
              </div>
            ) : first && !error ? (
              <>
                <Welcome folders={folders} suggested={suggested} load={load} />
                <div className="mx-auto max-w-xl">
                  <button type="button" className="btn btn-ghost mt-6 text-[var(--t2)]" onClick={() => setTrash(true)}>
                    <Trash2 /> Recently deleted
                  </button>
                </div>
              </>
            ) : (
              <>
                <header className="mb-8 flex flex-wrap items-center gap-3">
                  <div className="mr-auto">
                    <h1 className="text-xl font-semibold">Projects</h1>
                    <p className="mt-1 text-[13px] text-[var(--t2)]">Design by talking and pointing. Every frame is your app, running.</p>
                  </div>
                  <label className="field flex w-full items-center gap-2 rounded-full border border-[var(--line)] bg-[var(--panel)] px-3.5 focus-within:border-[var(--blue)] sm:w-64">
                    <Search className="size-[15px] shrink-0 text-[var(--t3)]" strokeWidth={1.6} />
                    <input
                      ref={search}
                      className="quiet min-w-0 flex-1 self-stretch bg-transparent outline-none placeholder:text-[var(--t3)]"
                      placeholder="Search projects"
                      aria-label="Search projects"
                      value={query}
                      onChange={(e) => setQuery(e.target.value)}
                      onKeyDown={(e) => {
                        if (e.key === "Escape") setQuery("");
                        if (e.key === "Enter" && shown[0]?.allowed) go(`/p/${shown[0].id}`);
                      }}
                    />
                    <kbd className="hidden rounded-md border border-[var(--line)] px-1.5 font-sans text-[11px] text-[var(--t3)] sm:block">{mac ? "⌘K" : "Ctrl K"}</kbd>
                  </label>
                  <button type="button" className="btn btn-primary" aria-expanded={creating} onClick={() => setCreating(true)}>
                    <Plus /> New project
                  </button>
                </header>

                {creating && (
                  <section className="card mb-8 p-5" aria-label="New project">
                    <div className="mb-4 flex items-center">
                      <h2 className="mr-auto text-[14px] font-semibold">New project</h2>
                      <button type="button" className="btn btn-ghost btn-icon -my-1 -mr-2" aria-label="Close" onClick={() => setCreating(false)}>
                        <X />
                      </button>
                    </div>
                    {inBrine ? (
                      <NameProject load={load} onClose={() => setCreating(false)} />
                    ) : (
                      <NewProject folders={folders} load={load} onFolders={() => setSection("folders")} onClose={() => setCreating(false)} />
                    )}
                  </section>
                )}

                {shown.length === 0 ? (
                  <p className="text-[13px] text-[var(--t2)]" role="status">
                    No project matches “{query}”.
                  </p>
                ) : (
                  <ul className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3">
                    {shown.map((p) => (
                      <li key={p.id} className="relative">
                        <CardMenu
                          name={p.name}
                          className="absolute top-3 right-3 z-10"
                          items={[
                            { label: "Rename", onSelect: () => setRenaming(p) },
                            {
                              label: inBrine || p.from ? "Delete" : "Remove or delete",
                              danger: true,
                              onSelect: () => setDeleting(p),
                            },
                          ]}
                        />
                        <button
                          type="button"
                          disabled={!p.allowed}
                          title={p.allowed ? undefined : "Its folder is no longer allowed. Allow it again in Allowed folders."}
                          className="card flex h-full w-full flex-col items-start gap-3 p-5 pr-14 text-left transition-colors hover:border-[var(--line-2)] hover:bg-[var(--panel-2)] disabled:opacity-60"
                          onClick={() => go(`/p/${p.id}`)}
                        >
                          <span className="grid size-9 place-items-center rounded-xl border border-[var(--line)] bg-[var(--panel-2)]">
                            <FolderOpen className="size-4 text-[var(--t2)]" strokeWidth={1.6} />
                          </span>
                          <span className="w-full text-[14px] font-semibold [overflow-wrap:anywhere]">{p.name}</span>
                          {/* Inside Brine the folder is Vicent's own: its path says nothing to the person. */}
                          {!inBrine && (
                            <span className="w-full truncate font-mono text-[11.5px] text-[var(--t3)]" title={p.dir}>
                              {shortPath(p.dir)}
                            </span>
                          )}
                          {p.from ? (
                            <span className="chip chip-blue max-w-full" title={`A copy of the app in your Brine session ${p.from}`}>
                              <span className="truncate">From {p.from}</span>
                            </span>
                          ) : p.allowed ? (
                            <span className="chip">Created {new Date(p.created).toLocaleDateString()}</span>
                          ) : (
                            <span className="chip chip-orange">Folder not allowed</span>
                          )}
                        </button>
                      </li>
                    ))}
                  </ul>
                )}
                <button type="button" className="btn btn-ghost mt-6 text-[var(--t2)]" onClick={() => setTrash(true)}>
                  <Trash2 /> Recently deleted
                </button>
              </>
            )
          ) : section === "presets" ? (
            <Presets />
          ) : section === "photos" ? (
            <Photos />
          ) : section === "videos" ? (
            <Videos />
          ) : (
            <Folders folders={folders} suggested={suggested} load={load} />
          )}
        </div>
      </main>
    </div>
  );
}

/** Making a project inside Brine: a name is all it takes. Vicent keeps it in its own folder. */
function NameProject(p: { load: () => void; onClose?: () => void }) {
  const [name, setName] = useState("");
  const make = useAct(p.load);
  const ids = { name: useId(), made: useId() };
  return (
    <form
      className="grid grid-cols-1 gap-3 sm:grid-cols-[minmax(0,1fr)_auto] sm:items-end"
      onKeyDown={(e) => {
        if (e.key === "Escape" && p.onClose) p.onClose();
      }}
      onSubmit={(e) => {
        e.preventDefault();
        if (!name.trim()) return;
        void make.run(async () => {
          const made = await api.newProject(name.trim());
          go(`/p/${made.id}`);
        });
      }}
    >
      <div>
        <label htmlFor={ids.name} className="mb-1.5 block text-[12.5px] text-[var(--t2)]">
          What are you making?
        </label>
        <input
          id={ids.name}
          autoFocus
          className="input"
          placeholder="Todo app"
          maxLength={80}
          aria-invalid={!!make.error}
          aria-describedby={make.error ? ids.made : undefined}
          value={name}
          onChange={(e) => setName(e.target.value)}
        />
      </div>
      <button className="btn btn-primary justify-center" disabled={make.busy || !name.trim()}>
        {make.busy ? "Creating…" : "Create project"}
      </button>
      <div className="space-y-1 sm:col-span-2">
        <Problem id={ids.made}>{make.error}</Problem>
        <p className="text-[12px] text-[var(--t3)]">Vicent makes a React app with one phone frame. You change it by asking.</p>
      </div>
    </form>
  );
}

/** The first open: two steps, each with one clear thing to do. */
function Welcome(p: { folders: string[]; suggested: SuggestedFolder[]; load: () => void }) {
  const has = p.folders.length > 0;
  return (
    <div className="mx-auto max-w-xl">
      <header className="mb-8">
        <h1 className="text-2xl font-semibold tracking-[-0.01em]">Welcome to Vicent</h1>
        <p className="mt-1.5 text-[14px] text-[var(--t2)]">Design an app by talking and pointing. Two steps and you are in.</p>
      </header>
      <ol className="space-y-3">
        <li className="card p-5" aria-current={has ? undefined : "step"}>
          <Step n={1} done={has} title="Choose where your work lives" />
          {has ? (
            <p className="mt-2 pl-9 font-mono text-[12px] break-all text-[var(--t2)]">{p.folders.join(", ")}</p>
          ) : (
            <div className="mt-2 space-y-4 pl-0 sm:pl-9">
              <p className="text-[13px] text-[var(--t2)]">Vicent and its agent read and write only inside the folders you allow. Nothing else on your computer is touched.</p>
              <AllowFolder suggested={p.suggested} load={p.load} first />
            </div>
          )}
        </li>
        <li className={`card p-5 ${has ? "" : "opacity-80"}`} aria-current={has ? "step" : undefined}>
          <Step n={2} done={false} title="Create your first project" />
          {has ? (
            <div className="mt-3 sm:pl-9">
              <NewProject folders={p.folders} load={p.load} first />
            </div>
          ) : (
            <p className="mt-1 pl-9 text-[13px] text-[var(--t2)]">A React app with a phone frame, ready for your first request.</p>
          )}
        </li>
      </ol>
    </div>
  );
}

function Step({ n, done, title }: { n: number; done: boolean; title: string }) {
  return (
    <h2 className="flex items-center gap-3 text-[15px] font-semibold">
      <span className={`grid size-6 shrink-0 place-items-center rounded-full text-[12px] ${done ? "bg-[var(--green)] text-black" : "border border-[var(--line-2)] text-[var(--t2)]"}`}>
        {done ? <Check className="size-3.5" strokeWidth={2.5} aria-label="Done" /> : n}
      </span>
      {title}
    </h2>
  );
}

/** Allowing a folder: one click for Vicent's own or a usual one, or a path typed in. */
function AllowFolder(p: { suggested: SuggestedFolder[]; load: () => void; first?: boolean }) {
  const [folder, setFolder] = useState("");
  const { busy, error, run } = useAct(p.load);
  const problem = useId();
  const own = p.suggested.find((s) => !s.exists);
  const usual = p.suggested.filter((s) => s.exists);
  return (
    <div className="space-y-3">
      {own && (
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1.5">
          <button type="button" className={`btn ${p.first ? "btn-primary" : ""}`} disabled={busy} onClick={() => void run(() => api.allowFolder(own.path, true))}>
            <FolderPlus /> Make a Vicent folder
          </button>
          <span className="font-mono text-[11.5px] break-all text-[var(--t3)]">{own.path}</span>
        </div>
      )}
      {usual.length > 0 && (
        <div className="flex flex-wrap items-center gap-2">
          <span className="text-[12.5px] text-[var(--t2)]">{own ? "Or use" : "Use"} one you have:</span>
          {usual.map((s) => (
            <button key={s.path} type="button" className="btn" title={s.path} disabled={busy} onClick={() => void run(() => api.allowFolder(s.path))}>
              {s.name}
            </button>
          ))}
        </div>
      )}
      <form
        className="flex gap-2"
        onSubmit={(e) => {
          e.preventDefault();
          void run(async () => {
            await api.allowFolder(folder.trim());
            setFolder("");
          });
        }}
      >
        <input
          className="input"
          placeholder={p.suggested.length ? "Or type a full path" : "A folder's full path, like /home/you/design"}
          aria-label="A folder's full path"
          aria-invalid={!!error}
          aria-describedby={error ? problem : undefined}
          autoCapitalize="none"
          autoCorrect="off"
          spellCheck={false}
          value={folder}
          onChange={(e) => setFolder(e.target.value)}
        />
        <button className="btn" disabled={busy || !folder.trim()}>
          <Plus /> Allow
        </button>
      </form>
      <Problem id={problem}>{error}</Problem>
    </div>
  );
}

function NewProject(p: { folders: string[]; load: () => void; onFolders?: () => void; onClose?: () => void; first?: boolean }) {
  const [name, setName] = useState("");
  const [parent, setParent] = useState(p.folders[0] ?? "");
  const [existing, setExisting] = useState("");
  const [opening, setOpening] = useState(false);
  const make = useAct(p.load);
  const open = useAct(p.load);
  const ids = {
    name: useId(),
    folder: useId(),
    existing: useId(),
    made: useId(),
    opened: useId(),
  };
  const slug = name
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-|-$/g, "");
  const into = p.folders.includes(parent) ? parent : (p.folders[0] ?? "");
  if (p.folders.length === 0)
    return (
      <div className="flex flex-wrap items-center gap-3">
        <p className="mr-auto text-[13px] text-[var(--t2)]">Allow a folder first: Vicent only reads and writes in folders you allow.</p>
        <button type="button" className="btn" onClick={p.onFolders}>
          <FolderLock /> Allowed folders
        </button>
      </div>
    );
  return (
    <div
      className="space-y-4"
      onKeyDown={(e) => {
        if (e.key === "Escape" && p.onClose) p.onClose();
      }}
    >
      <form
        className="grid grid-cols-1 gap-3 sm:grid-cols-[minmax(0,1fr)_auto] sm:items-end"
        onSubmit={(e) => {
          e.preventDefault();
          if (!slug) return;
          void make.run(async () => {
            const made = await api.newProject(name.trim(), `${into}/${slug}`);
            go(`/p/${made.id}`);
          });
        }}
      >
        <div className={`grid gap-3 ${p.folders.length > 1 ? "sm:grid-cols-2" : ""}`}>
          <div>
            <label htmlFor={ids.name} className="mb-1.5 block text-[12.5px] text-[var(--t2)]">
              What are you making?
            </label>
            <input
              id={ids.name}
              autoFocus
              className="input"
              placeholder="Todo app"
              aria-invalid={!!make.error}
              aria-describedby={make.error ? ids.made : undefined}
              value={name}
              onChange={(e) => setName(e.target.value)}
            />
          </div>
          {p.folders.length > 1 && (
            <div>
              <label htmlFor={ids.folder} className="mb-1.5 block text-[12.5px] text-[var(--t2)]">
                In which folder?
              </label>
              <select id={ids.folder} className="input" value={into} onChange={(e) => setParent(e.target.value)}>
                {p.folders.map((f) => (
                  <option key={f} value={f}>
                    {f}
                  </option>
                ))}
              </select>
            </div>
          )}
        </div>
        <button className="btn btn-primary justify-center" disabled={make.busy || !slug}>
          {make.busy ? "Creating…" : "Create project"}
        </button>
        <div className="space-y-1 sm:col-span-2">
          <Problem id={ids.made}>{make.error}</Problem>
          <p className="text-[12px] text-[var(--t3)]">
            {slug ? (
              <>
                A React app with one phone frame, in <span className="font-mono break-all">{`${into}/${slug}`}</span>
              </>
            ) : (
              "Vicent makes a React app with one phone frame. You change it by asking."
            )}
          </p>
        </div>
      </form>
      {opening ? (
        <form
          className="space-y-2 border-t border-[var(--line)] pt-4"
          onSubmit={(e) => {
            e.preventDefault();
            void open.run(async () => {
              const made = await api.importProject(existing.trim());
              go(`/p/${made.id}`);
            });
          }}
        >
          <label htmlFor={ids.existing} className="block text-[12.5px] text-[var(--t2)]">
            The project's folder (inside an allowed folder)
          </label>
          <div className="flex gap-2">
            <input
              id={ids.existing}
              autoFocus
              className="input"
              placeholder={`${into}/my-app`}
              aria-invalid={!!open.error}
              aria-describedby={open.error ? ids.opened : undefined}
              autoCapitalize="none"
              autoCorrect="off"
              spellCheck={false}
              value={existing}
              onChange={(e) => setExisting(e.target.value)}
            />
            <button className="btn" disabled={open.busy || !existing.trim()}>
              {open.busy ? "Opening…" : "Open"}
            </button>
          </div>
          <Problem id={ids.opened}>{open.error}</Problem>
        </form>
      ) : (
        <button type="button" className="link text-[12.5px]" onClick={() => setOpening(true)}>
          I already have a web project
        </button>
      )}
    </div>
  );
}

function Folders(p: { folders: string[]; suggested: SuggestedFolder[]; load: () => void }) {
  const remove = useAct(p.load);
  return (
    <>
      <header className="mb-8">
        <h1 className="text-xl font-semibold">Allowed folders</h1>
        <p className="mt-1 text-[13px] text-[var(--t2)]">Vicent and its agent read and write only inside these. Nothing else on your computer is touched.</p>
      </header>
      <section className="card p-2">
        {p.folders.length === 0 ? (
          <p className="px-3 py-4 text-[13px] text-[var(--t2)]">No folder is allowed yet, so Vicent cannot open or make anything. Allow one below.</p>
        ) : (
          <ul>
            {p.folders.map((f) => (
              <li key={f} className="flex items-center gap-3 rounded-xl py-1.5 pr-1.5 pl-3 hover:bg-[var(--panel-2)]">
                <FolderLock className="size-4 shrink-0 text-[var(--t3)]" strokeWidth={1.6} />
                <code className="min-w-0 flex-1 truncate text-[12.5px]">{f}</code>
                <ItemMenu name={f} what="folder" remove="Stop allowing (the folder and its files stay)" onRemove={() => void remove.run(() => api.removeFolder(f))} />
              </li>
            ))}
          </ul>
        )}
        <div className="px-3">
          <Problem>{remove.error}</Problem>
        </div>
        <div className="border-t border-[var(--line)] p-3">
          <AllowFolder suggested={p.suggested} load={p.load} />
        </div>
      </section>
    </>
  );
}

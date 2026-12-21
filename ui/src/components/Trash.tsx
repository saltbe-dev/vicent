import { useEffect, useId, useState } from "react";
import { api, type ProjectInfo, type Trashed } from "../lib/api";
import { ask } from "../lib/ask";
import { embed } from "../lib/embed";
import { sizeText } from "../lib/upload";
import { Modal } from "./Modal";

/**
 * Deleting a project, in words that say what stays. Inside Brine its files
 * live only in Vicent, so they go (to Recently deleted); alone, the person
 * chooses whether its folder goes too.
 */
export function DeleteProject({ p, onDone, onClose }: { p: ProjectInfo; onDone: (t: Trashed) => void; onClose: () => void }) {
  const inBrine = embed().embedded;
  const [unsent, setUnsent] = useState<number | null>(p.from ? null : 0);
  const [files, setFiles] = useState(false);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  const box = useId();
  useEffect(() => {
    if (p.from)
      api.project(p.id).then(
        (v) => setUnsent(v.brine?.unsent.files ?? 0),
        () => setUnsent(0),
      );
  }, [p]);
  const go = () => {
    setBusy(true);
    api.deleteProject(p.id, inBrine || files).then(onDone, (e: Error) => {
      setErr(e.message);
      setBusy(false);
    });
  };
  return (
    <Modal title={`Delete “${p.name}”?`} onClose={onClose} busy={busy}>
      <div className="space-y-3 text-[13px] text-[var(--t2)]">
        {p.from && <p>Nothing in Brine is touched ({p.from} keeps its code): this deletes only Vicent's copy.</p>}
        {!!unsent && (
          <p className="text-[var(--orange)]" role="alert">
            {unsent} changed {unsent === 1 ? "file was" : "files were"} not sent to Brine. {unsent === 1 ? "It goes" : "They go"} with the copy.
          </p>
        )}
        {inBrine ? (
          <p>Its dev server and the agent stop. It waits in Recently deleted for 30 days, where you can bring it back; then its files are deleted.</p>
        ) : (
          <>
            <p>It leaves the list, and you can bring it back from Recently deleted for 30 days. Its folder stays where it is unless you choose otherwise.</p>
            <label htmlFor={box} className="flex min-h-11 items-center gap-2 text-[var(--t1)]">
              <input id={box} type="checkbox" className="size-4" checked={files} onChange={(e) => setFiles(e.target.checked)} />
              Delete its files too (they wait in Recently deleted for 30 days)
            </label>
          </>
        )}
        {err && (
          <p className="text-[var(--danger)]" role="alert">
            {err}
          </p>
        )}
        <div className="flex justify-end gap-2 pt-1">
          <button type="button" className="btn" onClick={onClose} disabled={busy}>
            Cancel
          </button>
          <button type="button" className="btn btn-danger" onClick={go} disabled={busy || unsent === null}>
            {inBrine || files ? "Delete" : "Remove from list"}
          </button>
        </div>
      </div>
    </Modal>
  );
}

/** Recently deleted: bring back, or delete for good (asked first). */
export function RecentlyDeleted({ onClose, onChange }: { onClose: () => void; onChange: () => void }) {
  const [list, setList] = useState<Trashed[] | null>(null);
  const [err, setErr] = useState("");
  const load = () =>
    api.trash().then(
      (t) => setList(t.trash),
      (e: Error) => setErr(e.message),
    );
  useEffect(() => {
    void load();
  }, []);
  const act = (f: () => Promise<unknown>) =>
    f().then(
      () => {
        onChange();
        return load();
      },
      (e: Error) => setErr(e.message),
    );
  return (
    <Modal title="Recently deleted" onClose={onClose}>
      <div className="space-y-3 text-[13px]">
        <p className="text-[var(--t2)]">Deleted projects wait here for 30 days, then their files are deleted.</p>
        {list === null ? (
          <p className="text-[var(--t2)]" role="status">
            Loading what was deleted…
          </p>
        ) : list.length === 0 ? (
          <p className="text-[var(--t2)]" role="status">
            Nothing was deleted lately.
          </p>
        ) : (
          <ul className="space-y-2">
            {list.map((t) => (
              <li key={t.id} className="flex flex-wrap items-center gap-x-3 gap-y-2 rounded-xl border border-[var(--line)] p-3">
                <span className="min-w-0 flex-1 basis-full sm:basis-auto">
                  <span className="block font-semibold [overflow-wrap:anywhere]">{t.name}</span>
                  <span className="text-[12px] text-[var(--t2)]">
                    {t.files ? sizeText(t.size) : "Its files stayed in their folder"} · until {new Date(t.until).toLocaleDateString()}
                    {t.session ? ` · from ${t.session}` : ""}
                  </span>
                </span>
                <button type="button" className="btn" onClick={() => void act(() => api.restore(t.id))}>
                  Bring back
                </button>
                <button
                  type="button"
                  className="btn btn-ghost text-[var(--danger)]"
                  onClick={() =>
                    void ask({
                      title: `Delete “${t.name}” for good?`,
                      body: t.files ? `Its files (${sizeText(t.size)}) are deleted and cannot be brought back.` : "It leaves Recently deleted. Its folder stays where it is.",
                      confirm: "Delete for good",
                      danger: true,
                    }).then((yes) => {
                      if (yes) void act(() => api.deleteForGood(t.id));
                    })
                  }
                >
                  Delete for good
                </button>
              </li>
            ))}
          </ul>
        )}
        {err && (
          <p className="text-[var(--danger)]" role="alert">
            {err}
          </p>
        )}
      </div>
    </Modal>
  );
}

import { Download } from "lucide-react";
import { useState } from "react";
import type { Frame } from "../lib/api";
import { exportURL } from "../lib/export";
import { gridOrder, posts } from "../lib/feed";
import { Modal } from "./Modal";

/**
 * The posts as the profile shows them: three columns, the last post first,
 * each cut to 3:4 in the middle as Instagram's grid does. And every post
 * as PNG in one go, numbered in posting order.
 */
export function Feed({ project, frames, onClose }: { project: string; frames: Frame[]; onClose: () => void }) {
  const list = posts(frames);
  const grid = gridOrder(list);
  return (
    <Modal title="Feed" onClose={onClose}>
      {list.length === 0 ? (
        <p className="text-[13px] text-[var(--t2)]">No posts yet. Add a frame of an Instagram size (Post 4:5, Post 1:1 or Story 9:16) and it shows here as on your profile.</p>
      ) : (
        <>
          <p className="mb-3 text-[13px] text-[var(--t2)]">As your profile shows them: the last post first, each cut to 3:4 in the grid. The posts themselves keep their full size.</p>
          <ul className="grid grid-cols-3 gap-0.5 overflow-hidden rounded-lg bg-[var(--line)]" aria-label="Posts, the last first">
            {grid.map((f) => (
              <li key={f.id} className="relative aspect-[3/4] bg-[var(--panel-2)]">
                <Thumb project={project} frame={f} />
              </li>
            ))}
          </ul>
          <a className="btn btn-primary mt-4 w-full justify-center" href={exportURL(project, "png", list.map((f) => f.id))} download>
            <Download /> Export {list.length === 1 ? "the post" : `all ${list.length} posts`} as PNG
          </a>
          <p className="mt-2 text-[12px] text-[var(--t3)]">{list.length > 1 ? "A zip, the files numbered in posting order." : "One PNG at full size."}</p>
        </>
      )}
    </Modal>
  );
}

function Thumb({ project, frame }: { project: string; frame: Frame }) {
  const [state, setState] = useState<"loading" | "ok" | "error">("loading");
  return (
    <>
      {state !== "ok" && <span className="absolute inset-0 grid place-items-center p-2 text-center text-[11px] text-[var(--t3)]">{state === "loading" ? `Making ${frame.name}…` : `${frame.name} could not be shown`}</span>}
      <img
        src={exportURL(project, "png", [frame.id])}
        alt={frame.name}
        loading="lazy"
        className={`absolute inset-0 size-full object-cover ${state === "ok" ? "" : "opacity-0"}`}
        onLoad={() => setState("ok")}
        onError={() => setState("error")}
      />
    </>
  );
}

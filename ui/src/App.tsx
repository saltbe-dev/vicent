import { useEffect, useState } from "react";
import { api, ApiError } from "./lib/api";
import { Projects } from "./components/Projects";
import { ProjectView } from "./components/ProjectView";
import { Dialogs } from "./components/Dialogs";

/** The page shown for the address: the projects, or one project. */
function route(): { project?: string } {
  const m = /^\/p\/([0-9a-f]{12})\/?$/.exec(location.pathname);
  return m ? { project: m[1] } : {};
}

export function go(path: string) {
  history.pushState(null, "", path);
  dispatchEvent(new PopStateEvent("popstate"));
}

export function App() {
  const [auth, setAuth] = useState<"checking" | "ok" | "no">("checking");
  const [error, setError] = useState("");
  const [r, setR] = useState(route);

  useEffect(() => {
    const on = () => setR(route());
    addEventListener("popstate", on);
    return () => removeEventListener("popstate", on);
  }, []);

  useEffect(() => {
    // The sign-in link: /auth#t=TOKEN. The token leaves the address at once.
    if (location.pathname === "/auth") {
      const t = new URLSearchParams(location.hash.slice(1)).get("t") ?? "";
      history.replaceState(null, "", "/");
      api
        .signIn(t)
        .then(() => setAuth("ok"))
        .catch((e: Error) => {
          setError(e.message);
          setAuth("no");
        });
      return;
    }
    api
      .me()
      .then(() => setAuth("ok"))
      .catch((e) => setAuth(e instanceof ApiError && e.status === 401 ? "no" : "ok"));
  }, []);

  if (auth === "checking") return null;
  if (auth === "no")
    return (
      <main className="grid h-full place-items-center p-6 text-center">
        <div className="max-w-md">
          <span className="mx-auto mb-4 grid size-10 place-items-center rounded-xl bg-[image:var(--gradient)] text-[16px] font-bold text-black">V</span>
          <h1 className="mb-2 text-xl font-semibold">Vicent</h1>
          <p className="text-[var(--t2)]">
            {error || "Not signed in."} Run <code className="text-[var(--t1)]">vicent ui --open</code> on this computer, or open
            the desktop app.
          </p>
        </div>
      </main>
    );
  return (
    <>
      {r.project ? <ProjectView id={r.project} /> : <Projects />}
      <Dialogs />
    </>
  );
}

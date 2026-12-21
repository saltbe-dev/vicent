import { useEffect, useState } from "react";
import { api, ApiError } from "./lib/api";
import { fromBrine, setEmbed, tellBrine } from "./lib/embed";
import { Projects } from "./components/Projects";
import { ProjectView } from "./components/ProjectView";
import { Logo } from "./components/Logo";
import { Dialogs } from "./components/Dialogs";

export type Section = "projects" | "presets" | "photos" | "videos" | "folders";

/** The page shown for the address: a section of the home page, or one project. */
export function route(path = location.pathname): { project?: string; section: Section } {
  const m = /^\/p\/([0-9a-f]{12})\/?$/.exec(path);
  if (m) return { project: m[1], section: "projects" };
  const s = /^\/(presets|photos|videos|folders)\/?$/.exec(path);
  return { section: (s?.[1] as Section) ?? "projects" };
}

/** Goes to a page. Inside Brine, Brine's page is told, so its own address follows. */
export function go(path: string, told = false) {
  if (path !== location.pathname) history.pushState(null, "", path);
  dispatchEvent(new PopStateEvent("popstate"));
  if (!told) tellBrine({ vicent: "route", path });
}

export function App() {
  const [auth, setAuth] = useState<"checking" | "ok" | "no">("checking");
  const [error, setError] = useState("");
  const [r, setR] = useState(route);

  useEffect(() => {
    const on = (e: PopStateEvent) => {
      setR(route());
      // The browser's own back and forward: Brine's address follows too.
      if (e.isTrusted) tellBrine({ vicent: "route", path: location.pathname });
    };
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
      .then((me) => {
        setEmbed({ embedded: !!me.embedded, parent: me.parent, preview: me.preview });
        setAuth("ok");
        tellBrine({ vicent: "ready" });
      })
      .catch((e) => setAuth(e instanceof ApiError && e.status === 401 ? "no" : "ok"));
  }, []);

  // Inside Brine: its page may ask for a page of Vicent (its own back and
  // forward, a link). Only its window, at its origin, is listened to.
  useEffect(() => {
    const on = (e: MessageEvent) => {
      const path = fromBrine(e);
      if (path) go(path, true);
    };
    addEventListener("message", on);
    return () => removeEventListener("message", on);
  }, []);

  if (auth === "checking") return null;
  if (auth === "no")
    return (
      <main className="grid h-full place-items-center p-6 text-center">
        <div className="max-w-md">
          <Logo size={48} className="mb-4" />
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
      {r.project ? <ProjectView id={r.project} /> : <Projects section={r.section} />}
      <Dialogs />
    </>
  );
}

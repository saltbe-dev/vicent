import { StrictMode, type ComponentType } from "react";
import { createRoot, type Root } from "react-dom/client";
import "./index.css";

// Each file in src/frames is a frame: /frames/<file name> shows it.
const pages = import.meta.glob<{ default: ComponentType }>("./frames/*.tsx", { eager: true });
const frames = Object.fromEntries(
  Object.entries(pages).map(([file, mod]) => [file.replace(/^\.\/frames\/|\.tsx$/g, ""), mod.default]),
);

function App() {
  const id = /^\/frames\/([a-z0-9-]+)\/?$/.exec(location.pathname)?.[1];
  const Page = id ? frames[id] : undefined;
  if (Page) return <Page />;
  return (
    <main className="p-8">
      <h1 className="mb-4 text-xl font-semibold">Frames</h1>
      <ul className="list-disc pl-6">
        {Object.keys(frames).map((f) => (
          <li key={f}>
            <a className="underline" href={`/frames/${f}`}>
              {f}
            </a>
          </li>
        ))}
      </ul>
    </main>
  );
}

// One root, also when a new frame file makes this module update.
const el = document.getElementById("root") as HTMLElement & { vicentRoot?: Root };
el.vicentRoot ??= createRoot(el);
el.vicentRoot.render(
  <StrictMode>
    <App />
  </StrictMode>,
);

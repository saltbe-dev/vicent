package webapp

import (
	"os"
	"path/filepath"
	"strconv"
)

// ViteConfig is Vicent's own Vite configuration for an app it did not make,
// relative to the app's folder. It is inside node_modules, which no
// project keeps in git: nothing of the app is changed.
const ViteConfig = "node_modules/.vicent/vite.config.mjs"

// WriteViteConfig writes ViteConfig in the app at dir. The file loads the
// app's own configuration and adds to it: the address and port Vicent
// picked, and, for React, where each element is written in the source
// (data-vicent-src, relative to root), as the plugin of Vicent's own
// template does. React's dev build of JSX already knows the place of every
// element; the app's own JSX runtime is wrapped to keep it on the element.
func WriteViteConfig(root, dir string) error {
	file := filepath.Join(dir, filepath.FromSlash(ViteConfig))
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	text := "const ROOT = " + strconv.Quote(filepath.ToSlash(root)+"/") + ";\n" + viteConfig
	return os.WriteFile(file, []byte(text), 0o644)
}

const viteConfig = `// Written by Vicent each time it starts this app. Not part of the project.
import { loadConfigFromFile, mergeConfig } from "vite";

const VIRTUAL = "\0vicent:jsx-dev-runtime";

const runtime = ` + "`" + `import * as R from "react/jsx-dev-runtime";
const root = ${JSON.stringify(ROOT)};
export const Fragment = R.Fragment;
export function jsxDEV(type, props, key, isStatic, source, self) {
  if (
    typeof type === "string" &&
    source &&
    typeof source.fileName === "string" &&
    source.fileName.startsWith(root) &&
    source.fileName.indexOf("/node_modules/") < 0 &&
    props &&
    props["data-vicent-src"] === undefined
  ) {
    props = Object.assign(
      { "data-vicent-src": source.fileName.slice(root.length) + ":" + source.lineNumber + ":" + source.columnNumber },
      props,
    );
  }
  return R.jsxDEV(type, props, key, isStatic, source, self);
}
` + "`" + `;

function vicentSource() {
  return {
    name: "vicent-source",
    enforce: "pre",
    apply: "serve",
    resolveId(id, importer) {
      if (id !== "react/jsx-dev-runtime" || !importer || importer === VIRTUAL) return null;
      if (importer.indexOf("/node_modules/") >= 0) return null;
      return VIRTUAL;
    },
    load(id) {
      return id === VIRTUAL ? runtime : null;
    },
  };
}

export default async (env) => {
  const loaded = await loadConfigFromFile(env, undefined, process.cwd());
  const own = loaded ? loaded.config : {};
  const port = Number(process.env.PORT);
  return mergeConfig(own, {
    plugins: [vicentSource()],
    server: { host: "127.0.0.1", ...(port ? { port, strictPort: true } : {}), open: false },
  });
};
`

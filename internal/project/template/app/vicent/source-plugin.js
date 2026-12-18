// Vicent's source locations (dev server only). Every HTML element written in
// JSX gets data-vicent-src="file:line:column", so pointing at an element in
// Vicent tells the agent exactly where it is written. React 19 no longer
// keeps that information itself. The attribute goes first, so it survives
// when the element's description is cut short.
import path from "node:path";
import MagicString from "magic-string";
import { parseSync } from "oxc-parser";

export default function vicentSource() {
  let root = process.cwd();
  return {
    name: "vicent-source",
    enforce: "pre",
    apply: "serve",
    configResolved(config) {
      root = config.root;
    },
    transform(code, id) {
      const file = id.split("?")[0];
      if (!/\.[jt]sx$/.test(file) || file.includes("/node_modules/")) return null;
      const { program, errors } = parseSync(file, code);
      if (errors.length) return null;
      const rel = path.relative(root, file).split(path.sep).join("/");
      const starts = [0];
      for (let i = 0; i < code.length; i++) if (code[i] === "\n") starts.push(i + 1);
      const at = (offset) => {
        let lo = 0;
        let hi = starts.length - 1;
        while (lo < hi) {
          const mid = (lo + hi + 1) >> 1;
          if (starts[mid] <= offset) lo = mid;
          else hi = mid - 1;
        }
        return `${lo + 1}:${offset - starts[lo] + 1}`;
      };
      const s = new MagicString(code);
      let changed = false;
      const walk = (node) => {
        if (!node || typeof node !== "object") return;
        if (Array.isArray(node)) {
          for (const n of node) walk(n);
          return;
        }
        if (
          node.type === "JSXOpeningElement" &&
          node.name?.type === "JSXIdentifier" &&
          /^[a-z]/.test(node.name.name) &&
          !node.attributes.some((a) => a.type === "JSXAttribute" && a.name?.name === "data-vicent-src")
        ) {
          s.appendLeft(node.name.end, ` data-vicent-src="${rel}:${at(node.start)}"`);
          changed = true;
        }
        for (const key in node) if (key !== "parent") walk(node[key]);
      };
      walk(program);
      if (!changed) return null;
      return { code: s.toString(), map: s.generateMap({ hires: true, source: file }) };
    },
  };
}

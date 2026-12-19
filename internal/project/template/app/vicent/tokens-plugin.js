// Vicent's design tokens: tokens.json (Design Tokens format) becomes
// src/tokens.css, a Tailwind @theme, whenever it changes. Each token is a
// CSS variable named after its path (color.primary is --color-primary), so
// Tailwind makes its classes too (bg-primary).
import fs from "node:fs";
import path from "node:path";

const NAME = /^[a-z0-9][a-z0-9-]*$/;

/** One token's value as CSS, or null when it cannot be one. */
export function cssValue(type, value) {
  if (Array.isArray(value)) {
    if (!value.every((v) => typeof v === "string")) return null;
    return value.map((v) => (/^[\w-]+$/.test(v) ? v : JSON.stringify(v))).join(", ");
  }
  if (typeof value === "number") return String(value);
  if (value && typeof value === "object") {
    // The 2025.10 forms: { value, unit } and { colorSpace, components, hex }.
    if (typeof value.value === "number" && typeof value.unit === "string") return `${value.value}${value.unit}`;
    if (typeof value.hex === "string") return value.hex;
    if (value.colorSpace === "srgb" && Array.isArray(value.components)) {
      const [r, g, b] = value.components.map((c) => Math.round(c * 255));
      const a = value.alpha ?? 1;
      return a === 1 ? `rgb(${r} ${g} ${b})` : `rgb(${r} ${g} ${b} / ${a})`;
    }
    return null;
  }
  if (typeof value !== "string") return null;
  // A value cannot end the rule or the file.
  if (/[;{}]|<\/|\/\*|\*\//.test(value)) return null;
  if (type === "fontFamily" && !value.includes(",") && /\s/.test(value)) return JSON.stringify(value);
  return value;
}

/** The tokens of a Design Tokens document, as [CSS variable, value]. */
export function flatten(doc) {
  const out = [];
  const walk = (node, names, type) => {
    if (!node || typeof node !== "object" || Array.isArray(node)) return;
    type = node.$type ?? type;
    if ("$value" in node) {
      const v = cssValue(type, node.$value);
      if (v !== null && names.length > 1) out.push([`--${names.join("-")}`, v]);
      return;
    }
    for (const [k, child] of Object.entries(node)) {
      if (!k.startsWith("$") && NAME.test(k)) walk(child, [...names, k], type);
    }
  };
  walk(doc, [], undefined);
  return out;
}

export function toCSS(doc) {
  const lines = flatten(doc).map(([k, v]) => `  ${k}: ${v};`);
  return `/* Made by Vicent from tokens.json: edit tokens.json, not this file. */\n@theme static {\n${lines.join("\n")}\n}\n`;
}

export default function vicentTokens() {
  let root = process.cwd();
  let logger = console;
  const write = () => {
    const src = path.join(root, "tokens.json");
    const out = path.join(root, "src", "tokens.css");
    let css;
    try {
      css = toCSS(JSON.parse(fs.readFileSync(src, "utf8")));
    } catch (e) {
      if (e.code === "ENOENT") css = toCSS({});
      else {
        logger.error(`tokens.json: ${e.message} (the last good tokens stay)`);
        if (fs.existsSync(out)) return;
        css = toCSS({});
      }
    }
    if (!fs.existsSync(out) || fs.readFileSync(out, "utf8") !== css) fs.writeFileSync(out, css);
  };
  return {
    name: "vicent-tokens",
    configResolved(config) {
      root = config.root;
      logger = config.logger;
      write();
    },
    configureServer(server) {
      const src = path.join(root, "tokens.json");
      server.watcher.add(src);
      server.watcher.on("all", (_event, file) => {
        if (path.resolve(file) !== src) return;
        write();
        // An editor that saves by renaming a new file over it replaces the
        // file: follow the new one.
        server.watcher.add(src);
      });
    },
  };
}

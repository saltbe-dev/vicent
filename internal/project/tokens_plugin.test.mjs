// Tests of the template's tokens plugin: `node --test internal/project`.
import assert from "node:assert/strict";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { test } from "node:test";
import vicentTokens, { flatten, toCSS } from "./template/app/vicent/tokens-plugin.js";

test("tokens become CSS variables", () => {
  const doc = JSON.parse(fs.readFileSync(new URL("./template/app/tokens.json", import.meta.url), "utf8"));
  const vars = Object.fromEntries(flatten(doc));
  assert.equal(vars["--color-primary"], "#4f46e5");
  assert.equal(vars["--radius-control"], "8px");
  assert.equal(vars["--font-sans"], "Inter, ui-sans-serif, system-ui, sans-serif");
  assert.match(toCSS(doc), /^\/\* Made by Vicent[^\n]*\n@theme static \{\n {2}--color-bg: #ffffff;/);
});

test("the 2025.10 forms, and values that cannot be CSS", () => {
  const vars = Object.fromEntries(
    flatten({
      color: {
        $type: "color",
        a: { $value: { colorSpace: "srgb", components: [1, 0, 0] } },
        b: { $value: { colorSpace: "srgb", components: [0, 0, 1], hex: "#0000ff" } },
        bad: { $value: "red; } body { display: none" },
        Upper: { $value: "#000" },
      },
      radius: { x: { $value: { value: 4, unit: "px" } } },
      font: { serif: { $type: "fontFamily", $value: "Times New Roman" } },
    }),
  );
  assert.deepEqual(vars, { "--color-a": "rgb(255 0 0)", "--color-b": "#0000ff", "--radius-x": "4px", "--font-serif": '"Times New Roman"' });
});

test("the plugin writes src/tokens.css and keeps the last good one", () => {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), "vicent-tokens-"));
  fs.mkdirSync(path.join(root, "src"));
  fs.writeFileSync(path.join(root, "tokens.json"), JSON.stringify({ color: { primary: { $value: "#123456" } } }));
  const errors = [];
  const plugin = vicentTokens();
  plugin.configResolved({ root, logger: { error: (m) => errors.push(m) } });
  const css = fs.readFileSync(path.join(root, "src/tokens.css"), "utf8");
  assert.match(css, /--color-primary: #123456;/);
  fs.writeFileSync(path.join(root, "tokens.json"), "{ not json");
  plugin.configResolved({ root, logger: { error: (m) => errors.push(m) } });
  assert.equal(fs.readFileSync(path.join(root, "src/tokens.css"), "utf8"), css);
  assert.equal(errors.length, 1);
  fs.rmSync(root, { recursive: true });
});

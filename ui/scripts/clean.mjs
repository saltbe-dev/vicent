// Removes the previous build from internal/web/ui, keeping the placeholder
// and .gitignore that git tracks there.
import { readdirSync, rmSync } from "node:fs";
import { join } from "node:path";

const out = new URL("../../internal/web/ui/", import.meta.url).pathname;
for (const name of readdirSync(out)) {
  if (name === ".gitignore" || name === "placeholder.html") continue;
  rmSync(join(out, name), { recursive: true, force: true });
}

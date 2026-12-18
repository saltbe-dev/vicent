// Pure helpers of the desktop app, tested with `node --test`.
"use strict";

const os = require("node:os");
const path = require("node:path");

/** Vicent's data folder, as vicent-core computes it (internal/paths). */
function dataDir(env = process.env, platform = process.platform, home = os.homedir()) {
  if (env.VICENT_DATA_DIR) return env.VICENT_DATA_DIR;
  if (platform === "darwin") return path.join(home, "Library", "Application Support", "Vicent");
  if (platform === "win32") return path.join(env.LOCALAPPDATA || path.join(home, "AppData", "Local"), "Vicent");
  return path.join(env.XDG_DATA_HOME || path.join(home, ".local", "share"), "vicent");
}

/** Whether a URL is Vicent's own UI (the window never leaves it). */
function isUI(url, origin) {
  try {
    return new URL(url).origin === origin;
  } catch {
    return false;
  }
}

/** Links that may open in the system browser: http(s) only. */
function isExternalOK(url) {
  try {
    const u = new URL(url);
    return u.protocol === "https:" || u.protocol === "http:";
  } catch {
    return false;
  }
}

module.exports = { dataDir, isUI, isExternalOK };

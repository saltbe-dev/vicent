// Vicent's desktop app: the web UI that vicent-core serves, in its own
// window. It starts vicent-core when it is not running, and signs the
// window in through the core's owner-only socket (no token to copy).
"use strict";

const { app, BrowserWindow, dialog, shell } = require("electron");
const { spawn } = require("node:child_process");
const http = require("node:http");
const path = require("node:path");
const { dataDir, isUI, isExternalOK } = require("./lib.cjs");

const bin = process.env.VICENT_BIN || "vicent";
const socket = path.join(dataDir(), "vicent.sock");

/** GET on vicent-core's control socket. */
function control(p) {
  return new Promise((resolve, reject) => {
    const req = http.request({ socketPath: socket, path: p, timeout: 3000 }, (res) => {
      let text = "";
      res.setEncoding("utf8");
      res.on("data", (c) => (text += c));
      res.on("end", () => (res.statusCode === 200 ? resolve(JSON.parse(text)) : reject(new Error(text))));
    });
    req.on("error", reject);
    req.on("timeout", () => req.destroy(new Error("timeout")));
    req.end();
  });
}

async function signInURL() {
  try {
    return (await control("/api/sign-in")).url;
  } catch {
    // Not running: start it, detached, so it keeps running after the window.
    const child = spawn(bin, ["up"], { detached: true, stdio: "ignore" });
    child.on("error", () => {});
    child.unref();
    for (let i = 0; i < 50; i++) {
      await new Promise((r) => setTimeout(r, 200));
      try {
        return (await control("/api/sign-in")).url;
      } catch {
        /* not yet */
      }
    }
    throw new Error(`Could not start Vicent (${bin} up). Install vicent, or set VICENT_BIN.`);
  }
}

async function open() {
  let url;
  try {
    url = await signInURL();
  } catch (e) {
    dialog.showErrorBox("Vicent", e.message);
    app.quit();
    return;
  }
  const origin = new URL(url).origin;
  const win = new BrowserWindow({
    width: 1440,
    height: 900,
    title: "Vicent",
    icon: path.join(__dirname, "icon.png"), // docs/brand/facet/icon.svg at 512 px
    backgroundColor: "#0b0b0f",
    webPreferences: { contextIsolation: true, sandbox: true, nodeIntegration: false },
  });
  // The window shows the UI only; links elsewhere open in the browser.
  win.webContents.setWindowOpenHandler(({ url: u }) => {
    if (isExternalOK(u)) shell.openExternal(u);
    return { action: "deny" };
  });
  win.webContents.on("will-navigate", (e, u) => {
    if (!isUI(u, origin)) {
      e.preventDefault();
      if (isExternalOK(u)) shell.openExternal(u);
    }
  });
  await win.loadURL(url);
}

app.whenReady().then(open);
app.on("window-all-closed", () => app.quit());

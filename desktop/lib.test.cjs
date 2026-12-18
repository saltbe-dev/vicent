"use strict";
const test = require("node:test");
const assert = require("node:assert");
const { dataDir, isUI, isExternalOK } = require("./lib.cjs");

test("data folder matches vicent-core", () => {
  assert.equal(dataDir({ VICENT_DATA_DIR: "/x" }), "/x");
  assert.equal(dataDir({}, "linux", "/home/a"), "/home/a/.local/share/vicent");
  assert.equal(dataDir({}, "darwin", "/Users/a"), "/Users/a/Library/Application Support/Vicent");
});

test("the window stays on the UI", () => {
  assert.ok(isUI("http://127.0.0.1:7633/p/abc", "http://127.0.0.1:7633"));
  assert.ok(!isUI("http://127.0.0.1:41000/frames/home", "http://127.0.0.1:7633"));
  assert.ok(!isExternalOK("file:///etc/passwd"));
  assert.ok(isExternalOK("https://example.com"));
});

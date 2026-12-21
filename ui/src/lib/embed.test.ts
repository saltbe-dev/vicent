// @vitest-environment jsdom
//
// Vicent inside Brine (docs/brine-embed.md): who the UI talks to and listens
// to, and files sent with the browser.
import { afterEach, describe, expect, it, vi } from "vitest";
import { route } from "../App";
import { fromBrine, readWatch, returnedFromBrine, reviewClosedFromBrine, safePath, setEmbed, tellBrine } from "./embed";
import { Cancelled, answerError, refusal, send, sizeText } from "./upload";

const BRINE = "https://brine.example:8443";

afterEach(() => setEmbed({ embedded: false }));

/** A window inside another: Brine's page around Vicent's. */
function framed() {
  const said: { m: unknown; to: string }[] = [];
  const parent = { postMessage: (m: unknown, to: string) => said.push({ m, to }) } as unknown as Window;
  return { win: { parent } as Pick<Window, "parent">, parent, said };
}

describe("talking to Brine", () => {
  it("says nothing outside Brine, or when it is not in a frame", () => {
    const f = framed();
    tellBrine({ vicent: "ready" }, f.win);
    expect(f.said).toEqual([]);
    setEmbed({ embedded: true, parent: BRINE });
    const alone = {} as { parent: unknown };
    alone.parent = alone;
    tellBrine({ vicent: "ready" }, alone as Pick<Window, "parent">);
    expect(f.said).toEqual([]);
  });

  it("speaks to Brine's origin only, never to *", () => {
    const f = framed();
    setEmbed({ embedded: true, parent: BRINE });
    tellBrine({ vicent: "ready" }, f.win);
    tellBrine({ vicent: "route", path: "/videos" }, f.win);
    expect(f.said).toEqual([
      { m: { vicent: "ready" }, to: BRINE },
      { m: { vicent: "route", path: "/videos" }, to: BRINE },
    ]);
    setEmbed({ embedded: true });
    tellBrine({ vicent: "ready" }, f.win);
    expect(f.said).toHaveLength(2);
  });

  it("listens to Brine's window at Brine's origin, and to nothing else", () => {
    const f = framed();
    const msg = { brine: "route", path: "/photos" };
    expect(fromBrine({ origin: BRINE, source: f.parent, data: msg }, f.win)).toBeNull(); // outside Brine
    setEmbed({ embedded: true, parent: BRINE });
    expect(fromBrine({ origin: BRINE, source: f.parent, data: msg }, f.win)).toBe("/photos");
    // Another origin, another window (a frame of the project), another message.
    expect(fromBrine({ origin: "https://evil.example", source: f.parent, data: msg }, f.win)).toBeNull();
    expect(fromBrine({ origin: BRINE, source: {} as Window, data: msg }, f.win)).toBeNull();
    expect(fromBrine({ origin: BRINE, source: f.parent, data: { brine: "reload" } }, f.win)).toBeNull();
    expect(fromBrine({ origin: BRINE, source: f.parent, data: { vicent: "route", path: "/photos" } }, f.win)).toBeNull();
    expect(fromBrine({ origin: BRINE, source: f.parent, data: null }, f.win)).toBeNull();
    expect(fromBrine({ origin: BRINE, source: f.parent, data: "route" }, f.win)).toBeNull();
  });

  it("takes only paths of its own pages", () => {
    for (const p of ["/", "/presets", "/photos", "/videos", "/folders", "/p/0123456789ab", "/videos/"]) expect(safePath(p)).toBe(p);
    for (const p of ["//evil.example", "https://evil.example/", "/p/../api/me", "/api/projects", "/p/XYZ", "javascript:alert(1)", "/photos?x=1", "/photos#x", 7, null, undefined, {}, "/" + "a".repeat(300)])
      expect(safePath(p)).toBeNull();
  });
});

describe("a project from a session", () => {
  const ID = "0123456789ab";

  it("asks Brine to review, at Brine's origin only", () => {
    const f = framed();
    tellBrine({ vicentSend: { project: ID } }, f.win);
    expect(f.said).toEqual([]); // outside Brine there is nobody to ask
    setEmbed({ embedded: true, parent: BRINE });
    tellBrine({ vicentSend: { project: ID } }, f.win);
    expect(f.said).toEqual([{ m: { vicentSend: { project: ID } }, to: BRINE }]);
  });

  it("believes only Brine's window that the changes were accepted", () => {
    const f = framed();
    const msg = { vicentReturned: { project: ID } };
    expect(returnedFromBrine({ origin: BRINE, source: f.parent, data: msg }, f.win)).toBeNull(); // outside Brine
    setEmbed({ embedded: true, parent: BRINE });
    expect(returnedFromBrine({ origin: BRINE, source: f.parent, data: msg }, f.win)).toBe(ID);
    expect(returnedFromBrine({ origin: "https://evil.example", source: f.parent, data: msg }, f.win)).toBeNull();
    // A frame of the project cannot say its own changes were accepted.
    expect(returnedFromBrine({ origin: BRINE, source: {} as Window, data: msg }, f.win)).toBeNull();
    for (const data of [null, "vicentReturned", { vicentReturned: null }, { vicentReturned: {} }, { vicentReturned: { project: "../x" } }, { vicentReturned: { project: 7 } }, { vicentSend: { project: ID } }])
      expect(returnedFromBrine({ origin: BRINE, source: f.parent, data }, f.win)).toBeNull();
  });

  it("hears that Brine's review closed only from Brine's page", () => {
    const f = framed();
    const msg = { type: "brineReviewClosed", project: ID };
    expect(reviewClosedFromBrine({ origin: BRINE, source: f.parent, data: msg }, f.win)).toBeNull(); // outside Brine
    setEmbed({ embedded: true, parent: BRINE });
    expect(reviewClosedFromBrine({ origin: BRINE, source: f.parent, data: msg }, f.win)).toBe(ID);
    expect(reviewClosedFromBrine({ origin: "https://evil.example", source: f.parent, data: msg }, f.win)).toBeNull();
    expect(reviewClosedFromBrine({ origin: BRINE, source: {} as Window, data: msg }, f.win)).toBeNull();
    for (const data of [null, { type: "brineReviewClosed" }, { type: "brineReviewClosed", project: "../x" }, { type: "other", project: ID }])
      expect(reviewClosedFromBrine({ origin: BRINE, source: f.parent, data }, f.win)).toBeNull();
  });

  it("reads what a frame's page says of itself only from the frames' origin", () => {
    const FRAMES = "https://brine.example:8444";
    const report = { path: "/account", trouble: "sign-in" };
    expect(readWatch({ origin: FRAMES, data: { vicentWatch: report } }, FRAMES)).toEqual(report);
    expect(readWatch({ origin: BRINE, data: { vicentWatch: report } }, FRAMES)).toBeNull();
    expect(readWatch({ origin: FRAMES, data: { vicentWatch: report } }, undefined)).toBeNull();
    for (const data of [null, "x", { vicentWatch: "report" }, { vicentWatch: null }, { vicent: "ready" }]) expect(readWatch({ origin: FRAMES, data }, FRAMES)).toBeNull();
  });
});

describe("the page for an address", () => {
  it("is a section or a project", () => {
    expect(route("/")).toEqual({ section: "projects" });
    expect(route("/videos")).toEqual({ section: "videos" });
    expect(route("/photos/")).toEqual({ section: "photos" });
    expect(route("/p/0123456789ab")).toEqual({ project: "0123456789ab", section: "projects" });
    expect(route("/nothing")).toEqual({ section: "projects" });
  });
});

/** A stand-in XMLHttpRequest: what was sent, and the events fired by hand. */
function fakeXHR() {
  const x = {
    status: 0,
    responseText: "",
    headers: {} as Record<string, string>,
    upload: {} as { onprogress?: (e: unknown) => void },
    open: vi.fn(),
    setRequestHeader: (k: string, v: string) => void (x.headers[k] = v),
    send: vi.fn(),
    abort: vi.fn(() => x.onabort?.()),
    onload: undefined as undefined | (() => void),
    onerror: undefined as undefined | (() => void),
    onabort: undefined as undefined | (() => void),
  };
  return x;
}

describe("sending a file", () => {
  const file = new Blob(["abc"]);

  it("posts the file itself and tells how far it got", async () => {
    const x = fakeXHR();
    const parts: number[] = [];
    const s = send<{ id: string }>("/api/video/upload?name=a.mp4", file, (p) => parts.push(p), () => x as unknown as XMLHttpRequest);
    expect(x.open).toHaveBeenCalledWith("POST", "/api/video/upload?name=a.mp4");
    expect(x.send).toHaveBeenCalledWith(file);
    x.upload.onprogress?.({ lengthComputable: true, loaded: 1, total: 4 });
    x.upload.onprogress?.({ lengthComputable: false, loaded: 2, total: 0 });
    x.status = 202;
    x.responseText = '{"id":"v1"}';
    x.onload?.();
    await expect(s.done).resolves.toEqual({ id: "v1" });
    expect(parts).toEqual([0.25, 1]);
  });

  it("stops when cancelled, and says so apart from a failure", async () => {
    const x = fakeXHR();
    const s = send("/x", file, () => {}, () => x as unknown as XMLHttpRequest);
    s.cancel();
    expect(x.abort).toHaveBeenCalled();
    await expect(s.done).rejects.toBeInstanceOf(Cancelled);
  });

  it("gives the daemon's own words for a refusal", async () => {
    const x = fakeXHR();
    const s = send("/x", file, () => {}, () => x as unknown as XMLHttpRequest);
    x.status = 413;
    x.responseText = '{"error":"the video is too big to send (at most 4 GB)"}';
    x.onload?.();
    await expect(s.done).rejects.toThrow("the video is too big to send (at most 4 GB)");
  });

  it("says what to do when the connection drops", async () => {
    const x = fakeXHR();
    const s = send("/x", file, () => {}, () => x as unknown as XMLHttpRequest);
    x.onerror?.();
    await expect(s.done).rejects.toThrow(/connection dropped/);
    expect(answerError(413, "<html>").message).toBe("The file is too big to send.");
    expect(answerError(500, "").message).toContain("500");
  });

  it("refuses a file before sending it: wrong kind, too big, empty", () => {
    const video = (n: string) => n.endsWith(".mp4");
    expect(refusal({ name: "a.mp4", size: 10 }, 100, video, "a video")).toBe("");
    expect(refusal({ name: "a.txt", size: 10 }, 100, video, "a video")).toBe("This is not a video.");
    expect(refusal({ name: "a.mp4", size: 5 * 2 ** 30 }, 4 * 2 ** 30, video, "a video")).toBe("Too big: it is 5 GB, and the most Vicent takes is 4 GB.");
    expect(refusal({ name: "a.mp4", size: 0 }, 100, video, "a video")).toBe("The file is empty.");
  });

  it("writes sizes as a person reads them", () => {
    expect(sizeText(500)).toBe("1 KB");
    expect(sizeText(12 * 1024)).toBe("12 KB");
    expect(sizeText(80 * 2 ** 20)).toBe("80 MB");
    expect(sizeText(1.25 * 2 ** 30)).toBe("1.3 GB");
    expect(sizeText(4 * 2 ** 30)).toBe("4 GB");
    expect(sizeText(12.4 * 2 ** 30)).toBe("12 GB");
  });
});

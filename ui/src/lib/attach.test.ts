import { describe, expect, it } from "vitest";
import { guessUse, kindOf, nameOf, reads, refusal } from "./attach";

describe("attach", () => {
  it("knows the kinds and refuses the rest in words", () => {
    expect(kindOf("Logo.PNG")).toBe("image");
    expect(kindOf("a.woff2")).toBe("font");
    expect(refusal("a.exe", 10)).toMatch(/does not take/);
    expect(refusal("a.mov", 10)).toMatch(/video/);
    expect(refusal("a.png", 31 << 20)).toMatch(/30 MB/);
    expect(refusal("a.svg", 10, true)).toMatch(/photos/);
    expect(refusal("a.md", 10)).toBe("");
  });
  it("names a pasted picture", () => {
    expect(nameOf(new File(["x"], "image.png", { type: "image/png" }), 2)).toBe("pasted-2.png");
    expect(nameOf(new File(["x"], "cat.jpg"), 1)).toBe("cat.jpg");
  });
  it("says which model reads a PDF", () => {
    expect(reads("codex", "pdf")).toBe(false);
    expect(reads("gemini", "pdf")).toBe(true);
    expect(reads("claude", "pdf")).toBe(true);
    expect(reads("claude", "pdf", true)).toBe(false);
    expect(reads("codex", "image")).toBe(true);
  });
  it("guesses what a file is for, or leaves it to the person", () => {
    expect(guessUse("logo.svg", "")).toBe("design");
    expect(guessUse("shot.png", "make it look like this")).toBe("reference");
    expect(guessUse("shot.png", "put this in the header")).toBe("design");
    expect(guessUse("shot.png", "")).toBeUndefined();
    expect(guessUse("Brand guide.pdf", "")).toBe("brand");
    expect(guessUse("notes.md", "")).toBe("reference");
    expect(guessUse("Inter.ttf", "")).toBe("design");
  });
});

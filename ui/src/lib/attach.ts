// Files attached to a request to the AI: what is taken, how big, what each
// model can read, and what a file is for. The daemon checks it all again
// (internal/attach); this is to say it at once, next to the file.

export type Kind = "image" | "pdf" | "text" | "csv" | "font" | "zip" | "video";
/** What a file is for: a reference to follow, a file to put in the design, or the brand's. */
export type Use = "reference" | "design" | "brand";

const KINDS: Record<string, Kind> = {
  png: "image",
  jpg: "image",
  jpeg: "image",
  webp: "image",
  svg: "image",
  heic: "image",
  heif: "image",
  pdf: "pdf",
  txt: "text",
  md: "text",
  markdown: "text",
  csv: "csv",
  woff2: "font",
  ttf: "font",
  otf: "font",
  zip: "zip",
  mp4: "video",
  mov: "video",
  m4v: "video",
  webm: "video",
  mkv: "video",
  avi: "video",
};

const MB = 1 << 20;
const LIMITS: Record<Kind, number> = { image: 30 * MB, pdf: 30 * MB, text: 2 * MB, csv: 10 * MB, font: 10 * MB, zip: 100 * MB, video: 0 };

/** The most files one message takes. */
export const MAX_FILES = 10;

/** For the file picker: every kind taken (a video too, to be sent to its page). */
export const ACCEPT = ".png,.jpg,.jpeg,.webp,.svg,.heic,.heif,image/*,.pdf,.txt,.md,.markdown,.csv,.woff2,.ttf,.otf,.zip," + "video/*";
/** On the photos page: photos only. */
export const ACCEPT_PHOTOS = ".png,.jpg,.jpeg,.webp,.heic,.heif,image/png,image/jpeg,image/webp";

export function kindOf(name: string): Kind | undefined {
  return KINDS[name.split(".").pop()?.toLowerCase() ?? ""];
}

/** A file's name: a pasted picture comes as "image.png"; give it a better one. */
export function nameOf(f: File, n: number): string {
  if (f.name && f.name !== "image.png" && f.name !== "image.jpg") return f.name;
  const ext = f.type === "image/jpeg" ? "jpg" : f.type === "image/webp" ? "webp" : "png";
  return `pasted-${n}.${ext}`;
}

/** Why a file is not taken here ("" when it is). */
export function refusal(name: string, size: number, photosOnly = false): string {
  const k = kindOf(name);
  if (k === "video") return "This is a video.";
  if (photosOnly && (k !== "image" || /\.svg$/i.test(name))) return "Here the AI looks at photos: PNG, JPG, WebP or HEIC.";
  if (!k) return "Vicent does not take this kind of file. It takes pictures, PDFs, texts and Markdown, CSV tables, fonts, or a zip of these.";
  if (size === 0) return "The file is empty.";
  if (size > LIMITS[k]) return `Too big: the most for this kind is ${LIMITS[k] / MB} MB.`;
  return "";
}

/**
 * Whether the model of cli sees a kind as such. Checked with each CLI
 * (internal/agent's TestRealAttach): Codex gives its model no PDF, and a
 * video's run with Claude Code has no way to read one.
 */
export function reads(cli: string | undefined, kind: Kind, video = false): boolean {
  if (kind !== "pdf") return true;
  if (cli === "codex") return false;
  return !(video && (!cli || cli === "claude"));
}

/**
 * What a file is most likely for, from its kind, its name and the message:
 * undefined when it is not clear and the person should be asked.
 */
export function guessUse(name: string, text: string): Use | undefined {
  const k = kindOf(name);
  const t = text.toLowerCase();
  const n = name.toLowerCase();
  if (/\b(brand ?(guide|book|sheet)|style ?guide|identity|our brand)\b/.test(t) || /brand|guide|identity/.test(n))
    return k === "image" || k === "font" || k === "pdf" || k === "text" ? "brand" : undefined;
  if (k === "font") return "design";
  if (k === "text" || k === "csv" || k === "pdf") return "reference";
  if (/\b(like|similar|inspired|inspiration|style of|in the style|reference|mood|as in|look of)\b/.test(t)) return "reference";
  if (/\b(put|use|add|place|insert|replace|swap|this logo|the logo|as the|in the header|background)\b/.test(t) || /logo|icon|avatar|photo|hero|banner/.test(n)) return "design";
  return undefined;
}

export const USES: { use: Use; label: string; hint: string }[] = [
  { use: "reference", label: "A reference to follow", hint: "The AI looks at it; it stays out of the project." },
  { use: "design", label: "Put it in the design", hint: "It goes into the project's files." },
  { use: "brand", label: "Use as brand", hint: "It goes into the project's brand sheet." },
];

/** The address of an attached file, for its thumbnail. */
export const attachURL = (scope: string, id: string) => `/api/attach/${encodeURIComponent(scope)}/${encodeURIComponent(id)}`;

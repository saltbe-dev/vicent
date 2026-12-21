// Sending a file to the daemon with the browser: how far it got, and a way
// to stop it. (fetch tells neither, so this is XMLHttpRequest.)

import { ApiError } from "./api";

export interface Sending<T> {
  done: Promise<T>;
  cancel: () => void;
}

/** A sent file was stopped by the person. */
export class Cancelled extends Error {
  constructor() {
    super("Cancelled");
  }
}

/** What a failed answer says, as the daemon worded it. */
export function answerError(status: number, text: string): ApiError {
  let msg = "";
  try {
    msg = (JSON.parse(text) as { error?: string }).error ?? "";
  } catch {
    /* not JSON */
  }
  if (!msg) msg = status === 413 ? "The file is too big to send." : status === 0 ? "The connection dropped while sending. Check it and send the file again." : `Vicent could not take the file (${status}).`;
  return new ApiError(msg, status);
}

/** Sends file as the body of a POST to path. onProgress gets 0 to 1. */
export function send<T>(path: string, file: Blob, onProgress: (part: number) => void, make: () => XMLHttpRequest = () => new XMLHttpRequest()): Sending<T> {
  const x = make();
  let cancelled = false;
  const done = new Promise<T>((resolve, reject) => {
    x.open("POST", path);
    x.setRequestHeader("Content-Type", "application/octet-stream");
    x.upload.onprogress = (e) => {
      if (e.lengthComputable && e.total > 0) onProgress(Math.min(1, e.loaded / e.total));
    };
    x.onload = () => {
      if (x.status >= 200 && x.status < 300) {
        onProgress(1);
        try {
          resolve((x.responseText ? JSON.parse(x.responseText) : undefined) as T);
        } catch {
          resolve(undefined as T);
        }
      } else reject(answerError(x.status, x.responseText));
    };
    x.onerror = () => reject(cancelled ? new Cancelled() : answerError(0, ""));
    x.onabort = () => reject(new Cancelled());
    x.send(file);
  });
  return {
    done,
    cancel: () => {
      cancelled = true;
      x.abort();
    },
  };
}

/** A size as a person reads it: "1.2 GB", "340 MB", "12 KB". */
export function sizeText(bytes: number): string {
  if (bytes >= 1 << 30) return `${(bytes / (1 << 30)).toFixed(bytes >= 10 * (1 << 30) ? 0 : 1).replace(/\.0$/, "")} GB`;
  if (bytes >= 1 << 20) return `${Math.round(bytes / (1 << 20))} MB`;
  return `${Math.max(1, Math.round(bytes / 1024))} KB`;
}

/** Why a file cannot be sent, before sending it: too big, or not a kind that is taken. */
export function refusal(file: { name: string; size: number }, limit: number, accepts: (name: string) => boolean, kinds: string): string {
  if (!accepts(file.name)) return `This is not ${kinds}.`;
  if (file.size > limit) return `Too big: it is ${sizeText(file.size)}, and the most Vicent takes is ${sizeText(limit)}.`;
  if (file.size === 0) return "The file is empty.";
  return "";
}

// First requests offered in an empty chat. They fit the project: a new one
// is offered things to make, one that has screens is offered changes to
// those screens, by their names.

/** A project is new while nothing was changed in it and it has only the screen it came with. */
export function isNew(frames: { name: string }[], changes: number): boolean {
  return frames.length <= 1 && changes <= 1;
}

function quote(name: string): string {
  const n = name.replace(/\s+/g, " ").trim();
  return `“${n.length > 28 ? n.slice(0, 27) + "…" : n}”`;
}

/** Three requests to start from: the person can change the words before sending. */
export function starters(frames: { name: string }[], changes: number): string[] {
  if (isNew(frames, changes)) {
    return ["Make this a to-do app with three screens: list, new task, settings", "Give it a calm dark look with one accent color", "Add a sign-in screen as a new frame"];
  }
  const names = frames.map((f) => f.name).filter((n) => n.trim());
  if (!names.length) return ["Add the first screen of this app as a new frame", "Give the app a calm look with one accent color", "Make the texts shorter and clearer"];
  const first = names[0];
  const last = names[names.length - 1];
  const out = [`Make ${quote(first)} easier to scan: more room and one clear main action`];
  out.push(names.length > 1 ? `Make ${quote(first)} and ${quote(last)} look like one app: same spacing, same buttons` : `Try a darker look on ${quote(first)}, with one accent color`);
  out.push(`Add the screen that comes after ${quote(last)}, as a new frame`);
  return out;
}

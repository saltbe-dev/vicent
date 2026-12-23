// Vicent's clock for recording a frame: until freeze() the page runs on
// its own time; after, time moves only when step(ms) says, so every
// picture is taken at its exact moment, however slow the computer is.
// It holds requestAnimationFrame, timers, performance.now, Date and the
// page's CSS and Web Animations.
(() => {
  if (window.__vicentClock) return;
  const w = window;
  const real = {
    now: performance.now.bind(performance),
    dateNow: Date.now,
    raf: w.requestAnimationFrame.bind(w),
    caf: w.cancelAnimationFrame.bind(w),
    setTimeout: w.setTimeout.bind(w),
    clearTimeout: w.clearTimeout.bind(w),
    setInterval: w.setInterval.bind(w),
    clearInterval: w.clearInterval.bind(w),
  };
  let frozen = false;
  let t = 0; // performance.now() while frozen
  let dateAt0 = 0; // Date.now() when performance.now() was 0
  let next = 1e9; // ids of our own, apart from the browser's
  const frames = new Map();
  const timers = new Map();
  const anims = new WeakMap(); // animation -> [its time when seen, our t then]

  performance.now = () => (frozen ? t : real.now());
  Date.now = () => (frozen ? Math.round(dateAt0 + t) : real.dateNow());
  const RealDate = Date;
  function VDate(...a) {
    if (!new.target) return new RealDate(Date.now()).toString();
    return a.length === 0 ? new RealDate(Date.now()) : new RealDate(...a);
  }
  VDate.prototype = RealDate.prototype;
  VDate.now = Date.now;
  VDate.parse = RealDate.parse;
  VDate.UTC = RealDate.UTC;
  w.Date = VDate;

  w.requestAnimationFrame = (cb) => {
    if (!frozen) return real.raf(cb);
    const id = next++;
    frames.set(id, cb);
    return id;
  };
  w.cancelAnimationFrame = (id) => (frames.delete(id) ? undefined : real.caf(id));
  const timer = (every) => (cb, ms, ...args) => {
    if (!frozen) return (every ? real.setInterval : real.setTimeout)(cb, ms, ...args);
    const id = next++;
    const d = Math.max(every ? 1 : 0, Number(ms) || 0);
    timers.set(id, { at: t + d, every: every ? d : 0, cb, args });
    return id;
  };
  w.setTimeout = timer(false);
  w.setInterval = timer(true);
  w.clearTimeout = (id) => (timers.delete(id) ? undefined : real.clearTimeout(id));
  w.clearInterval = (id) => (timers.delete(id) ? undefined : real.clearInterval(id));

  const seek = () => {
    for (const a of document.getAnimations()) {
      let s = anims.get(a);
      if (!s) {
        s = [Number(a.currentTime) || 0, t];
        anims.set(a, s);
        try {
          a.pause();
        } catch {
          continue;
        }
      }
      try {
        a.currentTime = s[0] + (t - s[1]);
      } catch {
        /* an animation that cannot be moved */
      }
    }
  };

  const run = (f, ...args) => {
    try {
      typeof f === "function" ? f(...args) : (0, eval)(String(f));
    } catch (e) {
      console.error(e);
    }
  };

  w.__vicentClock = {
    freeze() {
      if (frozen) return;
      t = real.now();
      dateAt0 = real.dateNow() - t;
      frozen = true;
      seek();
    },
    // step moves time by ms, runs what was due, and resolves once the
    // browser has painted the result.
    step(ms) {
      const end = t + ms;
      for (;;) {
        let due = null;
        for (const [id, x] of timers) if (x.at <= end && (!due || x.at < due[1].at)) due = [id, x];
        if (!due) break;
        const [id, x] = due;
        t = Math.max(t, x.at);
        if (x.every) x.at += x.every;
        else timers.delete(id);
        run(x.cb, ...x.args);
      }
      t = end;
      const now = [...frames];
      frames.clear();
      for (const [, cb] of now) run(cb, t);
      seek();
      return new Promise((r) => real.raf(() => real.raf(() => r(true))));
    },
  };
})();

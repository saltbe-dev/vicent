// Vicent's watch (internal/preview/preview.go puts it into every page shown
// in a frame, before the page's own scripts). It notices when a screen did
// not come up as a screen: an error the dev server drew over it, an empty
// page, a request for data that failed, the app sending the person to its
// sign-in. It changes nothing in the page and tells only the frame's
// parent, when the parent asks ({vicentWatch: "report"}); what it tells is
// read as data by Vicent, never trusted.
(function () {
  "use strict";
  var win = window;
  if (win.parent === win) return;
  try {
    if (win.__vicentWatch) return;
    Object.defineProperty(win, "__vicentWatch", { value: true });
  } catch (e) {
    return;
  }
  var first = location.pathname + location.search;
  var errors = [];
  var failed = [];
  var samples = [];
  var ui = null;
  var last = "";
  var timer = 0;

  function cut(s, n) {
    s = String(s == null ? "" : s);
    return s.length > n ? s.slice(0, n - 1) + "…" : s;
  }
  function schedule(ms) {
    if (timer) return;
    timer = setTimeout(function () {
      timer = 0;
      report();
    }, ms || 600);
  }
  function add(list, item, max) {
    var key = JSON.stringify(item);
    for (var i = 0; i < list.length; i++) if (JSON.stringify(list[i]) === key) return;
    if (list.length < max) list.push(item);
    schedule();
  }
  // A request's address as a person would say it: its path here, or its
  // host and path when it goes elsewhere. Never the query's values.
  function where(u) {
    try {
      var url = new URL(String(u), location.href);
      var q = url.search ? "?…" : "";
      return cut((url.origin === location.origin ? "" : url.origin) + url.pathname + q, 200);
    } catch (e) {
      return cut(u, 200);
    }
  }
  function asset(u) {
    return /\.(js|mjs|css|map|png|jpe?g|gif|svg|webp|avif|ico|woff2?|ttf|otf|mp4|webm)(\?|$)/i.test(String(u)) || /\/(@vite|@id|@fs|_next\/static|__vicent|node_modules)\//.test(String(u));
  }
  function seen(method, u, status, sample) {
    if (sample) add(samples, cut(String(method || "GET").toUpperCase(), 8) + " " + where(u), 20);
    else if ((status >= 400 || status === 0) && !asset(u)) add(failed, { method: cut(String(method || "GET").toUpperCase(), 8), url: where(u), status: status }, 12);
  }

  win.addEventListener(
    "error",
    function (e) {
      if (e && e.message) add(errors, cut(e.message, 300), 5);
    },
    true,
  );
  win.addEventListener("unhandledrejection", function (e) {
    var r = e && e.reason;
    add(errors, cut((r && r.message) || r, 300), 5);
  });

  var realFetch = win.fetch;
  if (typeof realFetch === "function") {
    win.fetch = function (input, init) {
      var method = (init && init.method) || (input && input.method) || "GET";
      var u = input && input.url ? input.url : input;
      return realFetch.apply(this, arguments).then(
        function (res) {
          try {
            seen(method, u, res.status, !!res.headers.get("X-Vicent-Sample"));
          } catch (e) {
            /* not ours to break */
          }
          return res;
        },
        function (err) {
          if (!err || err.name !== "AbortError") seen(method, u, 0, false);
          throw err;
        },
      );
    };
  }
  var X = win.XMLHttpRequest;
  if (X && X.prototype) {
    var open = X.prototype.open;
    X.prototype.open = function (method, u) {
      var x = this;
      x.addEventListener("loadend", function () {
        var sample = false;
        try {
          sample = !!x.getResponseHeader("X-Vicent-Sample");
        } catch (e) {
          /* another origin */
        }
        seen(method, u, x.status, sample);
      });
      return open.apply(this, arguments);
    };
  }

  // The file Vite's error is about: its "file" line, or "from <file>" in
  // the message ("" when it does not say).
  function failedFile(v, msg) {
    var f = v.shadowRoot && v.shadowRoot.querySelector(".file");
    var t = String((f && f.textContent) || "").trim().replace(/:\d+(:\d+)?$/, "");
    if (!t) {
      var mm = /\bfrom ["']([^"']+)["']/.exec(msg);
      t = mm ? mm[1] : "";
    }
    return t.replace(/\\/g, "/").replace(/\?.*$/, "");
  }
  // Whether this page loaded the file that failed (it cannot tell: yes).
  function mine(v, msg) {
    var file = failedFile(v, msg);
    if (!file) return true;
    var list = [];
    try {
      list = performance.getEntriesByType("resource");
    } catch (e) {
      return true;
    }
    for (var i = 0; i < list.length; i++) {
      var path = "";
      try {
        var u = new URL(list[i].name);
        if (u.origin !== location.origin) continue;
        path = decodeURIComponent(u.pathname);
      } catch (e) {
        continue;
      }
      if (path.length < 2 || path.indexOf("/@") === 0 || path.indexOf("/node_modules/") >= 0) continue;
      var rel = path.replace(/^\/@fs/, "");
      if (file === rel || file.slice(-rel.length) === rel || rel.slice(-file.length - 1) === "/" + file) return true;
    }
    return false;
  }
  function overlay() {
    var v = document.querySelector("vite-error-overlay");
    if (v) {
      var m = v.shadowRoot && v.shadowRoot.querySelector(".message-body, .message");
      // Vite draws an error over every open page, whichever module failed:
      // it is this page's only when this page loaded that module. Else the
      // page is fine: the overlay goes and the page stays live.
      if (!mine(v, (m && m.textContent) || "")) {
        v.remove();
        return "";
      }
      return cut((m && m.textContent) || "The dev server reported an error.", 400);
    }
    var portals = document.querySelectorAll("nextjs-portal");
    for (var i = 0; i < portals.length; i++) {
      var root = portals[i].shadowRoot;
      var d = root && root.querySelector("[data-nextjs-dialog], [data-nextjs-error-overlay-dialog], .error-overlay-dialog-container, [role=dialog]");
      if (d) {
        var t = d.querySelector("#nextjs__container_errors_desc, [data-nextjs-dialog-header] p, .nextjs__container_errors_desc, p");
        return cut((t && t.textContent) || d.textContent || "The dev server reported an error.", 400);
      }
    }
    var a = document.querySelector("astro-dev-overlay, astro-error-overlay");
    if (a && a.tagName.toLowerCase() === "astro-error-overlay") return cut((a.shadowRoot && a.shadowRoot.textContent) || "The dev server reported an error.", 400);
    return "";
  }
  function words() {
    var b = document.body;
    return b ? String(b.innerText || b.textContent || "").replace(/\s+/g, " ").trim() : "";
  }
  function blank(text) {
    if (text) return false;
    var all = document.querySelectorAll("img, svg, canvas, video, iframe, input, button, select, textarea");
    for (var i = 0; i < all.length && i < 200; i++) {
      var r = all[i].getBoundingClientRect();
      if (r.width > 4 && r.height > 4) return false;
    }
    return true;
  }
  function look() {
    var text = words();
    var page = "";
    if (/^(application error|internal server error|unhandled runtime error|server error|404\b|500\b|this page could not be found|cannot (get|post) \/|not found$|error:)/i.test(text) && text.length < 2000) page = cut(text, 300);
    return {
      first: cut(first, 300),
      path: cut(location.pathname + location.search, 300),
      state: document.readyState,
      overlay: overlay(),
      page: page,
      blank: document.readyState === "complete" && blank(text),
      errors: errors,
      failed: failed,
      samples: samples,
    };
  }
  function report() {
    if (!ui) return;
    var r = look();
    var s = JSON.stringify(r);
    if (s === last) return;
    last = s;
    try {
      win.parent.postMessage({ vicentWatch: r }, ui);
    } catch (e) {
      /* the parent went away */
    }
  }
  win.addEventListener("message", function (e) {
    if (e.source !== win.parent || !e.data || e.data.vicentWatch !== "report") return;
    ui = e.origin;
    last = "";
    report();
  });
  win.addEventListener("load", function () {
    schedule(300);
    setTimeout(report, 2500);
    setTimeout(report, 7000);
  });
  try {
    new MutationObserver(function () {
      schedule(700);
    }).observe(document.documentElement, { childList: true, subtree: true });
  } catch (e) {
    /* an old browser */
  }
})();

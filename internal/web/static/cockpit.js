/* cc-cockpit web page. Shows the live Claude Code sessions per preset and lets you set a
 * priority, give a name and jump to a session. It polls GET /state of `cockpit web`.
 *
 * Mount: every element with data-cc-cockpit. data-helper is the base URL of the API; empty or
 * missing means the same origin. Plain JS, no build step, no external requests. */
(function () {
  "use strict";

  var POLL_MS = 2000;
  var MAX_AGENTS = 3;
  var ERROR_MS = 8000;
  var NOTICE_MS = 8000;
  var IDLE_HOURS = 4;    // default: a your-turn session idle for less than this still "needs you"; older ones are just idle (0: never idle)
  var IDLE_AFTER_KEY = "cc-cockpit-idle-after";
  var IDLE_CHOICES = [[1, "1h"], [4, "4h"], [12, "12h"], [24, "24h"], [0, "never"]];
  var FLASH_MS = 2000;   // a row whose state changed is highlighted this long
  var ARM_RETRIES = 3;   // retries of an armed resume the server answers "moments ago" to
  var MAX_FOLDERS = 8;   // folders of a launch, as the server checks
  var MAX_PROMPT = 4000; // characters, as the server checks

  // shq quotes a word for a POSIX shell, for the command preview.
  function shq(s) { return /^[A-Za-z0-9_\-.\/=:@,+%]+$/.test(s) ? s : "'" + s.replace(/'/g, "'\\''") + "'"; }
  var STATE_WORD = {
    waiting: ["●", "blocked"],
    idle: ["→", "your turn"],
    background: ["◷", "bg tasks"],
    busy: ["…", "busy"],
    unknown: ["?", "unknown"]
  };

  var VIEW_KEY = "cc-cockpit-view";
  var AMBIGUOUS = "ambiguous";
  var OTHER = "repo:";   // sessions outside /workspaces: cannot be ordered or targeted
  var TASKS_KEY = "cc-cockpit-tasks-open";
  var IDLE_KEY = "cc-cockpit-idle-open";
  var WARN_KEY = "cc-cockpit-warnings-open";
  var DUE_SOON_DAYS = 7;   // a task counts as "due" in the tasks toggle from this many days before its deadline
  var instances = [];

  // The units whose task list is open, remembered per browser. Never throws.
  function loadOpenTasks() {
    try {
      var o = JSON.parse(localStorage.getItem(TASKS_KEY));
      return o && typeof o === "object" && !Array.isArray(o) ? o : {};
    } catch (e) { return {}; }
  }

  function saveOpenTasks(o) {
    try { localStorage.setItem(TASKS_KEY, JSON.stringify(o)); } catch (e) { /* storage blocked: the choice lasts for this page only */ }
  }

  function loadWarnOpen() {
    try { return localStorage.getItem(WARN_KEY) === "1"; } catch (e) { return false; }
  }

  function saveWarnOpen(on) {
    try { localStorage.setItem(WARN_KEY, on ? "1" : "0"); } catch (e) { /* storage blocked: the choice lasts for this page only */ }
  }

  // The folders and flags of the last New session started outside a unit (a unit keeps its own
  // `launch` on the server), remembered per browser. Never throws.
  var LAST_KEY = "cc-cockpit-last-launch";

  function loadLastLaunch() {
    try {
      var o = JSON.parse(localStorage.getItem(LAST_KEY));
      return o && Array.isArray(o.folders) && Array.isArray(o.flags) ? o : null;
    } catch (e) { return null; }
  }

  function saveLastLaunch(folders, flags) {
    try { localStorage.setItem(LAST_KEY, JSON.stringify({ folders: folders, flags: flags })); } catch (e) { /* storage blocked */ }
  }

  // Days until a deadline (negative: overdue), or null without one.
  function dueDays(iso) {
    var p = /^(\d{4})-(\d\d)-(\d\d)$/.exec(iso || "");
    if (!p) return null;
    var now = new Date();
    var t0 = new Date(now.getFullYear(), now.getMonth(), now.getDate());
    return Math.round((new Date(+p[1], +p[2] - 1, +p[3]) - t0) / 86400000);
  }

  function loadView() {
    try { return localStorage.getItem(VIEW_KEY) === "presets" ? "presets" : "units"; } catch (e) { return "units"; }
  }

  function loadIdleOpen() {
    try { return localStorage.getItem(IDLE_KEY) === "1"; } catch (e) { return false; }
  }

  function saveIdleOpen(on) {
    try { localStorage.setItem(IDLE_KEY, on ? "1" : "0"); } catch (e) { /* storage blocked: the choice lasts for this page only */ }
  }

  // The tab title gets "(N) " in front while N sessions are blocked. The prefix is recomputed from
  // the title as found, so a title another script sets (page navigation) stays the base.
  function REDUCED() {
    try { return !!(window.matchMedia && window.matchMedia("(prefers-reduced-motion: reduce)").matches); } catch (e) { return false; }
  }

  var titlePrefix = "";
  function setTitleCount(n) {
    var cur = document.title;
    // (The browser trims a title that is only the prefix.)
    var base = cur;
    if (titlePrefix && cur.indexOf(titlePrefix) === 0) base = cur.slice(titlePrefix.length);
    else if (titlePrefix && cur === titlePrefix.trim()) base = "";
    var pre = n > 0 ? "(" + n + ") " : "";
    if (cur !== pre + base) document.title = pre + base;
    titlePrefix = pre;
  }

  // The per-browser "idle after" choice in hours (0: never), or null. Never throws.
  function loadIdleAfter() {
    try {
      var v = localStorage.getItem(IDLE_AFTER_KEY);
      if (v === null) return null;
      var n = parseFloat(v);
      return n >= 0 ? n : null;
    } catch (e) { return null; }
  }

  function saveIdleAfter(h) {
    try { localStorage.setItem(IDLE_AFTER_KEY, String(h)); } catch (e) { /* storage blocked: the choice lasts for this page only */ }
  }

  // isFresh: a your-turn session that went idle less than `hours` ago (or of unknown age); 0 hours: always.
  function isFresh(s, hours) {
    if (!(hours > 0)) return true;
    var t = Date.parse(s.since || "");
    return isNaN(t) || Date.now() - t < hours * 3600000;
  }

  // needKind: "blocked" (waiting), "fresh" (your turn, recent), "old" (idle for long) or "" (not waiting for the user).
  function needKind(s, hours) {
    if (s.status === "waiting") return "blocked";
    if (s.status === "idle") return isFresh(s, hours) ? "fresh" : "old";
    return "";
  }

  function saveView(v) {
    try { localStorage.setItem(VIEW_KEY, v); } catch (e) { /* storage blocked: the choice lasts for this page only */ }
  }

  // today as YYYY-MM-DD in local time, to compare with task due dates.
  function today() {
    var d = new Date();
    function z(n) { return (n < 10 ? "0" : "") + n; }
    return d.getFullYear() + "-" + z(d.getMonth() + 1) + "-" + z(d.getDate());
  }

  function el(tag, cls, text) {
    var e = document.createElement(tag);
    if (cls) e.className = cls;
    if (text != null) e.textContent = text;
    return e;
  }

  // elapsed turns an ISO time into "4m", "2h", "3d" (seconds under a minute).
  function elapsed(iso) {
    var t = Date.parse(iso);
    if (!iso || isNaN(t)) return "";
    var s = Math.max(0, Math.floor((Date.now() - t) / 1000));
    if (s < 60) return s + "s";
    var m = Math.floor(s / 60);
    if (m < 60) return m + "m";
    var h = Math.floor(m / 60);
    if (h < 48) return h + "h";
    return Math.floor(h / 24) + "d";
  }

  function ktok(n) {
    return n >= 1000 ? Math.round(n / 1000) + "k" : "" + n;
  }

  function kctx(n) {
    return n ? ktok(n) + " ctx" : "";
  }

  // money is an estimated price, "" without one.
  function money(cost) {
    return cost ? "≈$" + Number(cost).toFixed(2) : "";
  }

  // coldExpired: a big session whose prompt cache ran out. c: {at, large, cost, context} of an
  // ended session, from the server, or of a live one (liveCache).
  function coldExpired(c) {
    return !!c && !!c.large && Date.parse(c.at) <= Date.now();
  }

  // liveCache: a live session has a cold mark only when it is big.
  function liveCache(s) {
    return s.cold ? { at: s.cold.at, cost: s.cold.cost, context: s.context, large: true } : null;
  }

  // coldMark says when a big session's prompt cache runs out ({at, cost} from the server): a
  // warning in the last 20 minutes, while compacting is still cheap, then what the next prompt
  // costs extra. null: nothing to say yet.
  var COLD_SOON_MS = 20 * 60 * 1000;
  function coldMark(at, cost, now) {
    var left = Date.parse(at) - now;
    if (isNaN(left) || left > COLD_SOON_MS) return null;
    var usd = money(cost);
    if (left > 0) return {
      soon: true,
      text: "cold in " + Math.ceil(left / 60000) + "m",
      title: "The prompt cache runs out soon. Stopping for now? Run /compact or save with /cu:update first: " +
        "after that the next prompt loads the whole context again" + (usd ? " (" + usd + ")" : "") + "."
    };
    return {
      soon: false,
      text: "cold" + (usd ? " " + usd : ""),
      title: "The prompt cache ran out: the next prompt loads the whole context again" + (usd ? " (" + usd + ")" : "") +
        ", /compact included. Click to start a new session instead."
    };
  }

  // Once expired the mark is a button (Start fresh); while it counts down it is only text.
  function paintCold(n) {
    var m = coldMark(n.getAttribute("data-cold-at"), Number(n.getAttribute("data-cold-cost")), Date.now());
    var txt = m ? m.text : "";
    var expired = !!m && !m.soon;
    var b = n.firstElementChild, to = b || n;
    n.hidden = !m;
    if (expired && !b) {
      n.textContent = "";
      to = el("button", "cc-cold-btn");
      to.type = "button";
      to.setAttribute("data-ctl", "cold:" + n.getAttribute("data-id"));
      n.appendChild(to);
    } else if (!expired && b) {
      n.textContent = "";
      to = n;
    }
    if (to.textContent !== txt) to.textContent = txt;
    if (to !== n) to.setAttribute("aria-label", txt + ": start a new session instead");
    n.title = m ? m.title : "";
    n.classList.toggle("is-soon", !!m && m.soon);
  }

  function isTyping(t) {
    if (!t || !t.tagName) return false;
    var n = t.tagName.toLowerCase();
    return n === "input" || n === "textarea" || n === "select" || t.isContentEditable === true;
  }

  function Cockpit(root) {
    this.root = root;
    this.base = (root.getAttribute("data-helper") || "").replace(/\/+$/, "");
    // The server counts a session as ended 90 s after it left the feed (history.EndedAfter), or at
    // once when the feed confirmed its end (recent[].confirmed); the attributes let a test use short times.
    var ms = function (name, dflt) { var v = parseInt(root.getAttribute(name), 10); return v >= 0 ? v : dflt; };
    this.endedAfter = ms("data-ended-after-ms", 90000);
    this.resumeMargin = ms("data-resume-margin-ms", 5000);
    this.resumeRetry = ms("data-resume-retry-ms", 10000);
    // A restart (armed while live) needs no 90 s: the session must stay out of the feed this long.
    this.restartWait = ms("data-restart-wait-ms", 3000);
    this.armed = null;        // a resume waiting for its session to end: {id, title, body, phase, until, tries}
    this.armTimer = 0;
    this.state = null;        // last /state
    this.problem = "";        // "cockpit web not reachable" and the like
    this.lastOk = null;       // Date of the last state that arrived: shown while the cockpit is down
    this.warnOpen = loadWarnOpen();   // the warnings list is expanded
    this.selected = "";       // session id
    this.menuId = "";         // session whose priority menu is open
    this.editId = "";         // session being renamed
    this.editValue = "";
    this.errors = {};         // session id -> {text, until}
    this.openAgents = {};     // session id -> true when its agent list is expanded
    this.rows = {};           // session id -> row element of the last render
    this.needIdx = 0;         // next stop of the summary's Needs you button
    this.blockIdx = 0;        // next stop of the blocked button
    // Hours after which a your-turn session counts as idle: the browser's choice, else the mount's, else 4; 0 is never.
    var attrH = parseFloat(root.getAttribute("data-idle-after-hours"));
    this.idleDefault = attrH >= 0 ? attrH : IDLE_HOURS;
    this.idleAfter = loadIdleAfter();
    this.idleOpen = loadIdleOpen();   // the inbox view's collapsed "Idle" section is open
    this.prevState = null;    // session id -> state key of the last render, for the change highlight
    this.flash = {};          // session id -> time its row was highlighted
    this.view = loadView();   // "units" | "presets"; units only apply when /state has them
    this.drafts = {};                   // New session drafts by target (see draftKey): {name, prompt}
    this.openTasks = loadOpenTasks();   // unit key -> true when its task list is shown
    this.doneTasks = {};                 // unit key -> tasks ticked on this page, until reload (untick reopens)
    this.openIdle = {};       // unit key -> true when a unit without sessions was opened from the "No live sessions" line
    this.parkedOpen = false;
    this.archivedOpen = false;
    this.lock = null;         // "menu" | "input" | "drag": no re-render while set (dirty marks one held back)
    this.dirty = false;
    this.activeEl = null;     // the open menu or inline form
    this.activeHost = null;
    this.activeCtl = null;    // data-ctl of the control that opened it
    this.swapping = false;
    this.focusKey = null;     // data-ctl of the control to focus after the next render
    this.dragKey = null;
    this.sig = "";
    this.seq = 0;
    this.applied = 0;
    this.timer = null;
    this.inflight = false;
    this.dlg = null;          // the open dialog: {kind: "new"|"presets", ...}
    this.pdata = null;        // last GET /presets body
    this.noticeText = null;   // {text, until}
    this.prevFocus = null;    // what had focus before a dialog opened

    var self0 = this;
    root.textContent = "";
    root.classList.add("cc-cockpit");
    root.setAttribute("data-cc-ready", "1");
    this.head = el("div", "cc-head");
    this.sum = el("div", "cc-sum");
    this.sum.setAttribute("role", "status");
    this.actions = el("div", "cc-actions");
    this.toggle = el("div", "cc-seg");
    this.toggle.setAttribute("role", "group");
    this.toggle.setAttribute("aria-label", "View");
    this.toggle.hidden = true;
    [["units", "Context units"], ["presets", "Inbox"]].forEach(function (v) {
      var b = el("button", "cc-seg-btn", v[1]);
      b.type = "button";
      b.setAttribute("data-view", v[0]);
      b.addEventListener("click", function () {
        if (self0.view === v[0]) return;
        self0.closeLock(false, true);
        self0.view = v[0];
        saveView(v[0]);
        self0.menuId = "";
        self0.render();
      });
      self0.toggle.appendChild(b);
    });
    this.actions.appendChild(this.toggle);
    this.actions.appendChild(this.headButton("New session", "n", function () { self0.openDialog("new"); }));
    this.actions.appendChild(this.headButton("Edit presets", "e", function () { self0.openDialog("presets"); }));
    this.actions.appendChild(this.headButton("Keys", "?", function () { self0.openDialog("keys"); }));
    this.head.appendChild(this.sum);
    this.head.appendChild(this.actions);
    // Notices and the armed-restart line sit in a toast area fixed at the bottom of the viewport.
    this.toasts = el("div", "cc-toasts");
    this.notice = el("div", "cc-notice");
    this.notice.setAttribute("role", "status");
    this.notice.setAttribute("aria-live", "polite");
    this.notice.hidden = true;
    this.body = el("div", "cc-body");
    root.appendChild(this.head);
    this.armEl = el("div", "cc-arm");
    this.armEl.setAttribute("role", "status");
    this.armEl.setAttribute("aria-live", "polite");
    this.armEl.hidden = true;
    this.toasts.appendChild(this.armEl);
    this.toasts.appendChild(this.notice);
    root.appendChild(this.toasts);
    root.appendChild(this.body);
    this.render();

    var self = this;
    if (window.MutationObserver) {
      this.attrObs = new MutationObserver(function () { self.render(); });
      this.attrObs.observe(root, { attributes: true, attributeFilter: ["data-hide-kinds", "data-units-base"] });
    }
    root.addEventListener("click", function (e) { self.onClick(e); });
    // A press on a control must not change the selection before the click: the old selected row
    // loses its meta line, the rows shift and the mouse-up lands on something else.
    root.addEventListener("mousedown", function () { self.pointer = true; }, true);
    document.addEventListener("mouseup", function () {
      setTimeout(function () {
        self.pointer = false;
        // The click is over: a control pressed inside an unselected row selects that row now.
        var a = document.activeElement;
        var row = a && root.contains(a) && a.closest ? a.closest(".cc-row") : null;
        if (row && row.getAttribute("data-id") !== self.selected) {
          self.selected = row.getAttribute("data-id");
          self.markSelected(false);
        }
      }, 400);
    }, true);
    root.addEventListener("focusin", function (e) {
      if (self.pointer) return;
      var row = e.target.closest ? e.target.closest(".cc-row") : null;
      if (row && row.getAttribute("data-id") !== self.selected) {
        self.selected = row.getAttribute("data-id");
        self.markSelected(false);
      }
    });
    document.addEventListener("click", function (e) {
      if (self.menuId && !(e.target.closest && e.target.closest(".cc-menu, .cc-badge"))) {
        self.menuId = "";
        self.render();
      }
    }, true);
    this.onDown = function (e) { self.docDown(e); };
    document.addEventListener("mousedown", this.onDown, true);
    this.poll();
    this.clock = setInterval(function () { self.tick(); }, 1000);
  }

  var P = Cockpit.prototype;

  // destroy stops the timers of a mount that left the document. The element may come back
  // later (instant navigation); it then mounts afresh.
  P.destroy = function () {
    this.dead = true;
    setTitleCount(0);
    if (this.attrObs) this.attrObs.disconnect();
    if (this.onDown) document.removeEventListener("mousedown", this.onDown, true);
    clearTimeout(this.timer);
    clearInterval(this.clock);
    this.root.removeAttribute("data-cc-ready");
  };

  P.headButton = function (label, hot, fn) {
    var b = el("button", "cc-btn", label + " ");
    b.type = "button";
    b.appendChild(el("kbd", "cc-kbd", hot));
    b.title = label + " (" + hot + ")";
    b.addEventListener("click", fn);
    return b;
  };

  // ---- network ---------------------------------------------------------------

  P.url = function (path) { return this.base + path; };

  // sigOf: the state without its clock, to skip a render when nothing changed (a render would
  // replace the control under the pointer between mousedown and click).
  function sigOf(st) {
    var c = Object.assign({}, st);
    delete c.generatedAt;
    return JSON.stringify(c);
  }

  P.apply = function (st, seq) {
    if (seq < this.applied) return;
    this.applied = seq;
    this.state = st;
    this.lastOk = new Date();
    this.trackChanges();
    var dl = this.dlg;
    if (dl && dl.resume && dl.refs) {
      var live = this.isLive(dl.resume.id);
      if (live !== dl.resumeLive) { dl.resumeLive = live; this.renderDialog(); }
    }
    this.armStep();
    var had = !!this.problem;
    this.problem = "";
    var sig = sigOf(st);
    if (sig === this.sig && !had && !this.dirty) return;
    this.sig = sig;
    this.render();
  };

  // allSessions lists every session of the state, in whatever view.
  P.allSessions = function () {
    var st = this.state || {}, u = st.units, out = [];
    function add(g) { (g.sessions || []).forEach(function (s) { out.push(s); }); }
    if (u) (u.groups || []).concat(u.parked || []).forEach(add);
    (st.groups || []).forEach(add);
    return out;
  };

  // trackChanges notes sessions whose state (or blocked reason) changed since the last state, so
  // their rows light up for FLASH_MS. The first state only sets the baseline.
  P.trackChanges = function () {
    var cur = {};
    this.allSessions().forEach(function (s) { cur[s.id] = s.status + "|" + (s.status === "waiting" ? s.waitingFor || "" : ""); });
    var prev = this.prevState;
    this.prevState = cur;
    if (!prev) return;
    var now = Date.now();
    for (var id in cur) if (prev[id] !== undefined && prev[id] !== cur[id]) this.flash[id] = now;
    for (var f in this.flash) if (now - this.flash[f] > FLASH_MS) delete this.flash[f];
  };

  P.fail = function (seq) {
    if (seq < this.applied) return;
    this.applied = seq;
    this.problem = "cockpit web not reachable" + (this.base ? " at " + this.base : "");
    this.sig = "";
    this.render();
  };

  P.poll = function () {
    var self = this;
    if (this.dead) return;
    clearTimeout(this.timer);
    if (document.hidden) {
      this.timer = setTimeout(function () { self.poll(); }, POLL_MS);
      return;
    }
    if (this.inflight) return;
    this.inflight = true;
    var seq = ++this.seq;
    fetch(this.url("/state"), { cache: "no-store" })
      .then(function (r) {
        if (!r.ok) throw new Error("HTTP " + r.status);
        return r.json();
      })
      .then(function (st) { self.apply(st, seq); }, function () { self.fail(seq); })
      .then(function () {
        self.inflight = false;
        if (self.dead) return;
        self.timer = setTimeout(function () { self.poll(); }, POLL_MS);
      });
  };

  // post sends one API call. It resolves to the parsed answer, or to {ok:false, reason} when
  // the server cannot be reached. A returned state is applied at once.
  P.post = function (path, body) {
    var self = this;
    return fetch(this.url(path), {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body)
    }).then(function (r) {
      return r.json().catch(function () { return { ok: false, reason: "HTTP " + r.status }; });
    }).then(function (j) {
      if (j && j.state) self.apply(j.state, ++self.seq);
      return j || { ok: false, reason: "empty answer" };
    }, function () {
      return { ok: false, reason: "cockpit web not reachable" };
    });
  };

  P.setError = function (id, text) {
    this.errors[id] = { text: text, until: Date.now() + ERROR_MS };
    this.render();
  };

  P.go = function (id) {
    var self = this;
    this.post("/go", { id: id }).then(function (j) {
      if (j.ok) { delete self.errors[id]; self.render(); }
      else self.setError(id, "Cannot go there: " + (j.reason || "unknown reason"));
    });
  };

  P.setPriority = function (id, n) {
    var self = this;
    this.menuId = "";
    this.post("/priority", { id: id, priority: n }).then(function (j) {
      if (!j.ok) self.setError(id, "Priority not saved: " + (j.reason || "unknown reason"));
      else self.render();
    });
    this.render();
  };

  P.saveName = function (id, name) {
    var self = this;
    this.editId = "";
    this.post("/name", { id: id, name: name }).then(function (j) {
      if (!j.ok) self.setError(id, "Name not saved: " + (j.reason || "unknown reason"));
      else self.render();
    });
    this.render();
  };

  // ---- selection and keys ----------------------------------------------------

  // unitsOn: the Context units view is showing (units configured and chosen).
  P.unitsOn = function () {
    return !!(this.state && this.state.units) && this.view === "units";
  };

  // hideKinds: unit kinds the host page asks to hide (data-hide-kinds="coaching,...").
  P.hideKinds = function () {
    return (this.root.getAttribute("data-hide-kinds") || "").split(",").map(function (k) {
      return k.trim().toLowerCase();
    }).filter(Boolean);
  };

  P.shown = function (g) {
    return this.hideKinds().indexOf(String(g.kind || "").toLowerCase()) < 0;
  };

  P.unitGroups = function () {
    var self = this;
    return ((this.state && this.state.units && this.state.units.groups) || []).filter(function (g) { return self.shown(g); });
  };

  P.unitArchived = function () {
    var self = this;
    return ((this.state && this.state.units && this.state.units.archived) || []).filter(function (g) { return self.shown(g); });
  };

  P.unitParked = function () {
    var self = this;
    return ((this.state && this.state.units && this.state.units.parked) || []).filter(function (g) { return self.shown(g); });
  };

  // needsYou without the sessions of hidden units.
  P.unitNeeds = function () {
    var u = (this.state && this.state.units) || {};
    var hidden = {};
    var self = this;
    (u.groups || []).concat(u.parked || []).forEach(function (g) { if (!self.shown(g)) hidden[g.key] = true; });
    return (u.needsYou || []).filter(function (s) { return !hidden[s.unit]; });
  };

  // hiddenIds: the sessions of units of hidden kinds; they stay hidden in the Presets
  // view and in the counts too. null when nothing is hidden.
  P.hiddenIds = function () {
    var u = this.state && this.state.units;
    if (!u || !this.hideKinds().length) return null;
    var self = this, ids = {};
    (u.groups || []).concat(u.parked || []).forEach(function (g) {
      if (!self.shown(g)) (g.sessions || []).forEach(function (s) { ids[s.id] = true; });
    });
    return ids;
  };

  // presetGroups: the preset groups without hidden sessions (groups left empty go).
  P.presetGroups = function () {
    var groups = (this.state && this.state.groups) || [];
    var hidden = this.hiddenIds();
    if (!hidden) return groups;
    return groups.map(function (g) {
      return Object.assign({}, g, { sessions: (g.sessions || []).filter(function (s) { return !hidden[s.id]; }) });
    }).filter(function (g) { return g.sessions.length; });
  };

  // counts: the server's counts, or recounted from the visible sessions when kinds are hidden.
  P.counts = function () {
    var st = this.state || {};
    var hidden = this.hiddenIds();
    if (!hidden) return st.counts || {};
    var c = { waiting: 0, idle: 0, background: 0, busy: 0, sessions: 0, p1NeedsYou: 0 };
    this.presetGroups().forEach(function (g) {
      g.sessions.forEach(function (s) {
        c.sessions++;
        if (c[s.status] !== undefined && s.status !== "sessions") c[s.status]++;
        if (s.priority === 1 && (s.status === "waiting" || s.status === "idle")) c.p1NeedsYou++;
      });
    });
    return c;
  };

  // sessions lists the rows the arrow keys walk, in display order. In the units view that is
  // the rows of the groups and of the open Parked section; in the presets view the flat list.
  P.sessions = function () {
    var out = [];
    function add(g) { (g.sessions || []).forEach(function (s) { out.push(s); }); }
    if (this.unitsOn()) {
      this.unitGroups().forEach(add);
      if (this.parkedOpen) this.unitParked().forEach(add);
      return out;
    }
    var sec = this.presetSections();
    return sec.needs.concat(sec.work, this.idleOpen ? sec.idle : []).map(function (x) { return x.s; });
  };

  // stateRank orders the states as internal/order does: waiting, idle, background, busy, the rest.
  function stateRank(status) {
    var r = { waiting: 0, idle: 1, background: 2, busy: 3 }[status];
    return r == null ? 4 : r;
  }

  // presetSections: the Inbox view: "Needs you" (blocked, fresh your turn), "Agents at work" (the
  // rest) and "Idle" (your turn for longer than FRESH_HOURS), each sorted by state, priority (1 first, unset last), then longest in the state.
  P.presetSections = function () {
    var all = [], h = this.idleHours();
    this.presetGroups().forEach(function (g) {
      (g.sessions || []).forEach(function (s) {
        // The preset's name; none for a repo without a preset (the place shows the repo already).
        all.push({ s: s, label: g.auto ? "" : g.name });
      });
    });
    all.sort(function (a, b) {
      var ra = stateRank(a.s.status), rb = stateRank(b.s.status);
      if (ra !== rb) return ra - rb;
      var pa = a.s.priority || 1e9, pb = b.s.priority || 1e9;
      if (pa !== pb) return pa - pb;
      var ta = Date.parse(a.s.since) || 0, tb = Date.parse(b.s.since) || 0;
      if (ta !== tb) return ta - tb;
      return a.s.id < b.s.id ? -1 : a.s.id > b.s.id ? 1 : 0;
    });
    return {
      needs: all.filter(function (x) { var k = needKind(x.s, h); return k === "blocked" || k === "fresh"; }),
      work: all.filter(function (x) { return !needKind(x.s, h); }),
      idle: all.filter(function (x) { return needKind(x.s, h) === "old"; })
    };
  };

  // idleHours: after how many hours a your-turn session counts as idle (0: never).
  P.idleHours = function () { return this.idleAfter !== null ? this.idleAfter : this.idleDefault; };

  function idleLabel(h) {
    for (var i = 0; i < IDLE_CHOICES.length; i++) if (IDLE_CHOICES[i][0] === h) return IDLE_CHOICES[i][1];
    return h + "h";
  }

  // idleMenu opens the "Idle after" choice under the control `ctl`.
  P.idleMenu = function (ctl) {
    var self = this, cur = this.idleHours();
    var entries = [{ heading: true, label: "Idle after" }].concat(IDLE_CHOICES.map(function (c) {
      return { label: (c[0] === cur ? "✓ " : "") + c[1], fn: function () {
        self.idleAfter = c[0];
        saveIdleAfter(c[0]);
        self.closeLock(true, true);
        self.focusKey = ctl;
        self.render();
      } };
    }));
    this.openMenu(this.head, ctl, entries);
  };

  // idleButton: the control that shows the setting and opens the menu.
  P.idleButton = function (ctl, text, title) {
    var self = this;
    var b = this.ctlButton(ctl, text, title, function () {
      if (self.activeCtl === ctl) { self.closeLock(true); return; }
      self.idleMenu(ctl);
    });
    b.className = "cc-link cc-idle-btn";
    return b;
  };

  P.find = function (id) {
    var all = this.sessions();
    for (var i = 0; i < all.length; i++) if (all[i].id === id) return all[i];
    return null;
  };

  // needBuckets sorts the sessions that wait for the user, in the order of the current view:
  // blocked, fresh (your turn, recent) and old (idle for long). The units view takes them from
  // the server's needsYou (parked units left out), the inbox from its own sections.
  P.needBuckets = function () {
    var list;
    if (this.unitsOn()) list = this.unitNeeds();
    else {
      var sec = this.presetSections();
      list = sec.needs.concat(sec.idle).map(function (x) { return x.s; });
    }
    var b = { blocked: [], fresh: [], old: [] };
    var h = this.idleHours();
    list.forEach(function (x) { var k = needKind(x, h); if (k) b[k].push(x); });
    return b;
  };

  // needList: the sessions that need the user now: blocked first, then fresh your turn.
  P.needList = function () {
    var b = this.needBuckets();
    return b.blocked.concat(b.fresh);
  };

  // jumpTo selects and scrolls to the next session of list, cycling with the counter idxKey.
  P.jumpTo = function (list, idxKey) {
    for (var tries = 0; tries < list.length; tries++) {
      var t = list[this[idxKey] % list.length];
      this[idxKey]++;
      if (!this.rows[t.id] && this.unitsOn() && !this.parkedOpen) { this.parkedOpen = true; this.render(); }
      var row = this.rows[t.id];
      if (!row) continue;
      this.selected = t.id;
      this.markSelected(false);
      if (row.scrollIntoView) row.scrollIntoView({ block: "center", behavior: "smooth" });
      row.focus({ preventScroll: true });
      return;
    }
  };

  // jumpNeeds visits the sessions that need you now (blocked first); jumpBlocked only the blocked ones.
  P.jumpNeeds = function () { this.jumpTo(this.needList(), "needIdx"); };
  P.jumpBlocked = function () { this.jumpTo(this.needBuckets().blocked, "blockIdx"); };

  P.move = function (d) {
    var all = this.sessions();
    if (!all.length) return;
    var i = -1;
    for (var k = 0; k < all.length; k++) if (all[k].id === this.selected) i = k;
    i = i < 0 ? (d > 0 ? 0 : all.length - 1) : Math.max(0, Math.min(all.length - 1, i + d));
    this.selected = all[i].id;
    this.markSelected(false);
    if (this.rows[this.selected]) this.reveal(this.rows[this.selected], d);
    // Keep DOM focus with the selection, or a re-render would focus the old row again. Focus on
    // a cockpit control outside the rows (the view toggle, New session after its dialog closed)
    // moves to the row too, or Enter would press that control instead of going to the session.
    var a = document.activeElement;
    if (a && this.root.contains(a) && !isTyping(a) && this.rows[this.selected]) this.rows[this.selected].focus({ preventScroll: true });
  };

  // topInset is how much of the top of the viewport a fixed or sticky host header covers.
  function topInset() {
    var e = document.elementFromPoint ? document.elementFromPoint(window.innerWidth / 2, 1) : null;
    var inset = 0;
    for (; e && e !== document.body && e !== document.documentElement; e = e.parentElement) {
      var pos = getComputedStyle(e).position;
      if (pos === "fixed" || pos === "sticky") {
        var r = e.getBoundingClientRect();
        if (r.top <= 1 && r.bottom < window.innerHeight / 2) inset = Math.max(inset, r.bottom);
      }
    }
    return inset;
  }

  // reveal scrolls the window so a row reached by the keyboard shows, together with what lies
  // between it and the row it came from: moving up shows the unit header and tasks above it,
  // and the first row brings back the top of the page; moving down shows the tasks below it.
  // When that does not fit, only the row itself is brought into view. A host header is kept clear.
  P.reveal = function (row, d) {
    var rows = Array.prototype.slice.call(this.root.querySelectorAll(".cc-row"));
    var i = rows.indexOf(row);
    var r = row.getBoundingClientRect(), vh = window.innerHeight, inset = topInset();
    var top = r.top, bottom = r.bottom;
    // The last row reveals the rest of the cockpit below it (the Parked toggle).
    if (i < 0) { /* not in this render: only the row */ }
    else if (d < 0) top = i > 0 ? rows[i - 1].getBoundingClientRect().bottom : -window.scrollY;
    else if (d > 0) bottom = i < rows.length - 1 ? rows[i + 1].getBoundingClientRect().top : this.root.getBoundingClientRect().bottom;
    if (bottom - top > vh - inset) { top = r.top; bottom = r.bottom; }
    var dy = top < inset ? top - inset : bottom > vh ? bottom - vh : 0;
    if (dy) window.scrollBy(0, dy);
    // A host that scrolls an inner box instead of the window: fall back to the browser's own scroll.
    r = row.getBoundingClientRect();
    if ((r.top < inset || r.bottom > vh) && row.scrollIntoView) row.scrollIntoView({ block: "nearest" });
  };

  P.markSelected = function (scroll) {
    var id = this.selected;
    for (var k in this.rows) {
      var on = k === id;
      this.rows[k].classList.toggle("is-selected", on);
      this.rows[k].setAttribute("aria-selected", on ? "true" : "false");
      if (on && scroll && this.rows[k].scrollIntoView) this.rows[k].scrollIntoView({ block: "nearest" });
    }
  };

  P.visible = function () {
    return document.contains(this.root) && this.root.getClientRects().length > 0;
  };

  // key returns true when the key was handled.
  P.key = function (e) {
    // Ctrl/Cmd+Enter starts from anywhere in the New session form.
    if (this.dlg && this.dlg.kind === "new" && e.key === "Enter" && (e.ctrlKey || e.metaKey) && !e.altKey) {
      // The main button of the form.
      if (this.dlg.fresh) this.startFresh(); else this.startNew();
      return true;
    }
    if (e.ctrlKey || e.metaKey || e.altKey) return false;
    var k = e.key;
    if (this.dlg) return this.dialogKey(e);
    if (this.lock) return this.lockKey(e);
    if (k === "Escape" && this.menuId) { this.menuId = ""; this.render(); return true; }
    if (isTyping(e.target)) return false;
    if (k === "n") { this.openDialog("new"); return true; }
    if (k === "e") { this.openDialog("presets"); return true; }
    if (k === "w") { this.jumpBlocked(); return true; }
    if (k === "?" && !this.menuId) { this.openDialog("keys"); return true; }
    if (k === "v" && !this.menuId) { this.switchView(); return true; }
    var sel = this.find(this.selected);
    if (k === "ArrowDown" || k === "j") { this.move(1); return true; }
    if (k === "ArrowUp" || k === "k") { this.move(-1); return true; }
    if (!sel) return false;
    if (k === "Enter") {
      // A focused button or link keeps its own Enter.
      var t = e.target;
      if (t && t.tagName && /^(button|a)$/i.test(t.tagName)) return false;
      this.go(sel.id);
      return true;
    }
    if (k === "r") { this.startEdit(sel); return true; }
    if (k === "t" && !this.menuId) { this.toggleTasksOf(sel); return true; }
    // In the units view the order of the units is the priority: the digits do nothing.
    if (/^[1-9]$/.test(k) && !this.unitsOn()) { this.setPriority(sel.id, +k); return true; }
    return false;
  };

  // switchView flips between Context units and Inbox, as the toggle does; only when units exist.
  P.switchView = function () {
    if (!(this.state && this.state.units)) return;
    var b = this.toggle.querySelector('.cc-seg-btn:not([data-view="' + this.view + '"])');
    if (b) b.click();
  };

  // toggleTasksOf opens or closes the task list of the unit the selected row belongs to.
  P.toggleTasksOf = function (sel) {
    if (!this.unitsOn()) return;
    var g = this.unitGroups().concat(this.unitParked()).filter(function (g) {
      return (g.sessions || []).some(function (s) { return s.id === sel.id; });
    })[0];
    if (!g || g.auto || !(g.tasks || []).length) return;
    this.setTasksOpen(g.key, !this.openTasks[g.key]);
    this.render();
    this.focusRow(sel.id);
  };

  // cancelEdit leaves the rename field without saving; the focus goes back to the row.
  P.cancelEdit = function (id) {
    this.editId = "";
    this.render();
    if (id) this.focusRow(id);
  };

  P.startEdit = function (s) {
    this.menuId = "";
    this.editId = s.id;
    this.editValue = s.name || "";
    this.selected = s.id;
    this.render();
    var inp = this.root.querySelector(".cc-edit");
    if (inp) { inp.focus(); inp.select(); }
  };

  // ---- clicks ----------------------------------------------------------------

  P.onClick = function (e) {
    var t = e.target;
    if (t.closest(".cc-umenu, .cc-inline")) return;
    var row = t.closest(".cc-row");
    if (!row) return;
    var id = row.getAttribute("data-id");
    var s = this.find(id);
    if (!s) return;
    this.pointer = false;
    this.selected = id;
    this.markSelected(false);
    if (t.closest(".cc-menu")) {
      var b = t.closest("button");
      if (b) this.setPriority(id, +b.getAttribute("data-p"));
      return;
    }
    if (t.closest(".cc-badge")) {
      this.menuId = this.menuId === id ? "" : id;
      this.render();
      return;
    }
    if (t.closest(".cc-ctl")) return;
    if (t.closest(".cc-cold button")) { this.openFresh({ id: id }, s.launch); return; }
    // A near miss of the ⋯ (the strip right of the row's controls) does nothing instead of jumping.
    var strip = row.querySelector(".cc-line > .cc-ctl");
    if (strip) {
      var r = strip.getBoundingClientRect();
      if (e.clientX >= r.left - 12 && e.clientY >= r.top - 8 && e.clientY <= r.bottom + 8) return;
    }
    if (t.closest(".cc-editbox, .cc-agents button")) return;
    if (this.menuId) { this.menuId = ""; this.render(); return; }
    this.go(id);
  };

  // ---- rendering -------------------------------------------------------------

  P.syncToggle = function () {
    var on = !!(this.state && this.state.units);
    this.toggle.hidden = !on;
    var self = this;
    [].forEach.call(this.toggle.querySelectorAll(".cc-seg-btn"), function (b) {
      var cur = b.getAttribute("data-view") === self.view;
      b.setAttribute("aria-pressed", cur ? "true" : "false");
      b.classList.toggle("is-on", cur);
    });
  };

  P.summary = function () {
    var head = this.sum;
    this.syncToggle();
    head.textContent = "";
    this.head.classList.toggle("is-bad", !!this.problem);
    // Old data must not look live: dim the list while the cockpit is down.
    this.body.classList.toggle("is-stale", !!this.problem && !!this.state);
    if (this.problem) {
      var when = this.state && this.lastOk ? " · last update " + pad2(this.lastOk.getHours()) + ":" + pad2(this.lastOk.getMinutes()) : "";
      head.appendChild(el("span", "cc-note", this.problem + when));
      return;
    }
    var st = this.state;
    if (!st) { head.appendChild(el("span", "cc-dim", "Loading…")); return; }
    if (st.feed !== "ok") {
      this.head.classList.add("is-bad");
      // The error already says what failed ("feed not reachable at …", "feed answered 503: …").
      head.appendChild(el("span", "cc-note", st.error || "feed not reachable"));
      // Refused means nothing listens on the feed port: the cc-cockpit-feed container is down, usually because Docker is.
      if (/connection refused|actively refused/i.test(st.error || "")) {
        head.appendChild(el("span", "cc-dim", " · Is Docker running? The feed is the cc-cockpit-feed container."));
      }
      return;
    }
    var c = this.counts();
    var parts = [];
    var self = this;
    // Blocked first, as a button (w); then "Needs you" = blocked + fresh your turn; older idle sessions only as a count.
    var nb = this.needBuckets();
    var blocked = nb.blocked.length;
    setTitleCount(blocked);
    if (blocked) {
      var bb = el("button", "cc-blocked-btn cc-s-waiting", "● " + blocked + " blocked");
      bb.type = "button";
      bb.title = "Jump to the next blocked session (w)";
      bb.addEventListener("click", function () { self.jumpBlocked(); });
      parts.push(["", bb]);
    }
    var nn = blocked + nb.fresh.length;
    var ny = el("button", "cc-needs-btn cc-s-idle", "Needs you " + nn);
    ny.type = "button";
    ny.title = "Jump to the next session that needs you";
    ny.addEventListener("click", function () { self.jumpNeeds(); });
    parts.push(nn ? ["", ny] : ["cc-dim", "Needs you 0"]);
    if (nb.fresh.length) parts.push(["cc-s-idle", "→ " + nb.fresh.length + " your turn"]);
    // The idle count opens the "Idle after" choice; with "never" a dim item keeps it reachable.
    var ih = this.idleHours();
    if (nb.old.length) parts.push(["", this.idleButton("idle-after", nb.old.length + " idle", "Idle after " + idleLabel(ih) + ": change")]);
    else if (ih === 0) parts.push(["", this.idleButton("idle-after", "idle: never", "Your-turn sessions never count as idle: change")]);
    if (c.background) parts.push(["cc-s-background", "◷ " + c.background + " bg tasks"]);
    if (c.busy) parts.push(["cc-s-busy", "… " + c.busy + " busy"]);
    parts.push(["cc-dim", (c.sessions || 0) + (c.sessions === 1 ? " session" : " sessions")]);
    parts.forEach(function (p, i) {
      if (i) head.appendChild(el("span", "cc-sep", " · "));
      head.appendChild(typeof p[1] === "string" ? el("span", p[0], p[1]) : p[1]);
    });
    // Sync status in the summary line; an error gets a line of its own below (with Try again).
    if (this.unitsOn() && st.sync && (!st.sync.error || this.syncRunning(st.sync))) {
      head.appendChild(el("span", "cc-sep", " · "));
      head.appendChild(this.syncInfo(st.sync));
    }
    // The sync error gets one red line with Try again; the other warnings fold into one line.
    if (this.unitsOn() && st.sync && st.sync.error && !this.syncRunning(st.sync)) {
      head.appendChild(this.syncError(st.sync));
    }
    var warns = [];
    if (st.liveness === "unknown") warns.push("Liveness unknown: sessions that have ended may still show.");
    (st.presetErrors || []).forEach(function (m) { warns.push("Presets: " + m); });
    if (this.unitsOn()) {
      ((st.units && st.units.errors) || []).forEach(function (m) { warns.push("Context units: " + m); });
    }
    if (warns.length) head.appendChild(this.warnings(warns));
  };

  function pad2(n) { return n < 10 ? "0" + n : "" + n; }

  // warnings: one collapsible line "3 warnings ▸"; the open state is remembered per browser.
  P.warnings = function (list) {
    var self = this;
    var box = el("div", "cc-warn cc-warns");
    var b = el("button", "cc-link cc-warns-btn", list.length + (list.length === 1 ? " warning " : " warnings ") + (this.warnOpen ? "▾" : "▸"));
    b.type = "button";
    b.setAttribute("data-ctl", "warnings");
    b.setAttribute("aria-expanded", this.warnOpen ? "true" : "false");
    b.addEventListener("click", function () {
      self.warnOpen = !self.warnOpen;
      saveWarnOpen(self.warnOpen);
      self.focusKey = "warnings";
      self.render();
    });
    box.appendChild(b);
    if (this.warnOpen) {
      var ul = el("ul", "cc-warns-list");
      list.forEach(function (m) { ul.appendChild(el("li", "", m)); });
      box.appendChild(ul);
    }
    return box;
  };

  // working: running, busy (older feeds: active) or unknown.
  function isWorking(a) {
    return a.status === "running" || a.status === "busy" || a.status === "active" || a.status === "unknown";
  }

  var STUCK_TITLE = "No activity for over 5 minutes";

  P.agentLine = function (a) {
    var running = isWorking(a);
    var li = el("li", "cc-agent" + (running ? "" : " is-dim"));
    var text = a.type || a.kind || "agent";
    if (a.description) text += a.kind === "teammate" ? " (" + a.description + ")" : " · " + a.description;
    li.appendChild(el("span", "cc-arrow", "↳"));
    var lab = el("span", "cc-agent-text", text);
    lab.title = text;
    li.appendChild(lab);
    li.appendChild(el("span", "cc-dim", " · " + (a.status || "")));
    var from = a.lastActivity || a.since;
    if (running && from) {
      var t = el("span", "cc-dim cc-since", " " + elapsed(from));
      t.setAttribute("data-since", from);
      li.appendChild(t);
    }
    if (a.stuck) {
      var k = el("span", "cc-stuck", "stuck?");
      k.title = STUCK_TITLE;
      li.appendChild(k);
    }
    return li;
  };

  P.agents = function (s) {
    var list = s.agents || [];
    if (!list.length) return null;
    var running = list.filter(isWorking).length;
    var stuck = list.filter(function (a) { return a.stuck; }).length;
    var ul = el("ul", "cc-agents");
    var self = this;
    var open = this.openAgents[s.id];
    if (list.length > MAX_AGENTS && !open) {
      var li = el("li", "cc-agent");
      var b = el("button", "cc-link", "↳ " + running + " working, ");
      if (stuck) {
        var sk = el("span", "cc-stuck", stuck + " stuck?");
        sk.title = STUCK_TITLE;
        b.appendChild(sk);
        b.appendChild(document.createTextNode(", "));
      }
      b.appendChild(document.createTextNode(list.length + " agents"));
      b.type = "button";
      b.addEventListener("click", function () { self.openAgents[s.id] = true; self.render(); });
      li.appendChild(b);
      ul.appendChild(li);
      return ul;
    }
    list.forEach(function (a) { ul.appendChild(self.agentLine(a)); });
    if (list.length > MAX_AGENTS) {
      var li2 = el("li", "cc-agent");
      var c = el("button", "cc-link", "show fewer");
      c.type = "button";
      c.addEventListener("click", function () { delete self.openAgents[s.id]; self.render(); });
      li2.appendChild(c);
      ul.appendChild(li2);
    }
    return ul;
  };

  P.menu = function (s) {
    var m = el("div", "cc-menu");
    m.setAttribute("role", "menu");
    for (var n = 1; n <= 9; n++) {
      var b = el("button", "cc-menu-item" + (n === s.priority ? " is-current" : ""), "P" + n);
      b.type = "button";
      b.setAttribute("role", "menuitem");
      b.setAttribute("data-p", String(n));
      m.appendChild(b);
    }
    return m;
  };

  // row builds one session row, on one line: state, title, place, age, controls. The meta line
  // (Claude's subtitle, model, effort, context, cost) shows on the selected row only (CSS) and
  // as the row's tooltip. opts.units: the units view (no priority badge, shows the task the
  // session was started for); opts.label: the preset name, for the flat Presets view.
  P.row = function (s, opts) {
    var self = this;
    opts = opts || {};
    var nk = needKind(s, this.idleHours());
    var row = el("div", "cc-row cc-st-" + (nk === "old" ? "old" : STATE_WORD[s.status] ? s.status : "unknown") + (opts.units ? " is-units" : ""));
    row.setAttribute("data-id", s.id);
    row.setAttribute("role", "option");
    row.setAttribute("tabindex", "0");
    if (this.flash[s.id] && !REDUCED() && Date.now() - this.flash[s.id] < FLASH_MS) {
      row.classList.add("is-flash");
      row.style.animationDelay = "-" + (Date.now() - this.flash[s.id]) + "ms";
    }
    var bits = [];
    if (s.subtitle) bits.push(s.subtitle);
    var me = [s.model, s.effort].filter(Boolean).join(" ");
    if (me) bits.push(me);
    if (s.context) bits.push(kctx(s.context));
    if (s.cost != null) bits.push("≈$" + Number(s.cost).toFixed(2));
    // The meta line (subtitle, model, context, cost) is the tooltip: the row keeps one height.
    row.title = bits.length ? bits.join(" · ") : "Go to this session";

    var top = el("div", "cc-line");
    if (!opts.units) {
      var badge = el("button", "cc-badge", "P" + (s.priority || "?"));
      badge.type = "button";
      badge.title = "Set priority";
      badge.setAttribute("aria-haspopup", "menu");
      badge.setAttribute("aria-expanded", this.menuId === s.id ? "true" : "false");
      top.appendChild(badge);
    }

    var w = STATE_WORD[s.status] || STATE_WORD.unknown;
    var word = w[1] + (s.status === "background" && s.tasks ? " (" + s.tasks + ")" : "");
    var glyph = w[0];
    if (s.status === "waiting" && s.waitingFor) word = s.waitingFor;   // the reason is the label
    if (nk === "old") { glyph = "○"; word = "idle"; }
    top.appendChild(el("span", "cc-state", glyph + " " + word));

    if (this.editId === s.id) {
      var box = el("span", "cc-editbox");
      var inp = el("input", "cc-edit");
      inp.type = "text";
      inp.value = this.editValue;
      inp.placeholder = "Name (empty gives back Claude's)";
      inp.setAttribute("aria-label", "Session name");
      inp.maxLength = 120;
      inp.addEventListener("input", function () { self.editValue = inp.value; });
      inp.addEventListener("keydown", function (e) {
        if (e.key === "Enter") { e.preventDefault(); self.saveName(s.id, inp.value); self.focusRow(s.id); }
        else if (e.key === "Escape") { e.preventDefault(); self.cancelEdit(s.id); }
      });
      box.appendChild(inp);
      var sv = el("button", "cc-btn cc-btn-primary cc-edit-btn", "Save");
      sv.type = "button";
      sv.setAttribute("data-f", "edit-save");
      sv.addEventListener("click", function (e) { e.stopPropagation(); self.saveName(s.id, inp.value); self.focusRow(s.id); });
      var cn = el("button", "cc-btn cc-edit-btn", "Cancel");
      cn.type = "button";
      cn.setAttribute("data-f", "edit-cancel");
      cn.addEventListener("click", function (e) { e.stopPropagation(); self.cancelEdit(s.id); });
      box.appendChild(sv);
      box.appendChild(cn);
      top.appendChild(box);
    } else {
      var title = el("span", "cc-title", s.title || s.id.slice(0, 8));
      title.title = s.id;
      top.appendChild(title);
    }

    if (opts.label) {
      var ul = el("span", "cc-unit-label", opts.label);
      ul.title = "Preset";
      top.appendChild(ul);
    }
    var place = s.repo || "";
    if (s.worktree && s.worktree !== s.repo) place += " ⎇ " + s.worktree;
    else if (s.branch) place += " ⎇ " + s.branch;
    if (place) top.appendChild(el("span", "cc-place", place));

    var since = el("span", "cc-time cc-since", elapsed(s.since));
    since.setAttribute("data-since", s.since || "");
    top.appendChild(since);
    if (s.cold) {
      var cold = el("span", "cc-cold", "");
      cold.setAttribute("data-id", s.id);
      cold.setAttribute("data-cold-at", s.cold.at);
      cold.setAttribute("data-cold-cost", s.cold.cost == null ? "" : String(s.cold.cost));
      paintCold(cold);
      top.appendChild(cold);
    }
    if (s.copies > 1) {
      var cp = el("span", "cc-stuck cc-copies", s.copies === 2 ? "runs twice" : "runs " + s.copies + " times");
      cp.title = "This conversation runs in " + s.copies + " tabs, which write the same history. Close the one you don't use.";
      top.appendChild(cp);
    }
    if ((s.agents || []).some(function (a) { return a.stuck; })) {
      var rs = el("span", "cc-stuck cc-stuck-row", "stuck?");
      rs.title = STUCK_TITLE;
      top.appendChild(rs);
    }

    if (opts.group && !s.untracked) {
      top.appendChild(this.ctlButton("sess:" + s.id, "⋯", "Move this session or link it to a task", function (b) {
        self.sessionMenu(row, b.getAttribute("data-ctl"), s, opts.group);
      }));
    } else {
      // Without a unit (the Inbox) or untracked: a short menu, so Rename keeps a mouse path.
      top.appendChild(this.ctlButton("sess:" + s.id, "⋯", "Rename or restart this session", function (b) {
        var entries = [{ label: "Rename…", fn: function () { self.closeLock(false, true); self.startEdit(self.find(s.id) || s); } }];
        if (!s.untracked) entries = entries.concat(self.restartEntries(s));
        self.openMenu(row, b.getAttribute("data-ctl"), entries);
      }));
    }
    row.appendChild(top);

    if (opts.units && s.task) {
      var ft = el("div", "cc-for", "for: " + s.task);
      ft.title = s.task;
      row.appendChild(ft);
    }

    var ag = this.agents(s);
    if (ag) row.appendChild(ag);

    var er = this.errors[s.id];
    if (er && er.until > Date.now()) {
      var e = el("div", "cc-error", er.text);
      e.setAttribute("role", "alert");
      row.appendChild(e);
    }
    if (this.menuId === s.id) row.appendChild(this.menu(s));
    return row;
  };

  P.focusRow = function (id) {
    var r = this.rows[id];
    if (r) r.focus();
  };

  // renderPresetGroups: the Presets view as the inbox shows it, a flat list in two sections.
  // Each row carries its preset name as a small label. Returns the ids.
  P.renderPresetGroups = function (frag, rows) {
    var sec = this.presetSections();
    var ids = [];
    var self = this;
    function section(title, list, fold) {
      if (!list.length) return;
      var box = el("section", "cc-flat");
      var h = el("h3", "cc-group", "");
      if (fold) {
        var tb = el("button", "cc-fold", (self.idleOpen ? "▾ " : "▸ ") + title + " (" + list.length + ")");
        tb.type = "button";
        tb.setAttribute("data-ctl", "idle-toggle");
        tb.setAttribute("aria-expanded", self.idleOpen ? "true" : "false");
        tb.addEventListener("click", function () { self.idleOpen = !self.idleOpen; saveIdleOpen(self.idleOpen); self.focusKey = "idle-toggle"; self.render(); });
        h.appendChild(tb);
        h.appendChild(document.createTextNode(" "));
        h.appendChild(self.idleButton("idle-after:inbox", "after " + idleLabel(self.idleHours()), "Idle after " + idleLabel(self.idleHours()) + ": change"));
      } else h.textContent = title + " (" + list.length + ")";
      box.appendChild(h);
      if (fold && !self.idleOpen) { frag.appendChild(box); return; }
      var ul = el("div", "cc-list");
      ul.setAttribute("role", "listbox");
      ul.setAttribute("aria-label", title);
      list.forEach(function (x) {
        var r = self.row(x.s, { label: x.label });
        rows[x.s.id] = r;
        ids.push(x.s.id);
        ul.appendChild(r);
      });
      box.appendChild(ul);
      frag.appendChild(box);
    }
    section("Needs you", sec.needs);
    section("Agents at work", sec.work);
    section("Idle", sec.idle, true);
    if (this.state && this.state.feed === "ok" && !ids.length) {
      frag.appendChild(el("p", "cc-empty", "No live sessions."));
    }
    return ids;
  };

  // sessionList builds a listbox of rows; the first row of a session goes in rows.
  P.sessionList = function (sessions, label, rows, ids, opts) {
    var self = this;
    var list = el("div", "cc-list");
    list.setAttribute("role", "listbox");
    list.setAttribute("aria-label", label);
    sessions.forEach(function (s) {
      var r = self.row(s, { units: true, group: opts && opts.group });
      rows[s.id] = r;
      ids.push(s.id);
      list.appendChild(r);
    });
    return list;
  };

  P.unitHref = function (g) {
    var base = this.root.getAttribute("data-units-base");
    if (!base || g.auto || !g.slug) return "";
    return base + (/\/$/.test(base) ? "" : "/") + encodeURIComponent(g.slug) + "/";
  };

  // taskTags: one small dot per live session linked to the task (coloured by its state, a click goes
  // there), then the owner, waiting on and due tags.
  P.taskTags = function (t, li, g) {
    var self = this, hidden = this.hiddenIds() || {};
    (t.sessions || []).forEach(function (id) {
      if (hidden[id]) return;
      var s = ((g && g.sessions) || []).filter(function (x) { return x.id === id; })[0];
      if (!s) return;
      var w = STATE_WORD[s.status] || STATE_WORD.unknown;
      var title = s.title || s.name || "session";
      var b = el("button", "cc-task-session cc-st-" + (STATE_WORD[s.status] ? s.status : "unknown"));
      b.type = "button";
      b.title = w[1] + ": " + title + " - bring this tab to the front";
      b.setAttribute("aria-label", "Go to the session for this task: " + title + ", " + w[1]);
      b.addEventListener("click", function (e) { e.stopPropagation(); self.go(id); });
      li.appendChild(b);
    });
    li.appendChild(el("span", "cc-task-fill"));
    if (t.owner) li.appendChild(el("span", "cc-tag cc-owner", "(" + t.owner + ")"));
    if (t.waiting) li.appendChild(el("span", "cc-tag cc-wait-on", typeof t.waiting === "string" ? "waiting on " + t.waiting : "waiting"));
    if (t.due) {
      var d = el("span", "cc-tag cc-due" + (t.due < today() ? " is-overdue" : ""), t.due);
      d.title = t.due < today() ? "Overdue" : "Due";
      li.appendChild(d);
    }
  };

  P.taskList = function (g) {
    var self = this;
    var tasks = g.tasks || [];
    var ul = el("ul", "cc-tasks");
    var dragFrom = null;
    tasks.forEach(function (t, i) {
      var li = el("li", "cc-task");
      li.setAttribute("data-task", String(t.line));
      if (tasks.length > 1) {
        var handle = el("span", "cc-handle cc-task-handle", "⠿");
        handle.draggable = true;
        handle.setAttribute("aria-hidden", "true");
        handle.title = "Drag to change the priority";
        handle.addEventListener("dragstart", function (e) {
          self.closeLock(false, true);
          self.lock = "drag";
          dragFrom = i;
          e.dataTransfer.effectAllowed = "move";
          e.dataTransfer.setData("text/plain", t.text);
          li.classList.add("is-dragging");
        });
        handle.addEventListener("dragend", function () {
          li.classList.remove("is-dragging");
          self.clearDropMarks(ul);
          dragFrom = null;
          if (self.lock === "drag") self.closeLock(false);
        });
        li.addEventListener("dragover", function (e) {
          if (dragFrom === null || dragFrom === i) return;
          e.preventDefault();
          e.stopPropagation();
          self.clearDropMarks(ul);
          li.classList.add(self.dropBefore(e, li) ? "drop-before" : "drop-after");
        });
        li.addEventListener("drop", function (e) {
          if (dragFrom === null || dragFrom === i) return;
          e.preventDefault();
          e.stopPropagation();
          var from = dragFrom;
          var to = i + (self.dropBefore(e, li) ? 0 : 1);
          if (from < to) to--;
          dragFrom = null;
          self.closeLock(false);
          if (to !== from) self.moveTask(g, tasks, from, to);
        });
        li.appendChild(handle);
      }
      var cb = el("input", "cc-task-cb");
      cb.type = "checkbox";
      cb.setAttribute("data-ctl", "task:" + g.key + ":" + t.line);
      cb.setAttribute("aria-label", "Done: " + t.text);
      cb.title = "Mark as done";
      cb.addEventListener("change", function () {
        cb.disabled = true;
        self.act("/units/tasks/done", { key: g.key, line: t.line, raw: t.raw }, "Done: " + t.text).then(function (j) {
          if (!j || !j.ok) return;
          // Stays in the list, ticked, until the page reloads: unticking it reopens it.
          (self.doneTasks[g.key] = self.doneTasks[g.key] || []).push({ line: t.line, raw: t.raw, text: t.text });
          self.sig = "";
          self.render();
        });
      });
      li.appendChild(cb);
      li.appendChild(el("span", "cc-task-text", t.text));
      self.taskTags(t, li, g);
      li.appendChild(self.ctlButton("taskmenu:" + g.key + ":" + t.line, "⋯", "Start, link or resume a session; edit, move or remove this task", function (b) {
        self.taskMenu(li, b.getAttribute("data-ctl"), g, tasks, tasks.indexOf(t));
      }));
      ul.appendChild(li);
    });
    (this.doneTasks[g.key] || []).forEach(function (d) {
      var li = el("li", "cc-task is-done");
      var cb = el("input", "cc-task-cb");
      cb.type = "checkbox";
      cb.checked = true;
      cb.setAttribute("data-ctl", "done:" + g.key + ":" + d.line);
      cb.setAttribute("aria-label", "Reopen: " + d.text);
      cb.title = "Untick to reopen";
      cb.addEventListener("change", function () {
        if (cb.checked) return;
        cb.disabled = true;
        self.act("/units/tasks/reopen", { key: g.key, line: d.line, raw: d.raw }, "Reopened: " + d.text).then(function (j) {
          var list = self.doneTasks[g.key] || [];
          // Gone from the done list either way: reopened, or the line changed in the file.
          self.doneTasks[g.key] = list.filter(function (x) { return x !== d; });
          self.sig = "";
          self.render();
        });
      });
      li.appendChild(cb);
      li.appendChild(el("span", "cc-task-text", d.text));
      ul.appendChild(li);
    });
    if (!g.auto) {
      // The same form as the ⋯ menu's "Add task…": it opens in this row, at the end of the list.
      var add = el("li", "cc-task cc-task-add");
      var ab = el("button", "cc-link cc-task-add-btn", "+ Add task");
      ab.type = "button";
      ab.setAttribute("data-ctl", "addtask:" + g.key);
      ab.title = "Add a task to " + g.name;
      ab.addEventListener("click", function (e) {
        e.stopPropagation();
        self.openTaskForm(self.addTaskRow(g.key), "addtask:" + g.key, g);
      });
      add.appendChild(ab);
      ul.appendChild(add);
    }
    return ul;
  };

  // addTaskRow returns a finder for the "+ Add task" row of a unit, where the add form opens.
  P.addTaskRow = function (key) {
    var self = this;
    return function () {
      var card = self.findBy("key", key);
      return card ? card.querySelector(".cc-task-add") : null;
    };
  };

  // setTasksOpen opens or closes a unit's task list and remembers it.
  P.setTasksOpen = function (key, on) {
    if (on) this.openTasks[key] = true; else delete this.openTasks[key];
    saveOpenTasks(this.openTasks);
  };

  // tasksToggle: "▸ N tasks · 1 overdue · M due" next to the unit name (▾ when open); overdue is
  // red, due (today up to a week ahead) amber.
  P.tasksToggle = function (g) {
    var self = this;
    var tasks = g.tasks || [];
    var late = tasks.filter(function (t) { var d = dueDays(t.due); return d !== null && d < 0; }).length;
    var soon = tasks.filter(function (t) { var d = dueDays(t.due); return d !== null && d >= 0 && d <= DUE_SOON_DAYS; }).length;
    var open = !!this.openTasks[g.key];
    var tk = el("button", "cc-tasks-toggle", (open ? "▾ " : "▸ ") + tasks.length + (tasks.length === 1 ? " task" : " tasks"));
    if (late) tk.appendChild(el("span", "cc-tt-overdue", " · " + late + " overdue"));
    if (soon) tk.appendChild(el("span", "cc-tt-due", " · " + soon + " due"));
    tk.type = "button";
    tk.setAttribute("data-ctl", "tasks:" + g.key);
    tk.setAttribute("aria-expanded", open ? "true" : "false");
    tk.title = (open ? "Hide" : "Show") + " the open tasks";
    tk.addEventListener("click", function (e) {
      e.stopPropagation();
      self.setTasksOpen(g.key, !self.openTasks[g.key]);
      self.render();
    });
    return tk;
  };

  // openPath asks the server to open a unit's `path` link in Finder.
  P.openPath = function (g, l) {
    this.act("/units/links/open", { key: g.key, url: l.url }, "Opened " + (l.label || l.url) + " in Finder");
  };

  // linkIcons: the unit's links as small icons after its name (label and URL in the tooltip).
  P.linkIcons = function (g) {
    var self = this;
    var links = (g.links || []).filter(function (l) { return l && typeof l.url === "string"; });
    if (!links.length) return null;
    var box = el("span", "cc-links");
    links.forEach(function (l) {
      var text = l.label || l.url;
      var chip = el("span", "cc-chip");
      var inner;
      if (isHttps(l.url)) {
        inner = el("a", "cc-ext");
        inner.href = l.url;
        inner.target = "_blank";
        inner.rel = "noopener noreferrer";
      } else if (l.kind === "path" && isPath(l.url)) {
        inner = el("button", "cc-ext cc-ext-path");
        inner.type = "button";
        inner.addEventListener("click", function (e) { e.stopPropagation(); self.openPath(g, l); });
      } else {
        inner = el("span", "cc-ext is-dead"); // not https: shown so it can be renamed or removed, never opened
      }
      inner.title = text + (l.kind ? " (" + l.kind + ")" : "") + " - " + l.url;
      inner.appendChild(linkIcon(l.kind));
      inner.appendChild(el("span", "cc-ext-label", text));
      chip.appendChild(inner);
      box.appendChild(chip);
    });
    return box;
  };

  P.unitCard = function (g, rows, ids) {
    var self = this;
    var plain = g.key === AMBIGUOUS || g.key === OTHER; // no menu: nothing to rename, park or merge
    var card = el("section", "cc-unit");
    card.setAttribute("data-kind", g.kind || "");
    card.setAttribute("data-key", g.key);
    var h = el("h3", "cc-group cc-unit-head");
    // Projects reorder among projects, ongoing units among ongoing units (they have no rank).
    var sortable = g.key !== AMBIGUOUS && g.key !== OTHER;
    if (sortable) {
      var handle = el("span", "cc-handle", "⠿");
      handle.draggable = true;
      handle.setAttribute("aria-hidden", "true");
      handle.title = "Drag to reorder";
      handle.addEventListener("dragstart", function (e) {
        self.closeLock(false, true);
        self.lock = "drag";
        self.dragKey = g.key;
        self.dragOngoing = !!g.ongoing;
        e.dataTransfer.effectAllowed = "move";
        e.dataTransfer.setData("text/plain", g.key);
        if (e.dataTransfer.setDragImage) e.dataTransfer.setDragImage(card, 10, 10);
        card.classList.add("is-dragging");
      });
      handle.addEventListener("dragend", function () {
        card.classList.remove("is-dragging");
        self.clearDropMarks();
        self.dragKey = null;
        if (self.lock === "drag") self.closeLock(false);
      });
      h.appendChild(handle);
      card.addEventListener("dragover", function (e) {
        if (!self.dragKey || self.dragKey === g.key || self.dragOngoing !== !!g.ongoing) return;
        e.preventDefault();
        self.clearDropMarks();
        card.classList.add(self.dropBefore(e, card) ? "drop-before" : "drop-after");
      });
      card.addEventListener("dragleave", function (e) {
        if (!card.contains(e.relatedTarget)) card.classList.remove("drop-before", "drop-after");
      });
      card.addEventListener("drop", function (e) {
        if (!self.dragKey || self.dragKey === g.key || self.dragOngoing !== !!g.ongoing) return;
        e.preventDefault();
        var before = self.dropBefore(e, card);
        var moved = self.dragKey;
        var keys = self.peerKeys(g);
        var k = keys.filter(function (x) { return x !== moved; });
        k.splice(k.indexOf(g.key) + (before ? 0 : 1), 0, moved);
        self.clearDropMarks();
        self.dragKey = null;
        self.closeLock(false, true);
        if (k.join("\n") !== keys.join("\n")) self.setOrder(self.fullOrder(g, k), null);
        else self.closeLock(false);
      });
    }
    if (g.priority != null) {
      var r = el("span", "cc-rank", "P" + g.priority);
      r.title = "Rank of this unit";
      h.appendChild(r);
    }
    var href = this.unitHref(g);
    if (href) {
      var a = el("a", "cc-group-name", g.name);
      a.href = href;
      h.appendChild(a);
    } else {
      h.appendChild(el("span", "cc-group-name", g.name));
    }
    if (g.auto) {
      var au = el("span", "cc-auto", "auto");
      au.title = "No context unit includes this repo";
      h.appendChild(au);
    }
    if (!plain && !g.auto && (g.tasks || []).length) h.appendChild(this.tasksToggle(g));
    var lb = this.linkIcons(g);
    if (lb) h.appendChild(lb);
    if (this.openIdle[g.key] && !(g.sessions || []).length && !(g.tasks || []).length) {
      var hide = el("button", "cc-link cc-hide-idle", "hide");
      hide.type = "button";
      hide.title = "Back to the No live sessions line";
      hide.addEventListener("click", function () { delete self.openIdle[g.key]; self.render(); });
      h.appendChild(hide);
    }
    if (!plain) {
      var tools = el("span", "cc-tools");
      tools.appendChild(this.ctlButton("run:" + g.key, "▶", "New session in " + g.name, function () { self.openDialog("new", { unit: g }); }));
      tools.appendChild(this.ctlButton("card:" + g.key, "⋯", "Rename, merge or park the context unit " + g.name, function (b) { self.cardMenu(card, b.getAttribute("data-ctl"), g); }));
      tools.firstChild.removeAttribute("aria-haspopup");
      h.appendChild(tools);
    }
    card.appendChild(h);
    if (g.key === AMBIGUOUS) card.appendChild(el("p", "cc-hint-line", "This repo is in more than one context unit."));
    if ((g.sessions || []).length) card.appendChild(this.sessionList(g.sessions, g.name, rows, ids, { group: g }));
    if (((g.tasks || []).length || (this.doneTasks[g.key] || []).length) && this.openTasks[g.key]) card.appendChild(this.taskList(g));
    return card;
  };

  // renderUnits: the Context units view. Returns the ids the arrow keys walk.
  P.renderUnits = function (frag, rows) {
    var self = this;
    var ids = [];
    var groups = this.unitGroups();
    var parked = this.unitParked();
    var archived = this.unitArchived();

    var list = el("div", "cc-units");
    var idle = [];
    var section = null;
    groups.forEach(function (g) {
      // A unit without live sessions and tasks goes in the one-line list at the end, unless opened.
      var quiet = g.key !== AMBIGUOUS && g.key !== OTHER && !(g.sessions || []).length && !(g.tasks || []).length;
      if (quiet && !self.openIdle[g.key]) { idle.push(g); return; }
      // Headings only when there is an ongoing unit: "Ongoing", then "Projects".
      var kind = g.key === AMBIGUOUS || g.key === OTHER ? null : g.ongoing ? "Ongoing" : "Projects";
      if (kind && kind !== section && (kind === "Ongoing" || section === "Ongoing")) {
        list.appendChild(el("h2", "cc-section", kind));
      }
      if (kind) section = kind;
      list.appendChild(self.unitCard(g, rows, ids));
    });
    if (idle.length) {
      var line = el("div", "cc-idleunits");
      line.appendChild(el("span", "cc-idleunits-label", "No live sessions:"));
      idle.forEach(function (g, i) {
        if (i) line.appendChild(el("span", "cc-sep", "·"));
        var b = el("button", "cc-link cc-idleunit", g.name);
        b.type = "button";
        b.setAttribute("data-ctl", "idle:" + g.key);
        b.title = "Open " + g.name;
        b.addEventListener("click", function (e) {
          e.stopPropagation();
          self.openIdle[g.key] = true;
          self.render();
          var card = self.findBy("key", g.key);
          if (card && self.ctlNode("card:" + g.key)) self.cardMenu(card, "card:" + g.key, g);
        });
        line.appendChild(b);
      });
      list.appendChild(line);
    }
    frag.appendChild(list);

    var foot = el("div", "cc-unit-foot");
    foot.setAttribute("data-new", "1");
    var nb = el("button", "cc-btn cc-newunit", "+ New context unit");
    nb.type = "button";
    nb.setAttribute("data-ctl", "new");
    nb.addEventListener("click", function () {
      self.openInline(function () { return self.findBy("new", "1"); }, "new", "Name of the new context unit", "", function (name) {
        self.act("/units/new", { name: name });
      });
    });
    foot.appendChild(nb);
    if (parked.length) {
      foot.appendChild(el("span", "cc-spacer"));
      var open = this.parkedOpen;
      var tb = el("button", "cc-link cc-parked-toggle", (open ? "▾ " : "▸ ") + "Parked (" + parked.length + ")");
      tb.type = "button";
      tb.setAttribute("aria-expanded", open ? "true" : "false");
      tb.addEventListener("click", function () { self.parkedOpen = !self.parkedOpen; self.render(); });
      foot.appendChild(tb);
    }
    if (archived.length) {
      foot.appendChild(el("span", "cc-spacer"));
      var aopen = this.archivedOpen;
      var atb = el("button", "cc-link cc-parked-toggle cc-archived-toggle", (aopen ? "▾ " : "▸ ") + "Archived (" + archived.length + ")");
      atb.type = "button";
      atb.setAttribute("aria-expanded", aopen ? "true" : "false");
      atb.addEventListener("click", function () { self.archivedOpen = !self.archivedOpen; self.render(); });
      foot.appendChild(atb);
    }
    frag.appendChild(foot);

    if (parked.length && this.parkedOpen) {
      var pc = el("section", "cc-parked");
      parked.forEach(function (g) {
        var box = el("div", "cc-parked-unit");
        box.setAttribute("data-kind", g.kind || "");
        var ph = el("div", "cc-parked-head");
        ph.appendChild(el("span", "cc-group-name", g.name));
        var up = el("button", "cc-link cc-unpark", "Unpark");
        up.type = "button";
        up.setAttribute("data-ctl", "unpark:" + g.key);
        up.title = "Make " + g.name + " an active unit again";
        up.addEventListener("click", function () { self.act("/units/unpark", { key: g.key }, "Unparked " + (g.name || g.key) + "."); });
        ph.appendChild(up);
        box.appendChild(ph);
        if ((g.sessions || []).length) box.appendChild(self.sessionList(g.sessions, g.name, rows, ids, { group: g }));
        pc.appendChild(box);
      });
      frag.appendChild(pc);
    }
    if (archived.length && this.archivedOpen) {
      var ac = el("section", "cc-parked cc-archived");
      archived.forEach(function (g) {
        var box = el("div", "cc-parked-unit");
        box.setAttribute("data-kind", g.kind || "");
        var ah = el("div", "cc-parked-head");
        ah.appendChild(el("span", "cc-group-name", g.name));
        var ua = el("button", "cc-link cc-unpark", "Unarchive");
        ua.type = "button";
        ua.setAttribute("data-ctl", "unarchive:" + g.key);
        ua.title = "Make " + g.name + " an active unit again";
        ua.addEventListener("click", function () { self.act("/units/unarchive", { key: g.key }, "Unarchived " + (g.name || g.key) + "."); });
        ah.appendChild(ua);
        box.appendChild(ah);
        ac.appendChild(box);
      });
      frag.appendChild(ac);
    }
    if (this.state.feed === "ok" && !groups.length && !parked.length) {
      frag.appendChild(el("p", "cc-empty", "No context units."));
    }
    return ids;
  };

  P.render = function () {
    // A menu, inline form or drag holds the render back: closeLock renders it.
    if (this.lock) { this.dirty = true; return; }
    this.dirty = false;
    var body = this.body;
    var active = document.activeElement;
    var hadEdit = active && active.classList && active.classList.contains("cc-edit") && this.root.contains(active);
    var selStart = hadEdit ? active.selectionStart : 0;
    var selEnd = hadEdit ? active.selectionEnd : 0;
    var focusId = "";
    if (!this.focusKey && active && this.root.contains(active) && active.getAttribute && active.getAttribute("data-ctl")) this.focusKey = active.getAttribute("data-ctl");
    if (!hadEdit && active && this.root.contains(active)) {
      var fr = active.closest(".cc-row");
      if (fr) focusId = fr.getAttribute("data-id");
    }
    // The header is rebuilt after the focused control is noted, so a header button keeps the focus.
    this.summary();

    var frag = document.createDocumentFragment();
    var rows = {};
    var ids;
    if (this.unitsOn()) ids = this.renderUnits(frag, rows);
    else ids = this.renderPresetGroups(frag, rows);

    // Keep the selection by id; when that session is gone, nothing is selected.
    // (Nothing is selected until the first key press or click.)
    if (ids.indexOf(this.selected) < 0) this.selected = "";
    // A session that vanished must not keep its menu or rename field open.
    if (ids.length && ids.indexOf(this.menuId) < 0) this.menuId = "";
    if (ids.length && ids.indexOf(this.editId) < 0) this.editId = "";

    // Swapping the list empties it for a moment: the page gets shorter and the
    // browser drops the scroll position. Hold the height and put the scroll back.
    var sx = window.scrollX, sy = window.scrollY;
    body.style.minHeight = body.offsetHeight + "px";
    body.textContent = "";
    body.appendChild(frag);
    body.style.minHeight = "";
    this.rows = rows;
    this.markSelected(false);

    // Focus comes back without scrolling: a poll must never move the page.
    if (hadEdit) {
      var inp = body.querySelector(".cc-edit");
      if (inp) {
        inp.focus({ preventScroll: true });
        try { inp.setSelectionRange(selStart, selEnd); } catch (x) { /* not selectable */ }
      }
    } else if (focusId && rows[focusId]) {
      rows[focusId].focus({ preventScroll: true });
    }
    if (window.scrollX !== sx || window.scrollY !== sy) window.scrollTo(sx, sy);
    this.applyFocus();
  };

  // tick refreshes the clocks and drops error notes that ran out.
  P.tick = function () {
    var nodes = this.root.querySelectorAll(".cc-since");
    for (var i = 0; i < nodes.length; i++) {
      var iso = nodes[i].getAttribute("data-since");
      if (!iso) continue;
      var txt = elapsed(iso);
      if (nodes[i].classList.contains("cc-dim")) txt = " " + txt;
      if (nodes[i].textContent !== txt) nodes[i].textContent = txt;
    }
    var colds = this.root.querySelectorAll(".cc-cold");
    for (var c = 0; c < colds.length; c++) paintCold(colds[c]);
    var expired = false;
    for (var id in this.errors) {
      if (this.errors[id].until <= Date.now()) { delete this.errors[id]; expired = true; }
    }
    if (expired) this.render();
    // A your-turn session turns "idle" with age, without any change in the state.
    if (this.state && this.state.feed === "ok") {
      var ih = this.idleHours();
      var ns = this.allSessions().map(function (x) { return needKind(x, ih); }).join(",");
      if (this.needSig !== undefined && ns !== this.needSig) this.render();
      this.needSig = ns;
    }
    if (this.noticeText && this.noticeText.until <= Date.now()) this.setNotice("");
  };

  P.setNotice = function (text, bad, undo) {
    var self = this;
    this.noticeText = text ? { text: text, until: Date.now() + NOTICE_MS } : null;
    this.notice.textContent = text || "";
    if (text && undo) {
      this.notice.appendChild(document.createTextNode(" · "));
      var ub = el("button", "cc-link cc-undo", "Undo");
      ub.type = "button";
      ub.addEventListener("click", function () {
        self.setNotice("");
        self.act("/units/unpark", { key: undo.key }, "Unparked " + undo.name + ".");
      });
      this.notice.appendChild(ub);
    }
    this.notice.hidden = !text;
    this.notice.classList.toggle("is-bad", !!bad);
  };

  // ---- dialogs ---------------------------------------------------------------
  // A dialog is modal over the mount only: an overlay inside the root, with the summary bar and
  // the list made inert behind it. Its content is rebuilt by renderDialog on its own events, never
  // by the poll, so typing is not disturbed.

  P.get = function (path) {
    return fetch(this.url(path), { cache: "no-store" }).then(function (r) {
      return r.json().then(function (j) {
        if (!r.ok) throw new Error((j && j.reason) || "HTTP " + r.status);
        return j;
      });
    });
  };

  // draftKey names what a New session dialog is for: a task, a unit, or nothing in particular
  // ("-"; never empty, an empty key means no draft).
  function draftKey(unit, task) {
    return unit ? unit.key + "\n" + (task ? task.raw || task.text || "" : "") : "-";
  }

  // focusStartOnce moves the focus to Start the first time a task's dialog has loaded.
  P.focusStartOnce = function () {
    var d = this.dlg;
    if (!d || !d.focusStart || !d.inited) return;
    d.focusStart = false;
    var b = this.box.querySelector('[data-f="start"]');
    if (b && !b.disabled) b.focus();
  };

  P.loadPresets = function () {
    var self = this;
    var ctx = this.dlg && this.dlg.ctx;
    // With a unit the server lists that unit's presets first.
    this.get("/presets" + (ctx ? "?unit=" + encodeURIComponent(ctx.unit.key) : "")).then(function (j) {
      self.pdata = j;
      if (self.dlg) { self.dlg.loadError = ""; self.initNew(); self.renderDialog(); self.focusStartOnce(); }
    }, function (err) {
      if (self.dlg) {
        if (!self.dlg.resume) self.dlg.loadError = "Cannot load the presets: " + err.message;
        self.initNew();
        self.renderDialog();
        self.focusStartOnce();
      }
    });
  };

  // openDialog opens kind "new" or "presets"; opts.addFrom pre-fills the add form.
  P.openDialog = function (kind, opts) {
    if (this.dlg || this.dead) return;
    this.prevFocus = document.activeElement;
    this.closeLock(false, true);
    this.menuId = "";
    this.editId = "";
    opts = opts || {};
    // A New session closed without starting keeps its name and prompt for the same target.
    var dkey = kind === "new" && !opts.resume ? draftKey(opts.unit, opts.task) : "";
    var draft = dkey && opts.name == null && opts.prompt == null ? this.drafts[dkey] : null;
    // The prompt the form starts with when there is no draft: what "untouched" is measured against.
    var prompt0 = opts.prompt != null ? opts.prompt : (opts.task ? taskPrompt(opts.task.text) : "");
    if (draft) { opts.name = draft.name; opts.prompt = draft.prompt; }
    this.dlg = { kind: kind, sel: 0, ctx: opts.unit ? { unit: opts.unit, task: opts.task || null } : null, name: opts.name || "", busy: false, error: "", loadError: "", form: null, confirm: "",
      // New session: the first prompt (a task's text to begin with) and a preset to select once loaded.
      prompt: opts.prompt != null ? opts.prompt : prompt0, want: opts.select || null,
      // The New session form: folders, flags (checked ones, other words), the preset picked, the inline save.
      folders: [], checked: [], other: "", addFolder: "", pick: "new", ac: null, acSeq: 0, acOpen: false, fs: {}, fstate: {}, save: null, inited: false, refs: null,
      // Resume: {id, title, launch} turns the form into "restart this session with these options".
      resume: opts.resume || null,
      // New session: folders and flags to fill instead of a preset's (Start fresh).
      launch: opts.launch || null,
      // The draft's key and the prompt it began with; focusStart: land on Start once loaded (for a task).
      dkey: dkey, prompt0: prompt0, focusStart: !!(opts.task && !opts.resume) };
    if (kind === "presets" && opts && opts.addFrom) {
      this.dlg.form = { type: "preset", name: "", folder: opts.addFrom.folder, options: (opts.addFrom.options || []).join(" "), error: "" };
    }
    if (opts.resume) this.initNew();
    this.overlay = el("div", "cc-overlay");
    this.box = el("div", "cc-dialog");
    this.box.setAttribute("role", "dialog");
    this.box.setAttribute("aria-modal", "true");
    this.box.setAttribute("aria-labelledby", "cc-dlg-title");
    this.box.tabIndex = -1;
    this.box.setAttribute("data-f", "dlg");
    this.overlay.appendChild(this.box);
    var self = this;
    this.overlay.addEventListener("mousedown", function (e) {
      if (e.target === self.overlay) self.closeDialog();
    });
    // Keys pressed in the dialog stop here, after its own fields saw them: MkDocs Material opens its
    // search on f, s and /, and while that is open pulls the focus back to it on every key.
    this.overlay.addEventListener("keydown", function (e) { e.stopPropagation(); });
    this.root.appendChild(this.overlay);
    this.root.classList.add("has-dialog");
    this.head.inert = true;
    this.notice.inert = true;
    this.armEl.inert = true;
    this.body.inert = true;
    this.renderDialog();
    var first = this.dlg.form && this.box.querySelector('[data-f="f-name"]');
    if (kind === "links") first = this.box.querySelector('[data-f="l-url"]');
    if (kind === "repos") first = this.box.querySelector('[data-f="r-name"]');
    (first || this.box).focus();
    if (kind !== "links" && kind !== "keys") this.loadPresets();
  };

  P.closeDialog = function () {
    if (!this.dlg) return;
    var dl = this.dlg;
    if (dl.dkey) {
      // Keep what was typed unless a session started; an untouched form leaves no draft.
      if (dl.started || (!dl.name && dl.prompt === dl.prompt0)) delete this.drafts[dl.dkey];
      else this.drafts[dl.dkey] = { name: dl.name, prompt: dl.prompt };
    }
    this.dlg = null;
    if (this.overlay.parentNode) this.overlay.parentNode.removeChild(this.overlay);
    this.overlay = this.box = null;
    this.root.classList.remove("has-dialog");
    this.head.inert = false;
    this.notice.inert = false;
    this.armEl.inert = false;
    this.body.inert = false;
    var p = this.prevFocus;
    this.prevFocus = null;
    if (p && document.contains(p) && p.focus) p.focus();
    else this.focusRow(this.selected);
  };

  // dialogKey handles every key while a dialog is open; the list hotkeys stay inert.
  P.dialogKey = function (e) {
    var k = e.key, d = this.dlg, t = e.target;
    // The folder field's list takes its keys first: Esc closes only the list, Tab completes.
    if (d.kind === "new" && d.inited && t && t.getAttribute && t.getAttribute("data-f") === "addfolder" && this.acKey(e)) return true;
    if (k === "Escape") {
      if (d.kind === "new" && d.save) { d.save = null; this.renderDialog(); var sb = this.box.querySelector('[data-f="saveas"]'); (sb || this.box).focus(); return true; }
      if (d.kind === "repos" && d.confirm) { d.confirm = ""; this.renderDialog(); this.box.focus(); return true; }
      if (d.kind === "links" && (d.rename || d.confirm)) { d.rename = null; d.confirm = ""; this.renderDialog(); this.box.focus(); return true; }
      if (d.form) d.form = null;
      else if (d.confirm) d.confirm = "";
      else { this.closeDialog(); return true; }
      this.renderDialog();
      this.box.focus();
      return true;
    }
    if (k === "?" && d.kind === "keys" && !isTyping(t)) { this.closeDialog(); return true; }
    if (k === "Tab") return this.trapTab(e);
    var onButton = t && t.tagName && /^(button|a)$/i.test(t.tagName);
    if (d.kind === "new") {
      // Enter never starts (Ctrl/Cmd+Enter and the Start button do): in Name it moves on to Prompt,
      // in the other single-line fields it does nothing; the textarea takes a newline, a button its click.
      if (k === "Enter") {
        var fk = t && t.getAttribute && t.getAttribute("data-f");
        if (fk === "addfolder") { this.addFolderNow(); return true; }
        if (fk === "savename") { this.saveAsPreset(); return true; }
        if (fk === "name") { var pn = this.box.querySelector('[data-f="prompt"]'); if (pn) pn.focus(); return true; }
        if (t && t.tagName === "INPUT" && t.type === "text") return true;
        return !!t && t.tagName !== "TEXTAREA" && t.tagName !== "SELECT" && t.tagName !== "INPUT" && !onButton;
      }
    }
    if (isTyping(t)) return false;
    // Presets: the list keys act only while no form is open (a form owns the keys).
    if (d.kind === "presets" && !d.form && this.presetsKey(k, onButton)) return true;
    if (k === "Enter") return !onButton;
    // The focus can be nowhere (its button was rebuilt): the host page's hotkeys stay out then too.
    if (t === document.body && k.length === 1) return true;
    // The page's own hotkeys are inert here; keys in the host page's own parts pass through.
    return (d.kind === "presets" ? /^[jkrneadtvw?1-9]$/ : /^[jkrnetvw?1-9]$/).test(k) || k === "ArrowDown" || k === "ArrowUp";
  };

  // renderKeys: the "?" overview of every key the page takes.
  P.renderKeys = function (box) {
    var self = this;
    heading(box, "Keys");
    var keys = [
      ["j / ↓, k / ↑", "Next, previous session"],
      ["Enter", "Go to the session in Ghostty"],
      ["w", "Jump to what Needs you"],
      ["r", "Rename the session"],
      ["1–9", "Set the priority (Inbox)"],
      ["t", "Show or hide the unit's tasks"],
      ["v", "Switch between Context units and Inbox"],
      ["n", "New session"],
      ["e", "Edit presets"],
      ["?", "This overview"],
      ["Esc", "Close a dialog or menu"]
    ];
    var dl = el("dl", "cc-keys");
    keys.forEach(function (r) {
      dl.appendChild(el("dt", "", r[0]));
      dl.appendChild(el("dd", "", r[1]));
    });
    box.appendChild(dl);
    var foot = el("div", "cc-dlg-foot");
    foot.appendChild(el("span", "cc-dim cc-hint", "? or Esc close"));
    foot.appendChild(button("Close", "", function () { self.closeDialog(); }));
    box.appendChild(foot);
  };

  // ---- the Links dialog: a unit's links, to add, rename and remove (the icons have no controls)

  P.groupByKey = function (key) {
    var u = (this.state && this.state.units) || {};
    var all = (u.groups || []).concat(u.parked || []);
    for (var i = 0; i < all.length; i++) if (all[i].key === key) return all[i];
    return null;
  };

  P.linkPost = function (path, body, done) {
    var d = this.dlg, self = this;
    d.busy = true;
    d.error = "";
    this.renderDialog();
    this.post(path, body).then(function (j) {
      if (self.dlg !== d) return;
      d.busy = false;
      if (j.ok) { if (done) done(); } else d.error = j.reason || "unknown reason";
      self.renderDialog();
    });
  };

  P.renderLinks = function (box) {
    var self = this, d = this.dlg;
    var g = this.groupByKey(d.ctx.unit.key) || d.ctx.unit;
    d.add = d.add || { url: "", label: "" };
    heading(box, "Links of " + g.name);
    box.appendChild(el("p", "cc-dim", "The links under “References” on the unit's page."));
    alertLine(box, d.error);
    var links = (g.links || []).filter(function (l) { return l && typeof l.url === "string"; });
    var list = el("div", "cc-opts cc-links-list");
    if (!links.length) list.appendChild(el("p", "cc-dim", "No links yet."));
    links.forEach(function (l, i) {
      var row = el("div", "cc-prow cc-link-row");
      if (d.rename && d.rename.url === l.url) {
        var save = function () {
          var label = d.rename.label.trim();
          if (!label) return;
          self.linkPost("/units/links/rename", { key: g.key, url: l.url, label: label }, function () { d.rename = null; });
        };
        var inp = input(d.rename.label, "l-rename", "Label", function (v) { d.rename.label = v; }, save);
        inp.maxLength = 80;
        inp.setAttribute("aria-label", "Label for " + l.url);
        row.appendChild(inp);
        row.appendChild(button("Save", "cc-btn-primary", save));
        row.appendChild(button("Cancel", "", function () { d.rename = null; self.renderDialog(); }));
      } else {
        var text = el("div", "cc-opt-text");
        var asPath = l.kind === "path" && isPath(l.url);
        var a = el(isHttps(l.url) ? "a" : (asPath ? "button" : "span"), "cc-opt-label cc-link-label");
        if (isHttps(l.url)) { a.href = l.url; a.target = "_blank"; a.rel = "noopener noreferrer"; }
        if (asPath) { a.type = "button"; a.title = "Open in Finder"; a.addEventListener("click", function () { self.openPath(g, l); }); }
        a.appendChild(linkIcon(l.kind));
        a.appendChild(document.createTextNode(" " + (l.label || l.url)));
        text.appendChild(a);
        text.appendChild(el("div", "cc-opt-meta", l.url));
        row.appendChild(text);
        if (!l.editable) {
          text.appendChild(el("div", "cc-opt-meta", "In a sentence on the unit's page: change it in the file, or ask a session."));
          list.appendChild(row);
          return;
        }
        row.appendChild(button("Rename", "", function () { d.rename = { url: l.url, label: l.label || "" }; d.confirm = ""; self.renderDialog(); var n = self.box.querySelector('[data-f="l-rename"]'); if (n) { n.focus(); n.select(); } }));
        if (d.confirm === l.url) {
          row.appendChild(button("Yes, remove", "cc-btn-danger", function () {
            self.linkPost("/units/links/remove", { key: g.key, url: l.url }, function () { d.confirm = ""; });
          }));
        } else {
          row.appendChild(button("Remove", "", function () { d.confirm = l.url; d.rename = null; self.renderDialog(); }));
        }
      }
      list.appendChild(row);
    });
    box.appendChild(list);
    // Add: the link, and an optional label (else the server names it from the URL).
    var add = function () {
      var url = d.add.url.trim();
      if (!isHttps(url) && !isPath(url)) { d.error = "A link must start with https://, or be a folder or file such as /Users/me/notes"; self.renderDialog(); return; }
      var body = { key: g.key, url: url };
      if (d.add.label.trim()) body.label = d.add.label.trim();
      self.linkPost("/units/links/add", body, function () { d.add = { url: "", label: "" }; });
    };
    var form = el("div", "cc-form cc-link-add");
    var u = input(d.add.url, "l-url", "https://… or /Users/…", function (v) { d.add.url = v; }, add);
    u.maxLength = 2048;
    form.appendChild(field("Add a link", u));
    var lb = input(d.add.label, "l-label", "Optional: a label", function (v) { d.add.label = v; }, add);
    lb.maxLength = 80;
    form.appendChild(field("Label", lb));
    box.appendChild(form);
    var foot = el("div", "cc-dlg-foot");
    if (d.busy) foot.appendChild(el("span", "cc-busy-note", "Saving…"));
    else foot.appendChild(el("span", "cc-dim cc-hint", "Enter add · Esc close"));
    var addBtn = button("Add", "cc-btn-primary", add);
    addBtn.disabled = d.busy;
    var lbtns = el("div", "cc-foot-btns");
    lbtns.appendChild(button("Close", "", function () { self.closeDialog(); }));
    lbtns.appendChild(addBtn);
    foot.appendChild(lbtns);
    box.appendChild(foot);
  };

  // ---- the Repos dialog: which repos' sessions land in a unit

  // knownRepos: the folders of the running sessions, the presets and the suggestions, by name.
  P.knownRepos = function () {
    var seen = {}, pd = this.pdata || {};
    this.allSessions().forEach(function (s) { if (s.repo) seen[s.repo] = true; });
    (pd.presets || []).concat(pd.suggestions || []).forEach(function (p) {
      [p.folder].concat((p.options || []).filter(function (o) { return /^(\/|~\/|\.\.?\/)/.test(o); })).forEach(function (f) {
        var n = baseName(f);
        if (n && !/^[.~]+$/.test(n)) seen[n] = true;
      });
    });
    return Object.keys(seen).sort();
  };

  P.renderRepos = function (box) {
    var self = this, d = this.dlg;
    var g = this.groupByKey(d.ctx.unit.key) || d.ctx.unit;
    var repos = g.repos || [];
    heading(box, "Repos of " + g.name);
    box.appendChild(el("p", "cc-dim", "Sessions in these repos land in this unit, unless you placed them in another."));
    alertLine(box, d.error);
    var list = el("div", "cc-opts cc-links-list");
    if (!repos.length) list.appendChild(el("p", "cc-dim", "No repos yet."));
    repos.forEach(function (r) {
      var row = el("div", "cc-prow cc-link-row");
      var text = el("div", "cc-opt-text");
      text.appendChild(el("span", "cc-opt-label", r.name));
      if ((r.alsoIn || []).length) {
        text.appendChild(el("div", "cc-waiting", "Also in " + r.alsoIn.join(", ") + ": sessions here that you have not placed go to “Which unit?”."));
      }
      row.appendChild(text);
      if (d.confirm === r.name) {
        row.appendChild(button("Yes, remove", "cc-btn-danger", function () {
          self.linkPost("/units/repos/remove", { key: g.key, repo: r.name }, function () { d.confirm = ""; });
        }));
      } else {
        row.appendChild(button("Remove", "", function () { d.confirm = r.name; d.error = ""; self.renderDialog(); }));
      }
      list.appendChild(row);
    });
    box.appendChild(list);
    d.add = d.add || { repo: "" };
    var add = function () {
      if (d.busy || !d.add.repo.trim()) return;
      self.linkPost("/units/repos/add", { key: g.key, repo: d.add.repo.trim() }, function () { d.add.repo = ""; });
    };
    var form = el("div", "cc-form cc-link-add");
    var inp = input(d.add.repo, "r-name", "The repo's folder, such as webshop", function (v) { d.add.repo = v; }, add);
    inp.maxLength = 80;
    var known = el("datalist");
    known.id = "cc-known-repos";
    this.knownRepos().forEach(function (n) {
      if (repos.some(function (r) { return r.name === n; })) return;
      var o = el("option");
      o.value = n;
      known.appendChild(o);
    });
    inp.setAttribute("list", known.id);
    form.appendChild(field("Add a repo", inp));
    form.appendChild(known);
    box.appendChild(form);
    var foot = el("div", "cc-dlg-foot");
    if (d.busy) foot.appendChild(el("span", "cc-busy-note", "Saving…"));
    else foot.appendChild(el("span", "cc-dim cc-hint", "Enter add · Esc close"));
    var addBtn = button("Add", "cc-btn-primary", add);
    addBtn.disabled = d.busy;
    var btns = el("div", "cc-foot-btns");
    btns.appendChild(button("Close", "", function () { self.closeDialog(); }));
    btns.appendChild(addBtn);
    foot.appendChild(btns);
    box.appendChild(foot);
  };

  P.focusables = function () {
    var list = this.box.querySelectorAll("button, input, select, textarea, [tabindex]:not([tabindex='-1'])");
    var out = [];
    for (var i = 0; i < list.length; i++) if (!list[i].disabled && list[i].getClientRects().length) out.push(list[i]);
    return out;
  };

  // trapTab keeps Tab and Shift+Tab inside the dialog; it only acts at the ends.
  P.trapTab = function (e) {
    var f = this.focusables();
    if (!f.length) return true;
    var a = document.activeElement;
    var i = f.indexOf(a);
    if (i < 0) { (e.shiftKey ? f[f.length - 1] : f[0]).focus(); return true; }
    if (e.shiftKey && i === 0) { f[f.length - 1].focus(); return true; }
    if (!e.shiftKey && i === f.length - 1) { f[0].focus(); return true; }
    return false;
  };

  function words(s) { return (s || "").split(/\s+/).filter(Boolean); }

  function meta(p) {
    return [p.folder].concat(p.options && p.options.length ? [p.options.join(" ")] : []).join(" · ");
  }

  // ---- the New session form: presets only prefill it

  var BASE_FLAGS = ["--yolo", "--gh", "--glab"];

  // splitOptions: a preset's options are flags (--x, --x=v) and extra folders (anything else).
  function launchOfItem(folder, options) {
    var flags = [], extra = [];
    (options || []).forEach(function (o) { (o.indexOf("-") === 0 ? flags : extra).push(o); });
    return { folders: [folder].concat(extra), flags: flags };
  }

  // newLists: with a unit (GET /presets?unit=), that unit's launch and presets first, the
  // other presets after; the running-session suggestions come last.
  P.newLists = function () {
    var d = this.pdata || {};
    var u = d.unit;
    if (u) return { launch: u.launch || null, presets: u.presets || [], other: u.other || [], sugg: d.suggestions || [] };
    return { launch: null, presets: d.presets || [], other: [], sugg: d.suggestions || [] };
  };

  // newOptions: the choices of the Preset dropdown, in groups, each with the fields it fills.
  // def is the one selected by default: the unit's own launch, else its first preset, else the first.
  P.newOptions = function () {
    var l = this.newLists(), d = this.dlg;
    var groups = [], all = [];
    function item(id, label, p, kind) {
      var f = launchOfItem(p.folder, p.options);
      var it = { id: id, label: label, folders: f.folders, flags: f.flags, kind: kind, preset: kind === "preset" ? p : null };
      all.push(it);
      return it;
    }
    function group(label, items) { if (items.length) groups.push({ label: label, items: items }); }
    var unitName = d && d.ctx ? d.ctx.unit.name : "";
    var mine = [];
    if (l.launch) mine.push(item("l", (l.launch.label || l.launch.folder) + " (unit launch)", l.launch, "launch"));
    l.presets.forEach(function (p) { mine.push(item("p:" + p.raw, p.label || p.name || p.folder, p, "preset")); });
    group(unitName ? unitName : "Presets", mine);
    var others = [];
    l.other.forEach(function (p) { others.push(item("p:" + p.raw, p.label || p.name || p.folder, p, "preset")); });
    group("Other presets", others);
    var sg = [];
    l.sugg.forEach(function (s, i) { sg.push(item("s:" + i, s.label || s.folder, s, "suggestion")); });
    group("From running sessions", sg);
    return { groups: groups, all: all, def: this.defaultOption(mine, all) };
  };

  function baseName(f) { var p = String(f || "").replace(/\/+$/, "").split("/"); return p[p.length - 1]; }

  // defaultOption: the choice the New session form starts with. In a unit: its launch (the last
  // start there) or its first preset, else the first preset, then the first running session, whose
  // folder is one of the unit's repos. Outside a unit: the last launch started outside one, while
  // it is still among the choices. Else nothing.
  P.defaultOption = function (mine, all) {
    var d = this.dlg, i;
    if (d && d.ctx) {
      if (mine.length) return mine[0];
      var repos = ((this.pdata && this.pdata.unit && this.pdata.unit.repos) || []);
      var inRepos = function (it) { return repos.indexOf(baseName(it.folders[0])) >= 0; };
      for (i = 0; i < all.length; i++) if (all[i].kind === "preset" && inRepos(all[i])) return all[i];
      for (i = 0; i < all.length; i++) if (all[i].kind === "suggestion" && inRepos(all[i])) return all[i];
      return null;
    }
    var last = loadLastLaunch();
    if (!last) return null;
    for (i = 0; i < all.length; i++) if (sameFolders(last.folders, all[i].folders) && sameSet(last.flags, all[i].flags)) return all[i];
    return null;
  };

  P.optionById = function (id) {
    var all = this.newOptions().all;
    for (var i = 0; i < all.length; i++) if (all[i].id === id) return all[i];
    return null;
  };

  // knownFlags: the checkboxes: --yolo, --gh, --glab and every flag a preset or suggestion uses.
  P.knownFlags = function () {
    var out = BASE_FLAGS.slice();
    this.newOptions().all.forEach(function (it) { it.flags.forEach(function (f) { if (out.indexOf(f) < 0) out.push(f); }); });
    return out;
  };

  // The fields of the form as they stand: folders (with a typed, not yet added one), flags (checked, then other).
  P.curFolders = function () {
    var d = this.dlg, f = d.folders.slice(), a = d.addFolder.trim();
    // A typed path the check refused is not part of the command.
    if (a && f.indexOf(a) < 0 && !(d.ac && d.ac.state === "bad")) f.push(a);
    return f;
  };

  P.curFlags = function () {
    var d = this.dlg, out = [];
    this.knownFlags().forEach(function (f) { if (d.checked.indexOf(f) >= 0) out.push(f); });
    words(d.other).forEach(function (f) { if (out.indexOf(f) < 0) out.push(f); });
    return out;
  };

  function sameSet(a, b) {
    if (a.length !== b.length) return false;
    var x = a.slice().sort(), y = b.slice().sort();
    for (var i = 0; i < x.length; i++) if (x[i] !== y[i]) return false;
    return true;
  }

  function sameFolders(a, b) {
    if (a.length !== b.length) return false;
    for (var i = 0; i < a.length; i++) if (a[i] !== b[i]) return false;
    return true;
  }

  P.fits = function (it) { return sameFolders(this.curFolders(), it.folders) && sameSet(this.curFlags(), it.flags); };

  // matchPick: the option the fields equal (the current one first); no option and nothing filled in
  // is "new", anything else "custom".
  P.matchPick = function () {
    var all = this.newOptions().all, d = this.dlg, i;
    for (i = 0; i < all.length; i++) if (all[i].id === d.pick && this.fits(all[i])) return d.pick;
    for (i = 0; i < all.length; i++) if (this.fits(all[i])) return all[i].id;
    return !this.curFolders().length && !this.curFlags().length ? "new" : "custom";
  };

  P.setFlags = function (flags) {
    var d = this.dlg, known = this.knownFlags();
    d.checked = flags.filter(function (f) { return known.indexOf(f) >= 0; });
    d.other = flags.filter(function (f) { return known.indexOf(f) < 0; }).join(" ");
  };

  // clearFields: the "New" choice, an empty form.
  P.clearFields = function () {
    var d = this.dlg;
    d.folders = [];
    d.addFolder = "";
    d.ac = null;
    d.checked = [];
    d.other = "";
    d.pick = "new";
  };

  P.fillFrom = function (it) {
    var d = this.dlg;
    d.folders = it.folders.slice();
    d.addFolder = "";
    d.ac = null;
    this.setFlags(it.flags);
    d.pick = it.id;
  };

  // initNew fills the form once: from the launch (Resume), the wanted preset, or the default option.
  P.initNew = function () {
    var d = this.dlg;
    if (!d || d.kind !== "new" || d.inited) return;
    d.inited = true;
    if (d.resume) {
      var l = d.resume.launch;
      d.folders = l && l.folders ? l.folders.slice() : [];
      this.setFlags(l && l.flags ? l.flags : []);
      return;
    }
    if (d.launch) {
      d.folders = d.launch.folders.slice();
      this.setFlags(d.launch.flags || []);
      d.want = null;
      d.pick = "new";
      d.pick = this.matchPick(); // a preset that starts exactly this needs no confirmation
      return;
    }
    var o = this.newOptions(), w = d.want, it = null;
    if (w) {
      for (var i = 0; i < o.all.length && !it; i++) {
        var p = o.all[i].preset;
        if (p && (w.raw ? p.raw === w.raw : p.folder === w.folder && (p.options || []).join(" ") === (w.options || []).join(" "))) it = o.all[i];
      }
    }
    d.want = null;
    it = it || o.def;
    if (it) this.fillFrom(it); else d.pick = "new";
  };

  // newWith opens New session with a preset selected (from the Presets dialog).
  P.newWith = function (p) {
    this.closeDialog();
    this.openDialog("new", { select: { raw: p.raw } });
  };

  // edited: a field changed; the dropdown follows (Custom when no option fits). No re-render: the
  // command line, counter and buttons update in place.
  P.edited = function () {
    this.dlg.pick = this.matchPick();
    this.refreshNew();
  };

  P.commandLine = function () {
    var d = this.dlg;
    // A leading ~/ stays unquoted: the shell expands it.
    var path = function (f) { return f === "~" || /^~\/[A-Za-z0-9_\-.\/=:@,+%]+$/.test(f) ? f : shq(f); };
    var line = ["claude-docker"].concat(this.curFolders().map(path), this.curFlags().map(shq)).join(" ");
    if (d.resume) return line + " -- --resume " + d.resume.id;
    var pr = d.prompt.trim();
    return pr ? line + " -- " + shq(pr) : line;
  };

  // isLive: the session of a Resume form still runs.
  P.isLive = function (id) {
    var st = this.state || {}, u = st.units, found = false;
    function scan(g) { (g.sessions || []).forEach(function (s) { if (s.id === id) found = true; }); }
    if (u) (u.groups || []).concat(u.parked || []).forEach(scan);
    (st.groups || []).forEach(scan);
    return found;
  };

  // ---- Start fresh: a new session instead of loading a cold one's whole context again

  // unitOfSession is the unit and open task "New session…" would use for a session: of a live one
  // (by id, in whatever view) or an ended one (unitKey and task, from its menu). Empty where there
  // is no "New session…": no unit, "Which unit?" and sessions outside /workspaces.
  P.unitOfSession = function (of) {
    var u = (this.state && this.state.units) || {}, g = null, text = of.unitKey ? of.task : "";
    (u.groups || []).concat(u.parked || []).forEach(function (x) {
      if (of.unitKey) { if (x.key === of.unitKey) g = x; return; }
      (x.sessions || []).forEach(function (s) { if (s.id === of.id) { g = x; text = s.task || ""; } });
    });
    if (!g || g.key === AMBIGUOUS || g.key === OTHER) return {};
    return { unit: g, task: text ? (g.tasks || []).filter(function (t) { return t.text === text; })[0] : null };
  };

  // openFresh opens New session filled like the old one; it starts nothing. An unknown launch
  // leaves the form's own default.
  P.openFresh = function (of, launch) {
    var to = this.unitOfSession(of);
    this.openDialog("new", { unit: to.unit, task: to.task, launch: launch && (launch.folders || []).length ? launch : null });
  };

  // startFresh is the button of the Resume form: the folders and flags as they stand there.
  P.startFresh = function () {
    var d = this.dlg;
    if (!d || !d.resume || d.busy) return;
    var of = d.resume, launch = { folders: this.curFolders(), flags: this.curFlags() };
    this.closeDialog();
    this.openFresh(of, launch.folders.length ? launch : of.launch);
  };

  // restartEntries: a live session's menu entries to run it differently.
  P.restartEntries = function (s) {
    var self = this;
    var out = [{ label: "Restart with other options…", fn: function () {
      self.openDialog("new", { resume: { id: s.id, title: s.title || s.name || "session", launch: s.launch || null, cache: liveCache(s) } });
    } }];
    if (coldExpired(liveCache(s))) out.push({ label: "Start fresh in a new session…", fn: function () {
      self.closeLock(false, true);
      self.openFresh({ id: s.id }, s.launch);
    } });
    return out;
  };

  // ---- the folder field: autocomplete and checks, from GET /fs

  var FS_REASONS = { missing: "No such folder", notdir: "Not a folder" };

  // fsDir: GET /fs for a path, cached for a few seconds. A transport error is not cached.
  P.fsDir = function (path) {
    var d = this.dlg, c = d.fs[path];
    if (c && Date.now() - c.at < 10000) return c.p;
    var p = this.get("/fs?path=" + encodeURIComponent(path));
    c = d.fs[path] = { at: Date.now(), p: p };
    p.then(null, function () { if (d.fs[path] === c) delete d.fs[path]; });
    return p;
  };

  // acNorm: the folder as it is added: trimmed, no trailing slash (but "/" stays).
  function acNorm(v) {
    v = v.trim();
    while (v.length > 1 && v.charAt(v.length - 1) === "/") v = v.slice(0, -1);
    return v;
  }

  // checkTyped resolves {state, msg, items, base} for what is typed: the folder it names, or the
  // subfolders of its parent that start with the last part. State: ok (it is a folder), partial
  // (still being typed: there are matches), bad (msg says why), unknown (the server cannot check).
  P.checkTyped = function (raw) {
    var v = raw.trim(), none = { state: "", msg: "", items: [], base: "" };
    if (!v) return Promise.resolve(none);
    var dir, prefix;
    if (v === "~" || v === "/" || v.charAt(v.length - 1) === "/") { dir = v; prefix = ""; }
    else {
      var i = v.lastIndexOf("/");
      if (i < 0) return Promise.resolve({ state: "bad", msg: "Start with ~/ or a full path", items: [], base: "" });
      dir = v.slice(0, i + 1);
      prefix = v.slice(i + 1);
    }
    var self = this;
    return this.fsDir(dir).then(function (j) {
      if (!j || !j.ok) {
        var why = j && (FS_REASONS[j.code] || (j.reason ? j.reason.charAt(0).toUpperCase() + j.reason.slice(1) : ""));
        var bad = { state: "bad", msg: why || "Cannot use that folder", items: [], base: "" };
        // The parent is refused, but the folder itself may be allowed: /tmp, whose parent / is not.
        if (!j || j.code !== "outside" || !prefix) return bad;
        return self.fsDir(v).then(function (k) {
          return k && k.ok ? { state: "ok", msg: "", items: [], base: "" } : bad;
        }, function () { return bad; });
      }
      var base = dir.charAt(dir.length - 1) === "/" ? dir : dir + "/";
      var lp = prefix.toLowerCase();
      var items = (j.dirs || []).filter(function (x) { return x.name.toLowerCase().indexOf(lp) === 0; });
      var res = { items: items, base: base, truncated: !!j.truncated, msg: "" };
      if (!prefix || (j.dirs || []).some(function (x) { return x.name === prefix; })) res.state = "ok";
      else if (items.length) res.state = "partial";
      else { res.state = "bad"; res.msg = j.truncated ? "Not in the first " + j.dirs.length + " folders listed" : "No such folder"; }
      return res;
    }, function () { return { state: "unknown", msg: "", items: [], base: "" }; });
  };

  // typedFolder: the input changed. The list and the check follow after a short pause.
  P.typedFolder = function () {
    var d = this.dlg, self = this;
    d.acOpen = true;
    if (d.acTimer) clearTimeout(d.acTimer);
    var typed = !!d.addFolder.trim();
    d.ac = { items: d.ac ? d.ac.items : [], base: d.ac ? d.ac.base : "", hi: -1, state: typed ? "pending" : "", msg: "" };
    if (!typed) d.ac.items = [];
    this.paintAc();
    this.edited();
    if (typed) d.acTimer = setTimeout(function () { self.runAc(); }, 150);
  };

  P.runAc = function () {
    var d = this.dlg, self = this;
    if (!d) return;
    if (d.acTimer) { clearTimeout(d.acTimer); d.acTimer = 0; }
    var seq = ++d.acSeq, typed = d.addFolder;
    this.checkTyped(typed).then(function (r) {
      if (self.dlg !== d || seq !== d.acSeq || typed !== d.addFolder) return;
      d.ac = { items: r.items, base: r.base, hi: -1, state: r.state, msg: r.msg, truncated: r.truncated };
      self.paintAc();
      self.refreshNew();
    });
  };

  // paintAc draws the list and the message from the state, in place.
  P.paintAc = function () {
    var d = this.dlg, r = d && d.refs;
    if (!r || !r.acList) return;
    var ac = d.ac || { items: [], hi: -1, state: "", msg: "" };
    var show = d.acOpen && ac.items.length > 0 && !!d.addFolder.trim();
    var list = r.acList;
    list.textContent = "";
    list.hidden = !show;
    var ai = r.addInput;
    ai.setAttribute("aria-expanded", show ? "true" : "false");
    ai.setAttribute("aria-invalid", ac.state === "bad" ? "true" : "false");
    ai.classList.toggle("is-bad", ac.state === "bad");
    if (show) {
      var self = this;
      ac.items.slice(0, 200).forEach(function (it, i) {
        var li = el("li", "cc-ac-item" + (i === ac.hi ? " is-active" : ""));
        li.id = "cc-ac-" + i;
        li.setAttribute("role", "option");
        li.setAttribute("aria-selected", i === ac.hi ? "true" : "false");
        li.appendChild(el("span", "cc-ac-name", it.name));
        if (it.git) li.appendChild(el("span", "cc-ac-git", "git"));
        li.addEventListener("click", function (e) { e.stopPropagation(); self.acFill(ac.base + it.name + "/"); });
        list.appendChild(li);
      });
      if (ac.hi >= 0) {
        ai.setAttribute("aria-activedescendant", "cc-ac-" + ac.hi);
        var act = list.children[ac.hi];
        if (act && act.scrollIntoView) act.scrollIntoView({ block: "nearest" });
      } else ai.removeAttribute("aria-activedescendant");
    } else ai.removeAttribute("aria-activedescendant");
    r.acMsg.textContent = ac.msg || "";
    r.acMsg.hidden = !ac.msg;
  };

  // acKey: keys in the folder field. Returns true when handled.
  P.acKey = function (e) {
    var d = this.dlg, k = e.key, ac = d.ac, n = ac ? Math.min(ac.items.length, 200) : 0;
    var open = d.acOpen && n > 0 && !!d.addFolder.trim();
    if (k === "ArrowDown" || k === "ArrowUp") {
      if (!n || !d.addFolder.trim()) return true;
      if (!open) { d.acOpen = true; ac.hi = k === "ArrowDown" ? 0 : n - 1; }
      else ac.hi = k === "ArrowDown" ? (ac.hi + 1) % n : (ac.hi <= 0 ? n - 1 : ac.hi - 1);
      this.paintAc();
      return true;
    }
    if (k === "Escape") {
      if (!open) return false; // no list: the dialog's own Esc
      d.acOpen = false;
      this.paintAc();
      return true;
    }
    if (k === "Tab" && !e.shiftKey && open) {
      var it = ac.items[ac.hi >= 0 ? ac.hi : 0];
      this.acFill(ac.base + it.name + "/");
      return true;
    }
    if (k === "Enter") {
      if (open && ac.hi >= 0) this.addFolderNow(ac.base + ac.items[ac.hi].name);
      else this.addFolderNow();
      return true;
    }
    return false;
  };

  // acFill puts a path in the folder field to edit further (Tab, a click on an entry, a click on an added folder).
  P.acFill = function (v) {
    var d = this.dlg, ai = d.refs.addInput;
    d.addFolder = v;
    ai.value = v;
    d.acOpen = true;
    if (d.ac) d.ac.hi = -1;
    ai.focus();
    try { ai.setSelectionRange(v.length, v.length); } catch (e) { /* not a text input */ }
    this.edited();
    this.runAc();
  };

  // addFolderNow adds a picked folder (it came from the server's list) or the typed one once it checks out.
  P.addFolderNow = function (picked) {
    var d = this.dlg, self = this;
    var v = acNorm(picked || d.addFolder);
    if (!v) return;
    function add() {
      if (d.folders.indexOf(v) < 0) {
        if (d.folders.length >= MAX_FOLDERS) { d.error = "At most " + MAX_FOLDERS + " folders."; self.renderDialog(); return; }
        d.folders.push(v);
      }
      d.addFolder = "";
      d.ac = null;
      d.acSeq++;
      d.error = "";
      self.edited();
      self.renderDialog();
      var n = self.box.querySelector('[data-f="addfolder"]');
      if (n) n.focus();
    }
    if (picked) { add(); return; }
    this.checkTyped(v).then(function (r) {
      if (self.dlg !== d) return;
      if (r.state === "ok" || r.state === "unknown") { add(); return; }
      d.ac = { items: r.items, base: r.base, hi: -1, state: r.state === "partial" ? "partial" : "bad", msg: r.state === "partial" ? "Not a folder yet: Tab completes it" : r.msg };
      d.acOpen = r.state === "partial";
      self.paintAc();
      self.refreshNew();
    });
  };

  // checkListed marks the folders already in the form that do not exist (or are out of bounds): one
  // /fs call each, once. A server without /fs, or an error, leaves a folder unmarked.
  P.checkListed = function () {
    var d = this.dlg, self = this;
    d.folders.forEach(function (f) {
      if (d.fstate[f]) return;
      d.fstate[f] = "pending";
      self.fsDir(f).then(function (j) { return j && j.ok ? "ok" : (j && j.code) || "unknown"; }, function () { return "unknown"; }).then(function (st) {
        d.fstate[f] = st;
        if (self.dlg === d && st !== "ok" && st !== "unknown" && d.folders.indexOf(f) >= 0) self.renderDialog();
      });
    });
  };

  // newBody: the /sessions/new body for the form, or an error text.
  P.newBody = function () {
    var d = this.dlg, folders = this.curFolders();
    if (folders.length < 1 || folders.length > MAX_FOLDERS) return { error: "Give 1 to " + MAX_FOLDERS + " folders." };
    var bad = words(d.other).filter(function (f) { return f.indexOf("-") !== 0; });
    if (bad.length) return { error: "Other flags look like --name or --name=value." };
    var flags = this.curFlags();
    var cur = d.pick !== "custom" ? this.optionById(d.pick) : null;
    var body = cur && cur.preset && this.fits(cur) ? { preset: { line: cur.preset.line, raw: cur.preset.raw } }
      : { suggestion: { folder: folders[0], options: flags.concat(folders.slice(1)) } };
    var name = d.name.trim();
    if (name) body.name = name;
    var prompt = d.prompt.trim();
    if (Array.from(prompt).length > MAX_PROMPT) return { error: "The prompt is too long: at most " + MAX_PROMPT + " characters." };
    if (prompt) body.prompt = prompt;
    if (d.ctx) {
      body.unit = d.ctx.unit.key;
      if (d.ctx.task) body.task = { line: d.ctx.task.line, raw: d.ctx.task.raw };
    }
    return { body: body };
  };

  P.startNew = function () {
    var d = this.dlg, self = this;
    if (!d || d.busy || !d.inited) return;
    var path, body, started = null;
    if (d.resume) {
      if (this.armed && this.armed.id === d.resume.id) return;
      var folders = this.curFolders();
      if (folders.length < 1 || folders.length > MAX_FOLDERS) { d.error = "Give 1 to " + MAX_FOLDERS + " folders."; this.renderDialog(); return; }
      if (words(d.other).some(function (f) { return f.indexOf("-") !== 0; })) { d.error = "Other flags look like --name or --name=value."; this.renderDialog(); return; }
      path = "/sessions/resume";
      body = { id: d.resume.id, folders: folders, flags: this.curFlags() };
      // Still running, or ended only moments ago: wait for the server's guard instead of failing.
      // An end the feed confirmed needs no wait.
      var ended = Date.parse(d.resume.endedAt || ""), now = Date.now();
      var live = this.isLive(d.resume.id);
      if (live || (!d.resume.confirmed && !isNaN(ended) && now < ended + this.endedAfter + this.resumeMargin)) {
        this.arm({ id: d.resume.id, title: d.resume.title || "the session", body: body, phase: live ? "wait" : "count",
          until: live ? 0 : ended + this.endedAfter + this.resumeMargin, tries: 0 });
        if (live) {
          // Armed: close the dialog and go to the session, to type /quit there.
          var rid = d.resume.id;
          this.closeDialog();
          this.selected = rid;
          this.markSelected(true);
          this.go(rid);
        }
        return;
      }
    } else {
      var nb = this.newBody();
      if (nb.error) { d.error = nb.error; this.renderDialog(); return; }
      path = "/sessions/new";
      body = nb.body;
      // Outside a unit the page remembers the launch; a unit's is written by the server.
      started = d.ctx ? null : { folders: this.curFolders(), flags: this.curFlags() };
    }
    d.busy = true;
    d.error = "";
    this.renderDialog();
    this.post(path, body).then(function (j) {
      var stale = self.handle(j);
      if (j.ok) {
        if (started) saveLastLaunch(started.folders, started.flags);
        self.setNotice(d.resume ? "Resuming " + (d.resume.title || "the session") + " in " + (j.where || "a new tab") + "." : "Started: " + (j.where || "new session"));
        d.started = true;
        if (self.dlg === d) self.closeDialog();
        else if (d.dkey) {
          delete self.drafts[d.dkey];
          // Reopened for the same target meanwhile: closing that one must not save the draft again.
          if (self.dlg && self.dlg.dkey === d.dkey) self.dlg.started = true;
        }
        return;
      }
      if (self.dlg !== d) { self.setNotice("Not started: " + (j.reason || "unknown reason"), true); return; }
      d.busy = false;
      d.error = j.reason || "unknown reason";
      if (stale) d.pick = self.matchPick();
      self.renderDialog();
    });
  };

  // ---- resume once the session has ended ("arm")

  P.armText = function (a) {
    var secs = Math.max(0, Math.ceil((a.until - Date.now()) / 1000));
    if (a.phase === "wait") return "Resumes once the session has ended — type /quit in it now";
    if (a.phase === "count") return "Resuming in " + secs + "s";
    if (a.phase === "retry") return "The cockpit says it ended moments ago; trying again in " + secs + "s";
    return "Resuming…";
  };

  P.arm = function (a) {
    if (this.armed) this.disarm();
    this.armed = a;
    var self = this;
    this.armTimer = setInterval(function () { if (self.dead) self.disarm(); else self.armStep(); }, 1000);
    this.armStep();
  };

  P.disarm = function () {
    if (this.armTimer) clearInterval(this.armTimer);
    this.armTimer = 0;
    this.armed = null;
    this.armUi();
  };

  // armStep moves an armed resume along: the session left the list (start counting), the guard
  // is over (post), a retry is due.
  P.armStep = function () {
    var a = this.armed;
    if (!a) return;
    var now = Date.now();
    if (a.phase === "wait" && !this.isLive(a.id)) {
      a.phase = "count";
      a.until = now + this.restartWait;
      a.body.restart = true;
    }
    if (a.phase === "count" && a.body.restart && this.isLive(a.id)) a.phase = "wait"; // back in the feed: a blip
    if ((a.phase === "count" || a.phase === "retry") && now >= a.until) { this.armFire(a); return; }
    this.armUi();
  };

  P.armFire = function (a) {
    var self = this;
    a.phase = "post";
    this.armUi();
    this.post("/sessions/resume", a.body).then(function (j) {
      if (self.armed !== a) return;
      if (j.ok) {
        self.disarm();
        if (self.dlg && self.dlg.resume && self.dlg.resume.id === a.id) self.closeDialog();
        self.setNotice("Resuming " + a.title + " in " + (j.where || "a new tab") + ".");
        return;
      }
      if (/moments ago/.test(j.reason || "") && a.tries < ARM_RETRIES) {
        a.tries++;
        a.phase = "retry";
        a.until = Date.now() + self.resumeRetry;
        self.armUi();
        return;
      }
      self.disarm();
      var reason = j.reason || "unknown reason";
      if (self.dlg && self.dlg.resume && self.dlg.resume.id === a.id) { self.dlg.error = reason; self.renderDialog(); }
      else self.setNotice("Not resumed: " + reason, true);
    });
  };

  // armUi shows the armed state: a line above the list (for when the dialog is closed) and, in
  // an open Resume form of the same session, its status text and buttons.
  P.armUi = function () {
    var a = this.armed, self = this, bar = this.armEl;
    bar.textContent = "";
    bar.hidden = !a;
    if (a) {
      bar.appendChild(document.createTextNode(a.phase === "wait" ? "Waiting for " + a.title + " to end to resume it… " : a.title + ": " + this.armText(a) + " "));
      var cb = el("button", "cc-link cc-undo", "Cancel");
      cb.type = "button";
      cb.addEventListener("click", function () { self.disarm(); });
      bar.appendChild(cb);
    }
    var d = this.dlg;
    if (d && d.resume && d.refs) {
      var mine = a && a.id === d.resume.id;
      if (!mine && !d.armPhase) { this.refreshNew(); return; }
      if ((mine ? a.phase : "") !== d.armPhase) this.renderDialog();
      else if (mine && d.refs.armText) d.refs.armText.textContent = this.armText(a);
    }
  };

  // saveAsPreset saves the form's folders and flags as a preset, in place; the dropdown then selects it.
  P.saveAsPreset = function () {
    var d = this.dlg, sv = d.save, self = this;
    if (!sv || sv.busy) return;
    var folders = this.curFolders();
    if (!folders.length) { sv.error = "A folder is needed."; this.renderDialog(); return; }
    if (words(d.other).some(function (f) { return f.indexOf("-") !== 0; })) { sv.error = "Other flags look like --name or --name=value."; this.renderDialog(); return; }
    var before = {};
    this.newOptions().all.forEach(function (it) { if (it.preset) before[it.preset.raw] = true; });
    sv.busy = true;
    sv.error = "";
    this.renderDialog();
    this.post("/presets/save", { name: sv.name.trim(), folder: folders[0], options: this.curFlags().concat(folders.slice(1)) }).then(function (j) {
      var stale = self.handle(j);
      if (self.dlg !== d) return;
      sv.busy = false;
      if (j.ok) {
        d.save = null;
        var added = self.newOptions().all.filter(function (it) { return it.preset && !before[it.preset.raw]; })[0];
        if (added) self.fillFrom(added); else d.pick = self.matchPick();
        d.error = "";
      } else if (stale) {
        d.save = null;
        d.error = j.reason || "the presets file changed";
        d.pick = self.matchPick();
      } else sv.error = j.reason || "unknown reason";
      self.renderDialog();
    });
  };

  // pItems lists the Presets dialog rows in order: the presets, then the env lines.
  P.pItems = function () {
    var d = this.pdata || {};
    var out = [];
    (d.presets || []).forEach(function (p) { out.push({ kind: "preset", item: p }); });
    (d.env || []).forEach(function (v) { out.push({ kind: "env", item: v }); });
    return out;
  };

  function itemKey(it) { return (it.kind === "preset" ? "p:" : "e:") + it.item.line; }
  function itemLabel(it) { return it.kind === "preset" ? (it.item.label || it.item.name || it.item.folder) : it.item.name; }

  // rememberSel notes the selected row before the data changes; restoreSel finds it again:
  // by line and raw, else by label, else the nearest index.
  P.rememberSel = function () {
    var it = this.pItems()[this.dlg.sel];
    this.dlg.mem = it ? { kind: it.kind, line: it.item.line, raw: it.item.raw, label: itemLabel(it), idx: this.dlg.sel } : null;
  };

  P.restoreSel = function () {
    var d = this.dlg, m = d.mem;
    d.mem = null;
    if (!m) return;
    var items = this.pItems(), at = -1, i;
    for (i = 0; i < items.length && at < 0; i++) if (items[i].kind === m.kind && items[i].item.line === m.line && items[i].item.raw === m.raw) at = i;
    for (i = 0; i < items.length && at < 0; i++) if (items[i].kind === m.kind && itemLabel(items[i]) === m.label) at = i;
    d.sel = at >= 0 ? at : Math.max(0, Math.min(items.length - 1, m.idx));
  };

  P.movePsel = function (n) {
    var d = this.dlg, items = this.pItems();
    if (!items.length) return;
    d.sel = Math.max(0, Math.min(items.length - 1, d.sel + n));
    d.confirm = "";
    this.renderDialog();
    // Scroll the dialog box itself, so a host page never moves.
    var cur = this.box.querySelector(".cc-prow.is-selected");
    if (cur) {
      var b = this.box.getBoundingClientRect(), r = cur.getBoundingClientRect();
      if (r.top < b.top) this.box.scrollTop += r.top - b.top;
      else if (r.bottom > b.bottom) this.box.scrollTop += r.bottom - b.bottom;
    }
  };

  // presetsKey handles the list keys of the Presets dialog; it returns true when it acted.
  P.presetsKey = function (k, onButton) {
    var d = this.dlg, it = this.pItems()[d.sel];
    if (k === "ArrowDown" || k === "j") { if (!d.busy) this.movePsel(1); return true; }
    if (k === "ArrowUp" || k === "k") { if (!d.busy) this.movePsel(-1); return true; }
    if (k === "a") { if (!d.busy) this.addPreset(); return true; }
    if (k === "d" || k === "Delete" || (k === "Backspace" && !onButton)) { if (it && !d.busy) this.deleteItem(it); return true; }
    if (k === "Enter" && !onButton) {
      if (it && !d.busy) { if (d.confirm === itemKey(it)) this.deleteItem(it); else this.editItem(it); }
      return true;
    }
    return false;
  };

  P.addPreset = function () { this.openForm({ type: "preset", name: "", folder: "", options: "", error: "" }); };

  P.editItem = function (it) {
    var p = it.item;
    if (it.kind === "preset") this.openForm({ type: "preset", line: p.line, raw: p.raw, name: p.name || "", folder: p.folder, options: (p.options || []).join(" "), error: "" });
    else this.openForm({ type: "env", line: p.line, raw: p.raw, target: p.target, assignment: p.name + "=" + p.value, error: "" });
  };

  // deleteItem asks to confirm; the second call sends the delete.
  P.deleteItem = function (it) {
    var d = this.dlg, key = itemKey(it);
    if (d.confirm === key) this.send(it.kind === "preset" ? "/presets/delete" : "/env/delete", { line: it.item.line, raw: it.item.raw }, null);
    else { d.confirm = key; this.renderDialog(); }
  };

  // handle merges the fresh presets of an answer; it returns true when the stale guard fired.
  P.handle = function (j) {
    if (j && j.presets) this.pdata = j.presets;
    return !!(j && !j.ok && j.presets);
  };

  // runForm sends the open form's request. spec: {path, body, form}; on success the form closes.
  P.send = function (path, body, form, onOk) {
    var d = this.dlg, self = this;
    if (form) { form.busy = true; form.error = ""; } else d.busy = true;
    d.error = "";
    d.confirm = "";
    if (d.kind === "presets") this.rememberSel();
    this.renderDialog();
    this.post(path, body).then(function (j) {
      var stale = self.handle(j);
      if (self.dlg !== d) return;
      if (form) form.busy = false; else d.busy = false;
      if (j.ok) { d.form = null; d.error = ""; if (onOk && self.dlg === d) { onOk(j); return; } }
      else if (stale) { d.form = null; d.error = j.reason; }
      else if (form) form.error = j.reason || "unknown reason";
      else d.error = j.reason || "unknown reason";
      if (d.kind === "presets") self.restoreSel();
      self.renderDialog();
    });
  };

  P.saveForm = function () {
    var f = this.dlg.form;
    if (!f || f.busy) return;
    if (f.type === "preset") {
      if (!f.folder.trim()) { f.error = "A folder is needed."; this.renderDialog(); return; }
      var b = { name: f.name.trim(), folder: f.folder.trim(), options: words(f.options) };
      if (f.line) { b.line = f.line; b.raw = f.raw; }
      this.send("/presets/save", b, f, null);
    } else {
      if (!/^[A-Za-z_][A-Za-z0-9_]*=/.test(f.assignment.trim())) { f.error = "Write it as NAME=value."; this.renderDialog(); return; }
      var e = { target: f.target.trim() || "*", assignment: f.assignment.trim() };
      if (f.line) { e.line = f.line; e.raw = f.raw; }
      this.send("/env/save", e, f);
    }
  };

  P.renderDialog = function () {
    var d = this.dlg;
    if (!d) return;
    var box = this.box;
    var a = document.activeElement;
    var fkey = a && box.contains(a) ? a.getAttribute("data-f") : null;
    var ss = 0, se = 0;
    if (fkey && a.setSelectionRange) { try { ss = a.selectionStart; se = a.selectionEnd; } catch (x) { /* no selection */ } }
    var top = box.scrollTop;
    box.textContent = "";
    if (d.kind === "new") this.renderNew(box);
    else if (d.kind === "links") this.renderLinks(box);
    else if (d.kind === "repos") this.renderRepos(box);
    else if (d.kind === "keys") this.renderKeys(box);
    else this.renderPresets(box);
    box.scrollTop = top;
    if (fkey) {
      var n = box.querySelector('[data-f="' + fkey + '"]');
      if (n && !n.disabled) {
        n.focus();
        if (n.setSelectionRange) { try { n.setSelectionRange(ss, se); } catch (x) { /* no selection */ } }
      } else box.focus();
    }
  };

  function button(text, cls, fn) {
    var b = el("button", "cc-btn" + (cls ? " " + cls : ""), text);
    b.type = "button";
    b.addEventListener("click", function (e) { e.stopPropagation(); fn(e); });
    return b;
  }

  // isSlashPrompt: Claude takes a first prompt that starts with / as a slash
  // command, and one it does not know is dropped with "Unknown command".
  function isSlashPrompt(v) { return /^\//.test(String(v || "").trim()); }

  // taskPrompt: a task's text as the first prompt. Task text is meant as text,
  // so one that starts with / gets a word before it; the form shows it, and it
  // can be removed when the task really is a command.
  function taskPrompt(text) {
    text = String(text || "");
    return isSlashPrompt(text) ? "Task: " + text.trim() : text;
  }

  function field(label, input) {
    var w = el("label", "cc-field");
    w.appendChild(el("span", "cc-field-label", label));
    w.appendChild(input);
    return w;
  }

  function input(value, fkey, placeholder, onInput, onEnter) {
    var i = el("input", "cc-input");
    i.type = "text";
    i.value = value;
    i.setAttribute("data-f", fkey);
    if (placeholder) i.placeholder = placeholder;
    i.autocomplete = "off";
    i.spellcheck = false;
    i.addEventListener("input", function () { onInput(i.value); });
    if (onEnter) i.addEventListener("keydown", function (e) { if (e.key === "Enter") { e.preventDefault(); onEnter(); } });
    return i;
  }

  function heading(box, text, extra) {
    var h = el("div", "cc-dlg-head");
    var t = el("h2", "cc-dlg-title", text);
    t.id = "cc-dlg-title";
    h.appendChild(t);
    if (extra) h.appendChild(extra);
    box.appendChild(h);
  }

  function alertLine(box, text) {
    if (!text) return;
    var n = el("div", "cc-error", text);
    n.setAttribute("role", "alert");
    box.appendChild(n);
  }

  function growText(ta) {
    ta.style.height = "auto";
    ta.style.height = Math.min(ta.scrollHeight + 2, Math.round(window.innerHeight * 0.4)) + "px";
  }

  // refreshNew updates what depends on the fields without a re-render, so typing keeps its place.
  P.refreshNew = function () {
    var d = this.dlg, r = d && d.refs;
    if (!r) return;
    if (r.select) {
      // Custom is an option only while it is the choice: a hidden option is not reliably selectable.
      if (d.pick === "custom" && !r.custom.parentNode) r.select.insertBefore(r.custom, r.newOpt.nextSibling);
      if (d.pick !== "custom" && r.custom.parentNode) r.custom.parentNode.removeChild(r.custom);
      r.select.value = d.pick;
    }
    if (r.addBtn) {
      var st = d.ac ? d.ac.state : "";
      r.addBtn.disabled = !d.addFolder.trim() || st === "bad" || st === "partial";
    }
    if (r.pre) r.pre.textContent = this.commandLine();
    if (r.slash) r.slash.hidden = !isSlashPrompt(d.prompt);
    if (r.count) {
      var n = Array.from(d.prompt.trim()).length;
      r.count.textContent = n ? n + " / " + MAX_PROMPT : "";
      r.count.classList.toggle("is-over", n > MAX_PROMPT);
    }
    var arm = d.resume && this.armed && this.armed.id === d.resume.id;
    if (r.start) {
      // No folder, nothing to start; the server would refuse it anyway.
      r.start.disabled = d.busy || !!arm || !this.curFolders().length;
      // A launch typed in the form (Custom) starts once the user says yes in a dialog on the Mac.
      var go = d.resumeLive ? "Restart" : "Resume";
      if (d.fresh) go += " anyway" + (d.resume.cache.cost ? " (" + money(d.resume.cache.cost) + ")" : "");
      r.start.textContent = arm ? "Armed" : d.resume ? go : d.pick === "custom" ? "Start (confirm on the Mac)" : "Start";
    }
    if (r.saveBtn) r.saveBtn.disabled = d.busy || !this.curFolders().length;
  };

  P.renderNew = function (box) {
    var self = this, d = this.dlg;
    d.refs = {};
    var resume = d.resume;
    if (resume) d.resumeLive = this.isLive(resume.id);
    // Big and cold: Start fresh is the main button. Not while armed: that resume is decided.
    d.fresh = !!resume && !(this.armed && this.armed.id === resume.id) && coldExpired(resume.cache);
    heading(box, resume ? (d.resumeLive ? "Restart " : "Resume ") + (resume.title || "session") : d.ctx ? "New session in " + d.ctx.unit.name : "New session");
    // One line, and not at all while the unit's task list is open (it shows the task right behind).
    if (!resume && d.ctx && d.ctx.task && !this.openTasks[d.ctx.unit.key]) {
      var ft = el("p", "cc-dim cc-for-task", "For the task: " + d.ctx.task.text);
      ft.title = d.ctx.task.text;
      box.appendChild(ft);
    }
    alertLine(box, d.loadError);
    alertLine(box, d.error);
    if (!d.inited) {
      if (!d.loadError) box.appendChild(el("p", "cc-dim", "Loading…"));
      var f0 = el("div", "cc-dlg-foot");
      f0.appendChild(el("span", "cc-dim cc-hint", "Esc close"));
      f0.appendChild(button("Close", "", function () { self.closeDialog(); }));
      box.appendChild(f0);
      return;
    }
    var o = this.newOptions();

    // Preset: it only fills the fields below.
    if (!resume) {
      var sel = el("select", "cc-input");
      sel.setAttribute("data-f", "preset");
      sel.setAttribute("aria-label", "Preset (fills the fields below)");
      var newOpt = el("option", "", "New");
      newOpt.value = "new";
      sel.appendChild(newOpt);
      var custom = el("option", "", "Custom");
      custom.value = "custom";
      o.groups.forEach(function (g) {
        var og = el("optgroup");
        og.label = g.label;
        g.items.forEach(function (it) {
          var op = el("option", "", it.label);
          op.value = it.id;
          og.appendChild(op);
        });
        sel.appendChild(og);
      });
      sel.addEventListener("change", function () {
        if (sel.value === "new") { self.clearFields(); self.renderDialog(); return; }
        var it = self.optionById(sel.value);
        if (!it) return;
        self.fillFrom(it);
        self.renderDialog();
      });
      d.refs.select = sel;
      d.refs.custom = custom;
      d.refs.newOpt = newOpt;
      var pf = field("Preset", sel);
      pf.appendChild(el("span", "cc-dim cc-field-note", "Fills the fields below; nothing starts until you press Start."));
      box.appendChild(pf);
    }

    // Folders: a list with remove, and a box to add one.
    var fw = el("div", "cc-field cc-folders");
    fw.appendChild(el("span", "cc-field-label", "Folders"));
    d.folders.forEach(function (f, i) {
      var row = el("div", "cc-folder-row");
      var fcode = el("code", "cc-folder", f);
      row.appendChild(fcode);
      var fst = d.fstate[f];
      if (fst && fst !== "ok" && fst !== "pending" && fst !== "unknown") {
        var why = { missing: "missing", outside: "outside the allowed folders", notdir: "not a folder" }[fst] || "cannot be used";
        row.classList.add("is-missing");
        fcode.title = f + " is " + why + ": starting will fail";
        row.appendChild(el("span", "cc-folder-flag", why));
      }
      // A click on an added folder takes it back into the field to edit.
      fcode.classList.add("is-editable");
      fcode.title = (fcode.title ? fcode.title + ". " : "") + "Click to edit";
      fcode.addEventListener("click", function () {
        d.folders.splice(i, 1);
        self.renderDialog();
        self.acFill(f);
      });
      var rm = button("×", "cc-folder-rm", function () {
        d.folders.splice(i, 1);
        self.edited();
        self.renderDialog();
        var n = self.box.querySelector('[data-f="addfolder"]');
        if (n) n.focus();
      });
      rm.title = "Remove " + f;
      rm.setAttribute("aria-label", "Remove folder " + f);
      row.appendChild(rm);
      fw.appendChild(row);
    });
    var add = el("div", "cc-folder-add");
    var ai = input(d.addFolder, "addfolder", "~/path/to/folder", function (v) { d.addFolder = v; self.typedFolder(); });
    ai.setAttribute("aria-label", "Add a folder");
    ai.setAttribute("role", "combobox");
    ai.setAttribute("aria-autocomplete", "list");
    ai.setAttribute("aria-controls", "cc-ac-list");
    ai.setAttribute("aria-describedby", "cc-ac-msg");
    ai.addEventListener("blur", function () {
      setTimeout(function () {
        var a = document.activeElement;
        if (self.dlg === d && d.acOpen && !(a && a.getAttribute && a.getAttribute("data-f") === "addfolder")) { d.acOpen = false; self.paintAc(); }
      }, 0);
    });
    d.refs.addInput = ai;
    add.appendChild(ai);
    var ab = button("+ folder", "", function () { self.addFolderNow(); });
    d.refs.addBtn = ab;
    add.appendChild(ab);
    fw.appendChild(add);
    var acl = el("ul", "cc-ac-list");
    acl.id = "cc-ac-list";
    acl.setAttribute("role", "listbox");
    acl.setAttribute("aria-label", "Matching folders");
    // Keep the focus in the input when the list is clicked.
    acl.addEventListener("mousedown", function (e) { e.preventDefault(); });
    d.refs.acList = acl;
    fw.appendChild(acl);
    var acm = el("div", "cc-ac-msg");
    acm.id = "cc-ac-msg";
    acm.setAttribute("aria-live", "polite");
    d.refs.acMsg = acm;
    fw.appendChild(acm);
    box.appendChild(fw);

    // Flags: a checkbox for each known flag, and free text for others.
    var flw = el("div", "cc-field cc-flags");
    flw.appendChild(el("span", "cc-field-label", "Flags"));
    var checks = el("div", "cc-checks");
    this.knownFlags().forEach(function (fl) {
      var lb = el("label", "cc-check");
      var cb = el("input");
      cb.type = "checkbox";
      cb.checked = d.checked.indexOf(fl) >= 0;
      cb.setAttribute("data-f", "flag" + fl);
      cb.addEventListener("change", function () {
        var at = d.checked.indexOf(fl);
        if (cb.checked && at < 0) d.checked.push(fl);
        if (!cb.checked && at >= 0) d.checked.splice(at, 1);
        self.edited();
      });
      lb.appendChild(cb);
      lb.appendChild(document.createTextNode(" " + fl));
      checks.appendChild(lb);
    });
    var ol = el("label", "cc-check cc-other");
    ol.appendChild(document.createTextNode("Other flags "));
    var oi = input(d.other, "other", "--name or --name=value", function (v) { d.other = v; self.edited(); });
    oi.setAttribute("aria-label", "Other flags");
    ol.appendChild(oi);
    checks.appendChild(ol);
    flw.appendChild(checks);
    box.appendChild(flw);

    if (!resume) {
      var nm = input(d.name, "name", "Optional, e.g. fix the retry", function (v) { d.name = v; });
      nm.maxLength = 120;
      nm.setAttribute("aria-label", "Session name (optional)");
      box.appendChild(field("Name", nm));
      var ta = el("textarea", "cc-input cc-textarea");
      ta.value = d.prompt;
      ta.rows = 3;
      ta.setAttribute("data-f", "prompt");
      ta.placeholder = d.ctx && d.ctx.task ? "" : "Optional: what Claude starts on";
      ta.spellcheck = false;
      ta.setAttribute("aria-label", "First prompt (optional)");
      ta.addEventListener("input", function () { d.prompt = ta.value; growText(ta); self.refreshNew(); });
      var pw = field("Prompt", ta);
      var cnt = el("span", "cc-dim cc-count");
      cnt.setAttribute("aria-live", "polite");
      d.refs.count = cnt;
      pw.appendChild(cnt);
      var sl = el("span", "cc-dim cc-slash-hint");
      sl.setAttribute("data-f", "slash-hint");
      sl.textContent = "Starts with /: Claude runs it as a command. Put a word before it to send it as text.";
      sl.hidden = !isSlashPrompt(d.prompt);
      d.refs.slash = sl;
      pw.appendChild(sl);
      box.appendChild(pw);
    }

    var pre = el("pre", "cc-preview");
    pre.setAttribute("data-f", "command");
    d.refs.pre = pre;
    box.appendChild(field("Command", pre));

    if (resume) {
      var arm = this.armed && this.armed.id === resume.id ? this.armed : null;
      d.armPhase = arm ? arm.phase : "";
      var nrow = el("div", "cc-resume-note cc-dim");
      var cost = "";
      if (d.fresh) {
        var unit = this.unitOfSession(resume).unit, usd = money(resume.cache.cost);
        cost = "Resuming loads " + ktok(resume.cache.context) + " tokens again" + (usd ? " (" + usd + ")" : "") +
          ". A new session starts " + (unit && !unit.auto ? "from the context unit " : "") + "without this conversation.";
      }
      var nt = el("span", "", arm ? this.armText(arm) : this.isLive(resume.id)
        ? "The session is still running. Restart arms it: the session resumes once it has ended, so type /quit in it."
        : cost ? "" : "The session has ended; Resume opens it in a new tab with these folders and flags.");
      nt.setAttribute("data-f", "armtext");
      d.refs.armText = nt;
      nrow.appendChild(nt);
      if (cost) nrow.appendChild(el("div", "cc-cost-note", cost));
      if (arm) {
        nrow.appendChild(document.createTextNode(" "));
        var cb = button("Cancel", "", function () { self.disarm(); });
        cb.setAttribute("data-f", "armcancel");
        nrow.appendChild(cb);
        nrow.appendChild(el("div", "cc-field-note", "Cancel to change the options."));
      }
      box.appendChild(nrow);
    }

    // Save as preset: a name, in place.
    if (!resume && d.save) {
      var sv = d.save;
      var row = el("div", "cc-save-row");
      var sn = input(sv.name, "savename", "Preset name (optional)", function (v) { sv.name = v; });
      sn.maxLength = 80;
      sn.setAttribute("aria-label", "Preset name (optional)");
      row.appendChild(sn);
      var sb = button(sv.busy ? "Saving…" : "Save", "cc-btn-primary", function () { self.saveAsPreset(); });
      sb.disabled = sv.busy;
      sb.setAttribute("data-f", "savego");
      row.appendChild(sb);
      row.appendChild(button("Cancel", "", function () { d.save = null; self.renderDialog(); var b = self.box.querySelector('[data-f="saveas"]'); if (b) b.focus(); }));
      box.appendChild(row);
      if (sv.error) alertLine(box, sv.error);
    }

    var foot = el("div", "cc-dlg-foot");
    var arm0 = resume && this.armed && this.armed.id === resume.id;
    if (d.busy) foot.appendChild(el("span", "cc-busy-note", resume ? "Resuming…" : "Starting…"));
    else if (resume && arm0) foot.appendChild(el("span", "cc-dim cc-hint", "Esc close"));
    else foot.appendChild(el("span", "cc-dim cc-hint", resume ? "Ctrl/Cmd+Enter " + (d.fresh ? "start fresh" : d.resumeLive ? "restart" : "resume") + " · Esc close" : "Ctrl/Cmd+Enter start · Esc close"));
    var btns = el("div", "cc-foot-btns");
    if (!resume) {
      var sa = button("Save as preset", "", function () {
        if (!d.save) d.save = { name: "", error: "", busy: false };
        self.renderDialog();
        var n = self.box.querySelector('[data-f="savename"]');
        if (n) n.focus();
      });
      sa.setAttribute("data-f", "saveas");
      d.refs.saveBtn = sa;
      btns.appendChild(sa);
    }
    btns.appendChild(button("Close", "", function () { self.closeDialog(); }));
    var st = button(resume ? (d.resumeLive ? "Restart" : "Resume") : "Start", d.fresh ? "" : "cc-btn-primary", function () { self.startNew(); });
    st.setAttribute("data-f", "start");
    d.refs.start = st;
    btns.appendChild(st);
    if (d.fresh) {
      var fr = button("Start fresh", "cc-btn-primary", function () { self.startFresh(); });
      fr.setAttribute("data-f", "fresh");
      fr.disabled = d.busy;
      btns.appendChild(fr);
    }
    foot.appendChild(btns);
    box.appendChild(foot);
    this.paintAc();
    this.refreshNew();
    this.checkListed();
    if (d.refs.count) growText(box.querySelector('[data-f="prompt"]'));
  };

  P.presetForm = function (f) {
    var self = this;
    var form = el("div", "cc-form");
    var go = function () { self.saveForm(); };
    form.appendChild(field("Name", input(f.name, "f-name", "Optional", function (v) { f.name = v; }, go)));
    form.appendChild(field("Folder", input(f.folder, "f-folder", "~/Projects/billing-api", function (v) { f.folder = v; }, go)));
    form.appendChild(field("Options", input(f.options, "f-options", "--gh --yolo", function (v) { f.options = v; }, go)));
    this.formEnd(form, f, "Save", "");
    return form;
  };

  P.envForm = function (f) {
    var self = this;
    var form = el("div", "cc-form");
    var go = function () { self.saveForm(); };
    var tg = el("select", "cc-input");
    tg.setAttribute("data-f", "f-target");
    var seen = {};
    function add(value, label) {
      if (seen[value]) return;
      seen[value] = true;
      var o = el("option");
      o.value = value;
      o.textContent = label;
      tg.appendChild(o);
    }
    add("*", "* (all presets)");
    ((this.pdata && this.pdata.presets) || []).forEach(function (p) { if (p.name) add(p.name, p.name); });
    if (f.target) add(f.target, f.target);   // a stale name keeps showing its current target
    tg.value = f.target || "*";
    tg.addEventListener("change", function () { f.target = tg.value; });
    tg.addEventListener("keydown", function (e) { if (e.key === "Enter") { e.preventDefault(); go(); } });
    form.appendChild(field("Applies to", tg));
    form.appendChild(field("Variable", input(f.assignment, "f-assign", "NAME=value", function (v) { f.assignment = v; }, go)));
    this.formEnd(form, f, "Save", "Saved after OK on the Mac. Set at every start: text is used as is, $(…) runs a command, e.g. DATE=$(date).");
    return form;
  };

  P.formEnd = function (form, f, label, note) {
    var self = this;
    var row = el("div", "cc-form-actions");
    var save = button(f.busy ? (note ? "Waiting for the Mac…" : "Saving…") : label, "cc-btn-primary", function () { self.saveForm(); });
    save.setAttribute("data-f", "f-save");
    save.disabled = !!f.busy;
    row.appendChild(save);
    var cancel = button("Cancel", "", function () { self.dlg.form = null; self.renderDialog(); });
    cancel.setAttribute("data-f", "f-cancel");
    row.appendChild(cancel);
    if (note) row.appendChild(el("span", "cc-dim cc-note-mac", note));
    form.appendChild(row);
    if (f.busy && note) {
      var w = el("div", "cc-waiting", "A dialog is open on your Mac. Confirm the line there to save it.");
      w.setAttribute("role", "status");
      form.appendChild(w);
    }
    alertLine(form, f.error);
  };

  P.openForm = function (f) {
    this.dlg.form = f;
    this.dlg.confirm = "";
    this.dlg.error = "";
    this.renderDialog();
    var n = this.box.querySelector(f.type === "env" ? '[data-f="f-assign"]' : '[data-f="f-name"]');
    if (n) { n.focus(); if (n.select) n.select(); }
  };

  P.renderPresets = function (box) {
    var self = this, d = this.dlg, data = this.pdata || {};
    var term = data.terminal ? el("span", "cc-dim cc-where", "opens in " + data.terminal) : null;
    heading(box, "Presets", term);
    if (data.path) box.appendChild(el("div", "cc-dim cc-path", data.path));
    alertLine(box, d.loadError);
    alertLine(box, d.error);
    (data.errors || []).forEach(function (m) { box.appendChild(el("div", "cc-warn", m)); });
    if (!this.pdata && !d.loadError) box.appendChild(el("p", "cc-dim", "Loading…"));

    var nItems = this.pItems().length;
    d.sel = Math.max(0, Math.min(nItems - 1, d.sel));
    var idx = -1;
    function row(idx0) {
      var r = el("div", "cc-prow" + (idx0 === d.sel ? " is-selected" : ""));
      r.addEventListener("click", function () { if (d.sel !== idx0) { d.sel = idx0; d.confirm = ""; self.renderDialog(); } });
      return r;
    }
    var list = el("div", "cc-plist");
    (data.presets || []).forEach(function (p) {
      var key = "p:" + p.line;
      var at = ++idx;
      if (d.form && d.form.type === "preset" && d.form.line === p.line) { list.appendChild(self.presetForm(d.form)); return; }
      var r = row(at);
      var text = el("div", "cc-opt-text");
      text.appendChild(el("div", "cc-opt-label", p.label || p.name || p.folder));
      var m = meta(p);
      var envNames = (p.env || []).map(function (a) { return a.split("=")[0]; });
      if (envNames.length) m += " · env " + envNames.join(" ");
      text.appendChild(el("div", "cc-opt-meta", m));
      r.appendChild(text);
      var acts = el("div", "cc-prow-actions");
      acts.appendChild(button("Start", "", function () { self.newWith(p); }));
      acts.appendChild(button("Edit", "", function () { d.sel = at; self.editItem({ kind: "preset", item: p }); }));
      var del = d.confirm === key;
      var db = button(del ? "Really delete?" : "Delete", del ? "cc-btn-danger" : "", function () { d.sel = at; self.deleteItem({ kind: "preset", item: p }); });
      db.setAttribute("data-f", "del-" + key);
      acts.appendChild(db);
      r.appendChild(acts);
      list.appendChild(r);
    });
    if (this.pdata && !(data.presets || []).length) list.appendChild(el("p", "cc-dim", "No presets yet."));
    box.appendChild(list);
    if (d.form && d.form.type === "preset" && !d.form.line) box.appendChild(this.presetForm(d.form));
    else {
      var add = button("Add preset", "", function () { self.addPreset(); });
      add.setAttribute("data-f", "add-preset");
      box.appendChild(add);
    }

    box.appendChild(el("h3", "cc-sub-head", "Environment"));
    var env = data.env || [];
    var elist = el("div", "cc-plist");
    env.forEach(function (v) {
      var key = "e:" + v.line;
      var at = ++idx;
      if (d.form && d.form.type === "env" && d.form.line === v.line) { elist.appendChild(self.envForm(d.form)); return; }
      var r = row(at);
      var text = el("div", "cc-opt-text");
      text.appendChild(el("div", "cc-opt-label", v.name));
      text.appendChild(el("div", "cc-opt-meta", "applies to " + (v.target === "*" ? "all presets" : v.target)));
      r.appendChild(text);
      var acts = el("div", "cc-prow-actions");
      acts.appendChild(button("Edit", "", function () { d.sel = at; self.editItem({ kind: "env", item: v }); }));
      var del = d.confirm === key;
      var db = button(del ? "Really delete?" : "Delete", del ? "cc-btn-danger" : "", function () { d.sel = at; self.deleteItem({ kind: "env", item: v }); });
      db.setAttribute("data-f", "del-" + key);
      acts.appendChild(db);
      r.appendChild(acts);
      elist.appendChild(r);
    });
    if (this.pdata && !env.length) elist.appendChild(el("p", "cc-dim", "No variables."));
    box.appendChild(elist);
    if (d.form && d.form.type === "env" && !d.form.line) box.appendChild(this.envForm(d.form));
    else {
      var addv = button("Add variable", "", function () { self.openForm({ type: "env", target: "*", assignment: "", error: "" }); });
      addv.setAttribute("data-f", "add-env");
      box.appendChild(addv);
    }

    var foot = el("div", "cc-dlg-foot");
    foot.appendChild(el("span", "cc-dim cc-hint", "↑↓ choose · Enter edit · a add · d delete · Esc close"));
    foot.appendChild(button("Close", "", function () { self.closeDialog(); }));
    box.appendChild(foot);
  };

  // ---- Context units: writes, menus, inline forms, drag ------------------------------------
  // Everything below needs the units view. A menu, an inline form or a drag sets this.lock:
  // render() then holds back (this.dirty) until closeLock, so a poll never replaces the control
  // the user is working in. Answers carry the new state; failures show their reason and refresh.

  // act posts one unit write. okText: a notice text, or {text, undo:{key,name}}.
  P.act = function (route, body, okText) {
    var self = this;
    return this.post(route, body).then(function (j) {
      if (j.ok) {
        if (okText && typeof okText === "object") self.setNotice(okText.text, false, okText.undo);
        else if (okText) self.setNotice(okText);
      } else {
        self.setNotice("Not done: " + (j.reason || "unknown reason"), true);
        self.sig = "";
        self.poll();
      }
      return j;
    });
  };

  P.rawGroups = function () { return (this.state && this.state.units && this.state.units.groups) || []; };

  // Keys an order lists: every group but "Which unit?" and the Other group (the server appends them).
  P.shownKeys = function () {
    return this.rawGroups().filter(function (g) { return g.key !== AMBIGUOUS && g.key !== OTHER; }).map(function (g) { return g.key; });
  };
  P.isOngoing = function (key) {
    return this.rawGroups().some(function (g) { return g.key === key && g.ongoing; });
  };
  // Ongoing units have no rank and sit above the projects: P1, P2, ... count projects only.
  P.projectKeys = function () {
    var self = this;
    return this.shownKeys().filter(function (k) { return !self.isOngoing(k); });
  };
  P.withOngoing = function (projects) {
    var self = this;
    return this.shownKeys().filter(function (k) { return self.isOngoing(k); }).concat(projects);
  };
  // The units a unit reorders among: the projects, or for an ongoing unit the other ongoing units.
  P.peerKeys = function (g) {
    var self = this;
    if (!g.ongoing) return this.projectKeys();
    return this.shownKeys().filter(function (k) { return self.isOngoing(k); });
  };
  // fullOrder: the order to save after g's peers were put in the order k.
  P.fullOrder = function (g, k) {
    return g.ongoing ? k.concat(this.projectKeys()) : this.withOngoing(k);
  };

  // setOrder shows the new order at once and posts it; on failure the old state comes back.
  P.setOrder = function (keys, focus) {
    var self = this, prev = this.state, byKey = {};
    this.rawGroups().forEach(function (g) { byKey[g.key] = g; });
    var rank = 0;
    var ordered = keys.filter(function (k) { return byKey[k]; }).map(function (k) {
      var g = byKey[k];
      return g.ongoing ? g : Object.assign({}, g, { priority: ++rank });
    });
    var rest = this.rawGroups().filter(function (g) { return keys.indexOf(g.key) < 0; });
    this.focusKey = focus || null;
    this.state = Object.assign({}, prev, { units: Object.assign({}, prev.units, { groups: ordered.concat(rest) }) });
    this.sig = "";
    this.render();
    this.post("/units/order", { order: keys }).then(function (j) {
      if (j.ok) return;
      self.setNotice("Not reordered: " + (j.reason || "unknown reason"), true);
      self.state = prev;
      self.sig = "";
      self.render();
      self.poll();
    });
  };

  // ---- the lock

  P.applyFocus = function () {
    if (!this.focusKey) return;
    var k = this.focusKey;
    this.focusKey = null;
    var nodes = this.root.querySelectorAll("[data-ctl]");
    for (var i = 0; i < nodes.length; i++) {
      if (nodes[i].getAttribute("data-ctl") === k) { nodes[i].focus({ preventScroll: true }); return; }
    }
  };

  // Release the lock. A held-back render runs now unless the caller is mid-click (noFlush): the
  // next poll renders it, so the element under the pointer is not replaced.
  P.closeLock = function (restoreFocus, noFlush) {
    this.swapping = true;
    if (this.activeEl) this.activeEl.remove();
    this.swapping = false;
    if (this.activeHost) this.activeHost.classList.remove("has-menu");
    if (restoreFocus && this.activeCtl) this.focusKey = this.activeCtl;
    this.activeEl = this.activeHost = this.activeCtl = null;
    this.lock = null;
    if (noFlush) return;
    if (this.dirty) this.render(); else this.applyFocus();
  };

  // A new menu or form takes the place of the current one without releasing the lock.
  P.installLock = function (kind, host, ctl, node) {
    this.swapping = true;
    if (this.activeEl) this.activeEl.remove();
    if (this.activeHost && this.activeHost !== host) this.activeHost.classList.remove("has-menu");
    this.lock = kind;
    this.activeHost = host;
    this.activeCtl = ctl;
    this.activeEl = node;
    host.classList.add("has-menu");
    host.appendChild(node);
    this.swapping = false;
  };

  P.docDown = function (e) {
    // A press outside the rename field leaves it without saving (the pencil decides for itself on click).
    if (this.editId && e.target && e.target.closest && !e.target.closest(".cc-editbox")) {
      this.editId = "";
      this.render();
    }
    if (!this.lock || this.lock === "drag" || !this.activeEl) return;
    if (this.activeEl.contains(e.target)) return;
    var c = e.target.closest ? e.target.closest("[data-ctl]") : null;
    if (c && c.getAttribute("data-ctl") === this.activeCtl) return;
    this.closeLock(false, true);
  };

  // lockKey: keys while a menu, an inline form or a drag is open. Escape closes; arrows walk a
  // menu; the list hotkeys stay quiet (nothing acts behind an open menu).
  P.lockKey = function (e) {
    var k = e.key;
    if (k === "Escape") { this.closeLock(true); return true; }
    if (this.lock === "menu" && this.activeEl) {
      var items = [].slice.call(this.activeEl.querySelectorAll("button"));
      var i = items.indexOf(document.activeElement);
      if (k === "ArrowDown" && items.length) { items[(i + 1) % items.length].focus(); return true; }
      if (k === "ArrowUp" && items.length) { items[(i - 1 + items.length) % items.length].focus(); return true; }
    }
    if (isTyping(e.target)) return false;
    return /^[jknretvw?1-9]$/.test(k) || k === "ArrowDown" || k === "ArrowUp";
  };

  P.ctlNode = function (ctl) {
    var nodes = this.root.querySelectorAll("[data-ctl]");
    for (var i = 0; i < nodes.length; i++) if (nodes[i].getAttribute("data-ctl") === ctl) return nodes[i];
    return null;
  };

  P.findBy = function (attr, value) {
    var nodes = this.body.querySelectorAll("[data-" + attr + "]");
    for (var i = 0; i < nodes.length; i++) if (nodes[i].getAttribute("data-" + attr) === value) return nodes[i];
    return null;
  };

  // placeUnder puts a menu or form right under its control, inside the window: near the right
  // edge it aligns its right edge with the control, near the bottom it opens above.
  P.placeUnder = function (node, ctl) {
    var c = this.ctlNode(ctl), p = node.offsetParent;
    if (!c || !p) return;
    var cr = c.getBoundingClientRect(), pr = p.getBoundingClientRect();
    var w = node.offsetWidth, h = node.offsetHeight, margin = 8;
    var vw = document.documentElement.clientWidth, vh = window.innerHeight;
    var x = cr.left;
    if (x + w > vw - margin) x = cr.right - w;
    x = Math.max(margin, Math.min(x, vw - margin - w));
    var y = cr.bottom + 2;
    if (y + h > vh - margin && cr.top - h - 2 > margin) y = cr.top - h - 2;
    node.style.left = (x - pr.left) + "px";
    node.style.top = (y - pr.top) + "px";
  };

  P.ctlButton = function (id, text, label, fn) {
    var b = el("button", "cc-ctl", text);
    b.type = "button";
    b.setAttribute("data-ctl", id);
    b.title = label;
    b.setAttribute("aria-label", label);
    b.setAttribute("aria-haspopup", "menu");
    b.addEventListener("click", function (e) { e.stopPropagation(); fn(b); });
    return b;
  };

  // ---- menus and inline forms

  P.fillMenu = function (menu, entries) {
    var self = this;
    this.swapping = true;
    menu.textContent = "";
    // A separator only between items: none first, last or twice in a row.
    var kept = [];
    entries.forEach(function (e) {
      if (e.sep && (!kept.length || kept[kept.length - 1].sep)) return;
      kept.push(e);
    });
    if (kept.length && kept[kept.length - 1].sep) kept.pop();
    entries = kept;
    entries.forEach(function (e) {
      if (e.heading) { menu.appendChild(el("div", "cc-umenu-heading", e.label)); return; }
      if (e.sep) { var hr = el("div", "cc-umenu-sep"); hr.setAttribute("role", "separator"); menu.appendChild(hr); return; }
      var b = el("button", "cc-umenu-item" + (e.danger ? " is-danger" : "") + (e.dim ? " is-cold" : ""), e.label);
      b.type = "button";
      b.title = e.label;
      // The suffix stays in sight when the rest is cut off.
      if (e.suffix) {
        b.textContent = "";
        b.classList.add("has-suffix");
        b.appendChild(el("span", "cc-umenu-text", e.label.slice(0, e.label.length - e.suffix.length)));
        b.appendChild(el("span", "cc-umenu-suffix", e.suffix));
      }
      b.setAttribute("role", "menuitem");
      b.addEventListener("click", function (ev) { ev.stopPropagation(); e.fn(menu); });
      menu.appendChild(b);
    });
    this.swapping = false;
    var first = menu.querySelector("button");
    if (first) first.focus({ preventScroll: true });
    if (this.activeEl === menu && this.activeCtl) this.placeUnder(menu, this.activeCtl);
  };

  P.openMenu = function (host, ctl, entries) {
    var self = this;
    var menu = el("div", "cc-umenu");
    menu.setAttribute("role", "menu");
    menu.addEventListener("focusout", function (e) {
      // A null relatedTarget is a removed element or a click elsewhere: not ours to judge.
      if (self.swapping || !e.relatedTarget) return;
      if (menu.contains(e.relatedTarget) || (e.relatedTarget.getAttribute && e.relatedTarget.getAttribute("data-ctl") === ctl)) return;
      if (self.activeEl === menu) self.closeLock(false, true);
    });
    this.installLock("menu", host, ctl, menu);
    this.fillMenu(menu, entries);
  };

  // hostFn finds the host in the live DOM, so a form never attaches to a detached node.
  // opts: maxLen (default 80), allowEmpty.
  P.openInline = function (hostFn, ctl, label, initial, submit, opts) {
    var self = this;
    opts = opts || {};
    var maxLen = opts.maxLen || 80;
    var host = hostFn();
    if (!host) return;
    var form = el("form", "cc-inline");
    var input = el("input", "cc-input");
    input.type = "text";
    input.maxLength = maxLen;
    input.value = initial || "";
    input.placeholder = label;
    input.setAttribute("aria-label", label);
    input.autocomplete = "off";
    input.spellcheck = false;
    form.appendChild(input);
    form.addEventListener("submit", function (e) {
      e.preventDefault();
      var v = input.value.trim();
      if ((!v && !opts.allowEmpty) || v.length > maxLen || /[\u0000-\u001f\u007f]/.test(v)) { self.closeLock(true); return; }
      self.closeLock(true);
      submit(v);
    });
    form.addEventListener("focusout", function (e) {
      if (self.swapping || !e.relatedTarget) return;
      if (form.contains(e.relatedTarget)) return;
      if (self.activeEl === form) self.closeLock(false, true);
    });
    this.installLock("input", host, ctl, form);
    this.placeUnder(form, ctl);
    input.focus({ preventScroll: true });
    input.select();
  };

  // Add a task to a unit: what, who (empty: me), waiting on and a deadline; or, with a task `t`,
  // edit that task. The form sits in the task list: hostFn finds the "+ Add task" row for an add,
  // the task's own row for an edit, and the form takes that row's place. Each field has a label;
  // Cancel (or Escape) closes it. The form closes on Add or Save; a refused add opens it again
  // with what was typed (pre).
  P.openTaskForm = function (hostFn, ctl, g, t, pre) {
    var self = this;
    var host = hostFn();
    if (!host) return;
    var form = el("form", "cc-taskform");
    form.setAttribute("aria-label", t ? "Edit task" : "Add a task to " + g.name);
    function input(type, label, cls, maxLen, hint) {
      var f = el("label", "cc-tf-field " + cls);
      f.appendChild(el("span", "cc-tf-label", label));
      var i = el("input", "cc-input");
      i.type = type;
      if (hint) i.placeholder = hint;
      i.autocomplete = "off";
      i.spellcheck = false;
      if (maxLen) i.maxLength = maxLen;
      f.appendChild(i);
      form.appendChild(f);
      return i;
    }
    var text = input("text", "Task", "cc-tf-text", 300);
    var owner = input("text", "Owner", "cc-tf-owner", 80, "me");
    var waiting = input("text", "Waiting on", "cc-tf-waiting", 80, "optional");
    var due = input("date", "Deadline", "cc-tf-due");
    var buttons = el("div", "cc-tf-buttons");
    var cancel = el("button", "cc-btn", "Cancel");
    cancel.type = "button";
    cancel.addEventListener("click", function (e) { e.stopPropagation(); self.closeLock(true); });
    var save = el("button", "cc-btn cc-btn-primary", t ? "Save" : "Add");
    save.type = "submit";
    buttons.appendChild(cancel);
    buttons.appendChild(save);
    form.appendChild(buttons);
    var fill = t || pre;
    if (fill) {
      text.value = fill.text;
      owner.value = fill.owner || "";
      waiting.value = fill.waiting || "";
      due.value = fill.due || "";
    }
    form.addEventListener("submit", function (e) {
      e.preventDefault();
      var v = text.value.trim();
      if (!v) { text.focus(); return; }
      if (/[\u0000-\u001f\u007f]/.test(v + owner.value + waiting.value)) { self.setNotice("Not saved: remove the control characters", true); return; }
      var body = { key: g.key, text: v };
      if (owner.value.trim()) body.owner = owner.value.trim();
      if (waiting.value.trim()) body.waiting = waiting.value.trim();
      if (due.value) body.due = due.value;
      self.setTasksOpen(g.key, true);
      if (t) {
        self.closeLock(true);
        var task = { text: body.text, owner: body.owner || "", waiting: body.waiting || "", due: body.due || "" };
        self.act("/units/tasks/update", { key: g.key, changes: [{ line: t.line, raw: t.raw, action: "edit", task: task }] }, "Saved: " + v);
        return;
      }
      self.closeLock(true);
      var typed = { text: v, owner: owner.value, waiting: waiting.value, due: due.value };
      self.act("/units/tasks/add", body, "Added to " + g.name + ": " + v).then(function (j) {
        if (j && !j.ok && !self.lock) self.openTaskForm(hostFn, ctl, g, null, typed);
      });
    });
    form.addEventListener("focusout", function (e) {
      if (self.swapping || !e.relatedTarget) return;
      if (form.contains(e.relatedTarget)) return;
      if (self.activeEl === form) self.closeLock(false, true);
    });
    this.installLock("input", host, ctl, form);
    form.scrollIntoView({ block: "nearest" });
    text.focus({ preventScroll: true });
  };

  // ---- sessions

  P.targetsExcept = function (key) {
    return this.unitGroups().filter(function (g) { return g.key !== AMBIGUOUS && g.key !== OTHER && g.key !== key; });
  };

  // movedNote ends the notice of a move: the session keeps its old page until it loads the new one.
  // An automatic group has no page to load.
  function movedNote(auto) {
    return auto ? "" : ". Run /cu:context in the session to load its page.";
  }

  P.sessionMenu = function (host, ctl, s, g) {
    var self = this, entries = [];
    var targets = this.targetsExcept(g.key);
    var parked = this.unitParked().filter(function (u) { return u.key !== g.key; });
    var moves = []; // moving the session to another unit: its own group, after the session's own actions
    if (targets.length || parked.length) {
      moves.push({ label: "Move to…", fn: function (menu) {
        var list = targets.map(function (t) {
          return { label: t.name, fn: function () {
            self.closeLock(true);
            self.act("/sessions/move", { id: s.id, to: t.key }, "Moved to " + t.name + movedNote(t.auto));
          } };
        });
        if (parked.length) {
          list.push({ heading: true, label: "Parked" });
          parked.forEach(function (t) {
            list.push({ label: t.name || t.key, fn: function () {
              self.closeLock(true);
              self.act("/sessions/move", { id: s.id, to: t.key }, "Moved to " + (t.name || t.key) + " (unparked)" + movedNote(false));
            } });
          });
        }
        self.fillMenu(menu, list);
      } });
    }
    entries.push({ label: "Rename…", fn: function () {
      self.closeLock(false, true);
      self.startEdit(self.find(s.id) || s);
    } });
    entries = entries.concat(this.restartEntries(s));
    moves.push({ label: "Move to new context unit…", fn: function () {
      self.openInline(function () { return self.findBy("id", s.id) || host; }, ctl, "Name of the new context unit", "", function (name) {
        self.act("/sessions/move", { id: s.id, toNew: name }, "Moved to " + name + movedNote(false));
      });
    } });
    // Link to one of this unit's open tasks (a session has at most one).
    var ownCount = entries.length; // the session's own actions; task entries go in front of them
    var tasks = g.auto || g.key === AMBIGUOUS ? [] : (g.tasks || []);
    var others = tasks.filter(function (t) { return t.text !== s.task; });
    if (others.length) {
      entries.unshift({ label: s.task ? "Link to another task…" : "Link to task…", fn: function (menu) {
        self.fillMenu(menu, [{ heading: true, label: "Which task is this session for?" }].concat(others.map(function (t) {
          return { label: t.text, fn: function () {
            self.closeLock(true);
            self.act("/sessions/task", { id: s.id, task: { line: t.line, raw: t.raw } }, "Linked to: " + t.text);
          } };
        })));
      } });
    }
    if (s.task) {
      entries.splice(others.length ? 1 : 0, 0, { label: "Unlink from task", fn: function () {
        self.closeLock(true);
        self.act("/sessions/task", { id: s.id, task: null }, "Unlinked from: " + s.task);
      } });
    }
    if (entries.length > ownCount) entries.splice(entries.length - ownCount, 0, { sep: true });
    entries.push({ sep: true });
    this.openMenu(host, ctl, entries.concat(moves));
  };

  // An ended session in a menu: title, how long ago, and its task.
  function endedLabel(r) {
    return (r.title || r.id) + " · ended " + elapsed(r.endedAt) + " ago" + (r.task ? " · ↳ " + r.task : "") + (r.resumable ? "" : " (folders unknown)");
  }

  // What resuming costs, as far as the cache is known: the time left, or for a big cold one
  // its size and price.
  function cacheNote(c) {
    if (!c) return "";
    var left = Date.parse(c.at) - Date.now();
    if (left > 0) return " · warm, " + Math.ceil(left / 60000) + "m left";
    if (!c.large) return "";
    return " · cold, " + kctx(c.context) + (c.cost ? " · " + money(c.cost) : "");
  }

  // Resume an ended session of unit g: opens the form, filled with its folders and flags to change
  // before Start.
  P.resumeEntry = function (g, r, label) {
    var self = this, note = cacheNote(r.cache);
    return { label: (label || endedLabel(r)) + note, suffix: note, dim: coldExpired(r.cache), fn: function () {
      self.openDialog("new", { resume: { id: r.id, title: r.title || "session", launch: r.launch || null, endedAt: r.endedAt || "", confirmed: !!r.confirmed,
        cache: r.cache || null, unitKey: g.key, task: r.task || "" } });
    } };
  };

  // Big cold sessions come last; the order within each part stays.
  function byCost(recent) {
    return {
      cheap: recent.filter(function (r) { return !coldExpired(r.cache); }),
      cold: recent.filter(function (r) { return coldExpired(r.cache); })
    };
  }

  // Live sessions to link to a task: this unit's first, then those of other units (linking moves
  // them here). Null when there is none to offer.
  P.linkSessionEntries = function (g, t) {
    var self = this, mine = [], other = [];
    this.unitGroups().forEach(function (x) {
      if (x.key === AMBIGUOUS) return;
      (x.sessions || []).forEach(function (s) {
        if (s.untracked || (t.sessions || []).indexOf(s.id) >= 0) return;
        (x.key === g.key ? mine : other).push({ s: s, g: x });
      });
    });
    if (!mine.length && !other.length) return null;
    function entry(x, moves) {
      var name = x.s.title || x.s.repo || "session";
      return { label: name + (moves ? " · " + x.g.name : "") + (x.s.task ? " (now: " + x.s.task + ")" : ""), fn: function () {
        self.closeLock(true);
        self.act("/sessions/task", { id: x.s.id, unit: g.key, task: { line: t.line, raw: t.raw } },
          "Linked " + name + " to: " + t.text + (moves ? " (moved to " + g.name + ")" + movedNote(false) : ""));
      } };
    }
    var list = [{ heading: true, label: "Which session works on this task?" }].concat(mine.map(function (x) { return entry(x, false); }));
    if (other.length) {
      list.push({ heading: true, label: "In other context units (moves it here)" });
      list = list.concat(other.map(function (x) { return entry(x, true); }));
    }
    return list;
  };

  // ---- tasks

  P.dropBefore = function (e, target) {
    var r = target.getBoundingClientRect();
    return e.clientY < r.top + r.height / 2;
  };

  P.clearDropMarks = function (scope) {
    (scope || this.body).querySelectorAll(".drop-before, .drop-after").forEach(function (n) { n.classList.remove("drop-before", "drop-after"); });
  };

  // The order of a unit's open tasks is their priority (the server rewrites the file).
  P.moveTask = function (g, tasks, from, to) {
    var k = tasks.slice(), t = k.splice(from, 1)[0];
    k.splice(to, 0, t);
    this.act("/units/tasks/order", { key: g.key, order: k.map(function (x) { return { line: x.line, raw: x.raw }; }) });
  };

  P.taskMenu = function (host, ctl, g, tasks, i) {
    var self = this, t = tasks[i];
    var entries = [{ label: "Start a session…", fn: function () { self.openDialog("new", { unit: g, task: t }); } }];
    var links = this.linkSessionEntries(g, t);
    if (links) entries.push({ label: "Link a session…", fn: function (menu) { self.fillMenu(menu, links); } });
    var mine = byCost((g.recent || []).filter(function (r) { return r.task === t.text; }));
    mine.cheap.concat(mine.cold).forEach(function (r) {
      entries.push(self.resumeEntry(g, r, "Resume " + (r.title || "session") + (r.resumable ? "" : " (folders unknown)")));
    });
    (t.sessions || []).forEach(function (id) {
      var s = (g.sessions || []).filter(function (x) { return x.id === id; })[0];
      if (!s) return;
      entries.push({ label: "Unlink " + (s.title || "session"), fn: function () {
        self.closeLock(true);
        self.act("/sessions/task", { id: s.id, unit: g.key, task: null }, "Unlinked " + (s.title || "the session") + " from: " + t.text);
      } });
    });
    entries.push({ sep: true });
    entries.push({ label: "Edit…", fn: function () {
      self.openTaskForm(function () { return host.isConnected ? host : null; }, ctl, g, t);
    } });
    if (i > 0) {
      entries.push({ label: "Move to top", fn: function () { self.closeLock(false); self.moveTask(g, tasks, i, 0); } });
      entries.push({ label: "Move up", fn: function () { self.closeLock(false); self.moveTask(g, tasks, i, i - 1); } });
    }
    if (i < tasks.length - 1) {
      entries.push({ label: "Move down", fn: function () { self.closeLock(false); self.moveTask(g, tasks, i, i + 1); } });
    }
    entries.push({ sep: true });
    entries.push({ label: "Remove…", danger: true, fn: function (menu) {
      self.fillMenu(menu, [
        { heading: true, label: "Remove this task? Use the checkbox when it is done." },
        { label: "Yes, remove", danger: true, fn: function () {
          self.closeLock(true);
          self.act("/units/tasks/update", { key: g.key, changes: [{ line: t.line, raw: t.raw, action: "remove" }] }, "Removed: " + t.text);
        } },
        { label: "Cancel", fn: function () { self.closeLock(true); } }
      ]);
    } });
    this.openMenu(host, ctl, entries);
  };

  // ---- links

  var SVG_NS = "http://www.w3.org/2000/svg";
  var GH_PATH = "M8 0C3.58 0 0 3.58 0 8c0 3.54 2.29 6.53 5.47 7.59.4.07.55-.17.55-.38 0-.19-.01-.82-.01-1.49-2.01.37-2.53-.49-2.69-.94-.09-.23-.48-.94-.82-1.13-.28-.15-.68-.52-.01-.53.63-.01 1.08.58 1.23.82.72 1.21 1.87.87 2.33.66.07-.52.28-.87.51-1.07-1.78-.2-3.64-.89-3.64-3.95 0-.87.31-1.59.82-2.15-.08-.2-.36-1.02.08-2.12 0 0 .67-.21 2.2.82.64-.18 1.32-.27 2-.27.68 0 1.36.09 2 .27 1.53-1.04 2.2-.82 2.2-.82.44 1.1.16 1.92.08 2.12.51.56.82 1.27.82 2.15 0 3.07-1.87 3.75-3.65 3.95.29.25.54.73.54 1.48 0 1.07-.01 1.93-.01 2.2 0 .21.15.46.55.38A8.013 8.013 0 0016 8c0-4.42-3.58-8-8-8z";
  var GL_PATH = "M8 14.6L1.4 9.8 3 4.4l2 4.9h6l2-4.9 1.6 5.4z";
  // Icon parts: [tag, attributes, filled]
  var ICON_PARTS = {
    "slack-channel": [["path", { d: "M6 2.5L4.6 13.5M11.4 2.5L10 13.5M2.5 6h11M2.5 10h11" }]],
    "slack-dm": [["circle", { cx: 8, cy: 8, r: 2.6 }], ["path", { d: "M10.6 5.6v3.1a1.7 1.7 0 0 0 3.4 0V8a6 6 0 1 0-2.4 4.8" }]],
    "slack-group": [["circle", { cx: 8, cy: 8, r: 2.6 }], ["path", { d: "M10.6 5.6v3.1a1.7 1.7 0 0 0 3.4 0V8a6 6 0 1 0-2.4 4.8" }]],
    "slack-thread": [["path", { d: "M2.5 3h11v7.5H8L5 13.5v-3H2.5z" }]],
    link: [["path", { d: "M6.8 9.2l2.4-2.4M7.4 4.6l.9-.9a2.6 2.6 0 0 1 3.7 3.7l-.9.9M8.6 11.4l-.9.9A2.6 2.6 0 0 1 4 8.6l.9-.9" }]],
    path: [["path", { d: "M1.5 4.5v8h13v-6.5H7.5L6 4.5z" }]],
    github: [["path", { d: GH_PATH }, true]],
    gitlab: [["path", { d: GL_PATH }, true]]
  };
  // Tiny suffix mark: pull/merge request or issue.
  var SUFFIX_PARTS = {
    pr: [["path", { d: "M1 3h6M5 1l2 2-2 2M7 7H1M3 5L1 7l2 2" }]],
    issue: [["circle", { cx: 4, cy: 4, r: 2.6 }], ["circle", { cx: 4, cy: 4, r: 0.6 }]]
  };

  function svgOf(parts, size, vb) {
    var svg = document.createElementNS(SVG_NS, "svg");
    svg.setAttribute("viewBox", "0 0 " + vb + " " + vb);
    svg.setAttribute("width", String(size));
    svg.setAttribute("height", String(size));
    svg.setAttribute("aria-hidden", "true");
    svg.setAttribute("focusable", "false");
    parts.forEach(function (p) {
      var n = document.createElementNS(SVG_NS, p[0]);
      Object.keys(p[1]).forEach(function (k) { n.setAttribute(k, String(p[1][k])); });
      if (p[2]) {
        n.setAttribute("fill", "currentColor");
      } else {
        n.setAttribute("fill", "none");
        n.setAttribute("stroke", "currentColor");
        n.setAttribute("stroke-width", "1.5");
        n.setAttribute("stroke-linecap", "round");
        n.setAttribute("stroke-linejoin", "round");
      }
      svg.appendChild(n);
    });
    return svg;
  }

  function linkIcon(kind) {
    var base = kind, suffix = null;
    var m = /^(github|gitlab)-(repo|pr|mr|issue)$/.exec(kind || "");
    if (m) {
      base = m[1];
      suffix = m[2] === "issue" ? "issue" : (m[2] === "repo" ? null : "pr");
    }
    var ico = el("span", "cc-ico");
    ico.setAttribute("data-kind", kind || "link");
    ico.appendChild(svgOf(ICON_PARTS[base] || ICON_PARTS.link, 15, 16));
    if (suffix) {
      var sx = svgOf(SUFFIX_PARTS[suffix], 8, 8);
      sx.setAttribute("class", "cc-ico-suffix");
      ico.appendChild(sx);
    }
    return ico;
  }

  function isHttps(url) { return typeof url === "string" && url.indexOf("https://") === 0; }
  function isPath(url) { return typeof url === "string" && url.charAt(0) === "/" && url.length > 1; }

  // ---- the unit menu

  P.cardMenu = function (host, ctl, g) {
    var self = this;
    var card = function () { return self.findBy("key", g.key) || (host.isConnected ? host : null); };
    var addRow = this.addTaskRow(g.key);
    var entries = [{ label: "Rename…", fn: function () {
      self.openInline(card, ctl, "Name", g.name, function (name) { self.act("/units/rename", { key: g.key, name: name }); });
    } }];
    if (!g.auto) {
      entries.push({ label: "Links…", fn: function () { self.openDialog("links", { unit: g }); } });
      entries.push({ label: "Repos…", fn: function () { self.openDialog("repos", { unit: g }); } });
      entries.splice(1, 0, { label: "Add task…", fn: function () {
        // The list opens with the form: render it now, then open the form in its "+ Add task" row.
        if (!self.openTasks[g.key]) {
          self.setTasksOpen(g.key, true);
          self.closeLock(false, true);
          self.render();
        }
        self.openTaskForm(addRow, ctl, g);
      } });
    }
    entries.splice(1, 0, { label: "New session…", fn: function () { self.openDialog("new", { unit: g }); } });
    var recent = g.recent || [];
    if (recent.length) {
      entries.splice(2, 0, { label: "Resume a session…", fn: function (menu) {
        var parts = byCost(recent), list = [];
        var entry = function (r) { return self.resumeEntry(g, r); };
        if (parts.cheap.length) list = [{ heading: true, label: "Recently ended" }].concat(parts.cheap.map(entry));
        if (parts.cold.length) list = list.concat([{ heading: true, label: "Cold: loads the whole context again" }], parts.cold.map(entry));
        self.fillMenu(menu, list);
      } });
    }
    var targets = this.targetsExcept(g.key);
    if (targets.length) {
      entries.push({ sep: true });
      entries.push({ label: "Merge into…", fn: function (menu) {
        self.fillMenu(menu, targets.map(function (t) {
          return { label: t.name, fn: function () {
            self.closeLock(true);
            self.act("/units/merge", { from: g.key, into: t.key }, "Merged " + g.name + " into " + t.name + ".");
          } };
        }));
      } });
    }
    // Moving up or down is the keyboard alternative to dragging the handle.
    var ks = this.peerKeys(g);
    var at = ks.indexOf(g.key);
    entries.push({ sep: true });
    if (at > 0) {
      entries.push({ label: "Move up", fn: function () {
        var k = ks.slice(); k.splice(at, 1); k.splice(at - 1, 0, g.key);
        self.closeLock(false); self.setOrder(self.fullOrder(g, k), ctl);
      } });
    }
    if (at >= 0 && at < ks.length - 1) {
      entries.push({ label: "Move down", fn: function () {
        var k = ks.slice(); k.splice(at, 1); k.splice(at + 1, 0, g.key);
        self.closeLock(false); self.setOrder(self.fullOrder(g, k), ctl);
      } });
    }
    if (g.key !== OTHER && g.key !== AMBIGUOUS) {
      entries.push(g.ongoing
        ? { label: "Make it a project", fn: function () {
            self.closeLock(true);
            self.act("/units/ongoing", { key: g.key, ongoing: false }, g.name + " is a project again, at the bottom of the ranking.");
          } }
        : { label: "Mark as ongoing", fn: function () {
            self.closeLock(true);
            self.act("/units/ongoing", { key: g.key, ongoing: true }, g.name + " is ongoing: above the projects, without a rank.");
          } });
    }
    entries.push({ label: "Park", fn: function () {
      self.closeLock(true);
      self.act("/units/park", { key: g.key }, { text: "Parked " + g.name, undo: { key: g.key, name: g.name } });
    } });
    if (!g.auto && g.key !== OTHER && g.key !== AMBIGUOUS) {
      entries.push({ label: "Archive…", fn: function (menu) {
        self.fillMenu(menu, [
          { heading: true, label: "Archive " + g.name + "? It leaves the board; its page is kept and it can be unarchived." },
          { label: "Yes, archive", fn: function () {
            self.closeLock(true);
            self.act("/units/archive", { key: g.key }, "Archived " + g.name + ".");
          } },
          { label: "Cancel", fn: function () { self.closeLock(true); } }
        ]);
      } });
    }
    if (!g.auto) {
      // Deleting removes the file (git keeps the history): confirm in the menu.
      entries.push({ sep: true });
      entries.push({ label: "Delete…", danger: true, fn: function (menu) {
        self.fillMenu(menu, [
          { heading: true, label: "Delete " + g.name + "? Its sessions go back to their repo group." },
          { label: "Yes, delete", danger: true, fn: function () {
            self.closeLock(true);
            self.act("/units/delete", { key: g.key }, "Deleted " + g.name + ".");
          } },
          { label: "Cancel", fn: function () { self.closeLock(true); } }
        ]);
      } });
    }
    this.openMenu(host, ctl, entries);
  };

  // ---- sync status (scripts/unitsync.py shape): last result, the standing MR, "Sync now"

  function hhmm(iso) {
    var m = /T(\d\d:\d\d)/.exec(iso || "");
    return m ? m[1] : "";
  }

  // syncRunning: a sync started from this page that has not answered yet, or one the server
  // says is running (also one started elsewhere).
  P.syncRunning = function (s) { return !!(this.syncing || (s && s.running)); };

  P.syncNow = function () {
    var self = this;
    this.syncing = true;
    this.sig = "";
    this.render();
    this.act("/sync/now", {}, null).then(function (j) {
      self.syncing = false;
      var st = (j && j.state && j.state.sync) || {};
      if (j && j.ok && !st.error) self.setNotice("Unit files synced" + (st.result ? ": " + st.result : "") + ".");
      self.sig = "";
      self.render();
    }, function () { self.syncing = false; self.sig = ""; self.render(); });
  };

  // syncInfo: the compact status in the summary line.
  P.syncInfo = function (s) {
    var self = this;
    var box = el("span", "cc-sync");
    if (this.syncRunning(s)) {
      box.classList.add("is-running");
      box.appendChild(el("span", "cc-sync-dot"));
      box.appendChild(el("span", "cc-sync-text", "syncing units…"));
      return box;
    }
    var text;
    if (s.error) return box;   // the error line below says it, once
    else if (s.lastRun) text = "units synced " + hhmm(s.lastRun);
    else text = "units not synced yet";
    var t = el("span", "cc-sync-text", text);
    if (s.error) t.classList.add("is-error");
    t.title = (s.result ? s.result + ". " : "") + (s.next ? "Next sync " + hhmm(s.next) + "." : "");
    box.appendChild(t);
    if (s.mr && /^https:\/\//.test(s.mr.url || "")) {
      box.appendChild(document.createTextNode(" · "));
      var a = el("a", "cc-sync-mr", "MR !" + s.mr.iid);
      a.href = s.mr.url;
      a.target = "_blank";
      a.rel = "noopener noreferrer";
      a.title = "Open the merge request with the unit file changes";
      box.appendChild(a);
    }
    if (!s.error) {
      box.appendChild(document.createTextNode(" · "));
      var b = el("button", "cc-link cc-sync-now", "Sync now");
      b.type = "button";
      b.title = "Push the unit file changes to the merge request now";
      b.addEventListener("click", function () { self.syncNow(); });
      box.appendChild(b);
    }
    return box;
  };

  // syncError: the failed sync's reason on a line of its own, with Try again.
  P.syncError = function (s) {
    var self = this;
    var w = el("div", "cc-sync-error");
    w.appendChild(el("span", "", "Unit sync failed: " + s.error + " "));
    var b = el("button", "cc-link", "Try again");
    b.type = "button";
    b.addEventListener("click", function () { self.syncNow(); });
    w.appendChild(b);
    return w;
  };

  // ---- start -----------------------------------------------------------------

  // One listener for all mounts, on window in the capture phase so that a host page that
  // binds the same keys does not also act on a key we handled. The first visible mount acts.
  window.addEventListener("keydown", function (e) {
    for (var i = 0; i < instances.length; i++) {
      if (!instances[i].visible()) continue;
      if (instances[i].key(e)) {
        e.preventDefault();
        e.stopImmediatePropagation();
      }
      return;
    }
  }, true);

  document.addEventListener("visibilitychange", function () {
    if (document.hidden) return;
    instances.forEach(function (c) { c.poll(); });
  });

  // mountAll drops mounts that left the document and mounts new ones, never twice.
  function mountAll() {
    instances = instances.filter(function (c) {
      if (document.contains(c.root)) return true;
      c.destroy();
      return false;
    });
    var nodes = document.querySelectorAll("[data-cc-cockpit]");
    for (var i = 0; i < nodes.length; i++) {
      if (nodes[i].getAttribute("data-cc-ready")) continue;
      instances.push(new Cockpit(nodes[i]));
    }
  }
  if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", mountAll);
  else mountAll();
  // Mounts added or removed later: MkDocs Material's instant navigation swaps the page content
  // without a reload. The observer covers that; document$ is Material's own signal.
  if (window.MutationObserver) {
    var pending = false;
    new MutationObserver(function () {
      if (pending) return;
      pending = true;
      setTimeout(function () { pending = false; mountAll(); }, 0);
    }).observe(document.documentElement, { childList: true, subtree: true });
  }
  if (window.document$ && typeof window.document$.subscribe === "function") {
    window.document$.subscribe(mountAll);
  }
})();

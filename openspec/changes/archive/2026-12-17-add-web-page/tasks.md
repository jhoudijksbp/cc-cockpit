# Tasks

## 1. Stores (session-priority, inbox)

- [x] 1.1 `priority.Store` remembers the file's mtime and size; `Get` and `Set` re-read when it
  changed, and `Set` re-reads before it writes. Verify: store tests with two Stores on one file.
- [x] 1.2 The same for `names.Store`. Verify: store tests.

## 2. Server (web-page)

- [x] 2.1 `cockpit web [--listen] [--origin]...`: loopback only, a non-loopback `--listen` is an
  error. Verify: `ValidateListen` and `ValidateOrigin` tests.
- [x] 2.2 Host check on every request; Origin rules, CORS and preflight, JSON content type and
  size limit on the API. Verify: handler tests for each scenario in the spec.
- [x] 2.3 `GET /state`: the feed fetched per request, grouped by preset (shared folder, automatic
  group, order), `counts`, `presetErrors`, and `feed: "unreachable"` with the error. Verify: grouping tests.
- [x] 2.4 `POST /priority`, `/name` (renames the tmux window) and `/go`, answering with the new
  state or the reason. Verify: handler tests with fakes for the stores and tmux.
- [x] 2.5 Static files embedded and served at `/`, `/cockpit.js`, `/cockpit.css`. Verify: test.

## 3. Page (web-page)

- [x] 3.1 Mount on `data-cc-cockpit`, poll every 2 s, pause while hidden, render the summary
  line and group cards without losing selection, an open rename field or an open menu.
- [x] 3.2 Row: priority badge and menu, state, title, branch, time in state, stats, agents,
  rename button, the reason of a failed jump.
- [x] 3.3 Keys in the capture phase; `n`, `e`, `p` left alone. Verify: no key acts in a field
  or with a modifier.
- [x] 3.4 Scoped CSS with light and dark colours, also under MkDocs Material's slate scheme.

## 4. README

- [x] 4.1 A "Web page" section under Use.

## 5. Preset name as default (inbox, web-page)

- [x] 5.1 `names.Automatic(name, cwd, id)` and `names.Default(presets, cwd)`, with the matching of
  repo to preset in one place (`presets.ForRepo`) that the page's grouping uses too. Verify:
  table tests.
- [x] 5.2 Inbox rows and preview, P1 notifications and the page's title use: user's name, else
  Claude's non-automatic name, else the default name. Verify: inbox and handler tests.
- [x] 5.3 Clearing a name (inbox `r`, `POST /name`) renames the tmux window to the name the row then shows
  (one pane only; no pane is no error). Verify: tests with fake runners.
- [x] 5.4 README: the `r` row and the page's rename row.

## 6. On the Mac

- [x] 6.1 (Mac) Run `cockpit web`, open `http://127.0.0.1:47233` and check the groups against
  your presets, including a session in no preset.
- [x] 6.2 (Mac) Set a priority on the page and see it in the inbox; set one in the inbox and see
  it on the page. Both ways, without one undoing the other.
- [x] 6.3 (Mac) Rename on the page: the row, the inbox and the tmux window all show the name.
- [x] 6.4 (Mac) Click a row and press `Enter`: tmux shows that session's pane.
- [x] 6.5 (Mac) Embed `<div data-cc-cockpit data-helper="http://127.0.0.1:47233">` in a page on
  another origin and run `cockpit web --origin <that origin>`: it works; without `--origin` the
  calls are refused. Check that the host's own keys (`p`, `n`) still work.
- [x] 6.6 (Mac) Clear a name on the page and in the inbox: the row shows the preset's name and the
  tmux window is renamed to it. A session Claude calls `<folder>-1d` shows the preset name, and
  a session you named with `/name` in Claude Code shows that.

# Design

## Context

The inbox runs inside tmux and reads the feed on `127.0.0.1:47231`. The page needs the same
data and the same two small stores (`priorities.json`, `names.json`), from a second process.

## Decisions

### W1. Own port 47233, loopback only
The feed has 47231. A separate port keeps the page apart from it, and the page never speaks to
the feed from the browser: the server fetches it per request and hands the browser one `/state`.
`--listen` with a non-loopback address is refused. The server can switch tmux to a pane and
rename windows, so it must not be reachable from the network.

### W2. Host and Origin checks
A browser on the same machine can still be turned against a loopback server.

- DNS rebinding: a hostile name that resolves to 127.0.0.1 gets past the same-origin rules but
  still sends its own name as `Host`. Every request therefore needs a local `Host`
  (`127.0.0.1`, `localhost` or `[::1]`, with the server's port), else 403.
- Cross-site requests: a page on another site can POST to `http://127.0.0.1:47233/go` with a
  simple request, and the server would act. API routes therefore check `Origin`: it must be the
  server's own origin or one given with `--origin`. A POST without `Origin` is refused. `GET
  /state` may omit it, because browsers omit `Origin` on a same-origin GET, but a state with
  session titles is still not given to a foreign `Origin`.
- Static files (`/`, `/cockpit.js`, `/cockpit.css`) hold nothing private and only need the
  `Host` check.
- An embedding page is another origin (`http://127.0.0.1:8000`), so its calls are cross-origin.
  It works only when the user lists that origin exactly with `--origin`; the server then answers
  with `Access-Control-Allow-Origin` for that origin and `Vary: Origin`, and answers the
  preflight. A refused request gets no CORS header. There is no wildcard.
- POST bodies must be `application/json` (415 otherwise), at most 4 KiB, malformed JSON is 400.
  JSON content type also forces a preflight from other origins, a second line of defence.

### W3. Grouping by preset, by folder base name
The feed knows a session's working directory inside the container (`/workspaces/<base>`), not
the host folder. claude-docker mounts `<folder>` at `/workspaces/<base>`, so a session belongs to
the preset whose folder has that base name as its repository. The limits:

- two presets on one folder (say, with different options) share a group, named `a / b`, because
  the session does not say which started it. Launch options are not in the feed yet; when they
  are, the group can split.
- two folders with the same base name in different places would merge too. The presets file is
  the user's and rare enough that this is accepted.
- a session in no preset gets an automatic group named after its repository, marked `auto`.
- only groups with live sessions are shown. Groups are ordered by their most urgent session, so
  the top of the page is the top of the inbox.

Presets are read on each `/state`: the file is small, and an edit shows within two seconds.

### W4. Static files embedded, no build step
`//go:embed` puts `index.html`, `cockpit.js` and `cockpit.css` in the binary: one file to
install, nothing to serve from disk, and no Node toolchain in a repository that is Go and shell.
The script is plain JavaScript in one function, with no framework and no external request.

### W5. Embeddable mount, scoped CSS
The script mounts on every element with `data-cc-cockpit`; `data-helper` names the API base URL
(same origin when empty). All CSS sits under the `.cc-cockpit` class the script adds, with its
colours as custom properties, light and dark (`prefers-color-scheme`, and MkDocs Material's
`[data-md-color-scheme="slate"]`). The host page's styles then do not break the page, and the
page's styles do not leak.

### W6. Hotkeys in the capture phase
A host such as MkDocs Material binds `n`, `p`, `.`, `/`, `s` and `f` on the document. The page
listens on `window` in the capture phase and, for a key it handles, calls `preventDefault()` and
`stopImmediatePropagation()`, so the host does not also act. Keys do nothing while the user types
in a field, with Ctrl, Meta or Alt held, or when no mount is visible.

`n`, `e` and `p` are not bound: those features are not in the page yet, and a key the page does
nothing with must reach the host. They are bound when the features arrive.

### W7. Stores reload when the other process wrote
Both stores read their file once, at open. With two writers that goes wrong: the inbox sets P1,
the page still holds the old file and its next `Set` writes the old state back. The stores
remember the file's modification time and size; `Get` and `Set` re-read when either changed, and
`Set` re-reads before it writes. A stat per call is cheap against a poll every two seconds. This
narrows the race window to one write; two writes in the same instant can still lose one, which
for a priority nobody notices.

### W8. The preset name is the default name; automatic names are not names
Clearing a name used to fall back to Claude Code's `billing-api-1d`, while the tmux window kept
the last name. The user prefers the inbox in sync with tmux, and a session started from a preset
without a name already gets a window named after the preset (`hub.Launch`), so the preset name is
the natural default. `names.Automatic` recognises the two names nobody chose (Claude's
`<folder>-<2 hex>`, the feed's `<repo>-<4 of the ID>`); they are skipped in favour of the default,
which is the first preset in file order for the repo (the matching the page's grouping uses, in
`presets.ForRepo`), else the repo. A name the user typed in Claude Code (`/name`) still shows. A
real name of the shape `<folder>-<2 hex>` cannot be told from Claude's and counts as automatic.
Trade-off: two sessions of one preset share the preset name in the name column; the page's title
line and the inbox's place column tell them apart, and the user can name them. On clearing, the
window gets the name the inbox row then shows (Claude's own when it set one with `/name`, else the
default), so the two never differ.

## Risks

- A running browser tab keeps polling the feed through the server only while visible; a hidden
  tab costs nothing.
- `--origin` widens who may drive the server: the user adds only sites they run themselves.

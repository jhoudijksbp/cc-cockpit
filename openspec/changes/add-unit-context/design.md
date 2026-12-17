# Design

## C1. Everything stays in the units folder, as Markdown

`cockpit web` is the only writer of unit files now (the older Python helper is retired), so new
keys need no parity work. Context still goes in plain Markdown beside the unit files: a units
folder is often also a documentation site, and documents there are pages people read and search.
No database, no second store.

## C2. Instructions are a body section, not frontmatter

The frontmatter is rewritten by the server; the body is the user's. Instructions are prose that
people edit by hand, so they are the `## Instructions` section of the body (up to the next `##`).
A unit without the section has no instructions. The server never writes this section.

Instructions sit one layer above what Claude already has: a repo's `CLAUDE.md` says how the code
works, memory says how the user works, skills say how to do a kind of task. A unit says what this
piece of work is, why it matters, who is involved and what is known, across its repos. Instructions
should not repeat a repo's `CLAUDE.md`; the README says so where it explains the section.

## C2a. References are for the AI to reach

A reference only adds context when the session can open it. A `path` link points at something a
session can read (mapped to `/workspaces/<repo>` when it is one of the session's folders); a URL
link is something it can fetch or open with a connector. A name, a channel or a meeting is only a
pointer: what matters from it belongs in the unit body or a task document, summarised.

## C3. A task's document is linked from the task line

Tasks are identified by `{line, raw}` today, and `task_sessions` stores the task's text: both break
when a task is edited. A document needs a durable tie, so the task line carries it: a Markdown link
at the end of the line whose target is `<slug>/<name>.md` inside the units folder. The link
survives edits and reordering, renders as a link on a documentation site, and is visible to anyone
reading the file. The task syntax (owner, waiting on, due) is unchanged; the link is not part of the
task's text. `<name>` is derived from the task text when the document is created and never changes.
Ticking a task keeps its document.

## C4. Sessions pull context through a route; the hook makes that automatic

`GET /session/context?id=<id>&cwd=<dir>` answers `{ok, unit, instructions, references, task}`.
It follows the `/session/tasks` rules (no `Origin`, `host.docker.internal` accepted, 404 without
units). It resolves the unit like the page does: the session's unit by `sessions`, else its task
start, else the one active unit that claims the repo of `cwd`.

The hook runs at SessionStart (`startup` and `resume`). It reads the session ID and `cwd` from its
input, calls the route with a 3 s timeout, and prints the answer as `additionalContext`. On any
failure it prints nothing and exits 0: a missing cockpit must never break a session.

## C5. The start race

A session's SessionStart hook runs before the feed sees the session, so a session started from the
page for a task is not yet claimed when the hook asks. The server already holds each pending start
(pane, unit and task) until the session shows up; it also keeps the start's first folder. The route
matches an unknown ID against pending starts by repo (the container's `/workspaces/<repo>` against
the last folder of that host path); with one match it answers
that unit and task. With none it
falls back to the repo rule; with several it answers the unit only when they share one.

## C6. The hook is one command in claude-docker's settings

The hook is a single shell command in `~/.claude/settings.docker.json`, not a script in the volume:
the feed image is `FROM scratch` (no shell to write a file with), and one command needs nothing in
the container but `sh`, `sed` and `curl`. It reads the session ID from its input (falling back to
`$CLAUDE_CODE_SESSION_ID`), asks `GET /session/context?format=text` with a 3 s limit and prints the
answer, which Claude Code adds to the session's context; on any failure it prints nothing and exits 0.
A marker in the command (`cc-cockpit-unit-context`) finds it again. The entry has no matcher, so it
also runs after `/clear` and a compaction, when the context is gone.

`cockpit hook install|uninstall|print` edits the file: Go keeps its key order and the user's other
hooks, writes a dated backup first and changes nothing when the entry is already there; `install.sh`
and `uninstall.sh` call it (the Mac has no JSON tool to rely on). The URL is `host.docker.internal`
at the port of the config's new `listen=` key, which `cockpit web` also uses when no `--listen` is
given (the flag still wins). A setup that passes `--listen` should move it to the config, or the hook
points at the wrong port; `install.sh` reruns after a change.

claude-docker reads `settings.docker.json` only when it exists; otherwise the settings in the
volume apply, and `install.sh` never touches those. So when the file does not exist, `install.sh`
creates nothing: it prints the entry (`cockpit hook print`) and where to add it. Creating the file
would silently replace the user's volume settings for every container.

## C7. Size limits

What goes into a session's context is capped: instructions 8 KB, references 4 KB, the task
document 16 KB; a longer one is cut with a note saying where the full file is.

## C8. A session outside a unit gets a note, not context

A repo in no unit has an automatic group on the page, which has no file and so no context. That is
today's situation, not a new problem. The route answers `{ok: true, unit: null, note}` and the hook
passes the note on: the repo is in no context unit (or in several, naming them), and it can be
assigned on the cockpit page. Claude can then say so instead of working without knowing. An
automatic group still becomes a unit file when a session is started from it, as today.

## C9. Paths open in Finder

A `path` reference is shown, passed on to sessions, and opened from the page: `POST /units/links/open`
runs `open <path>` on the Mac. Only an absolute path inside the user's home folder that exists is
opened (the same home rule as resume folders); anything else is refused.

## C10. Decided in review

- Documents sit beside the unit file: `<units>/<slug>/<name>.md`.
- No upstream review first: the page and its routes are owned here.

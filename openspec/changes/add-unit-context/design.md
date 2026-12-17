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

## C4. Sessions pull context through a route, by command

`GET /session/context?id=<id>&cwd=<dir>` answers `{ok, unit, instructions, references, task}`
(Markdown with `format=text`). It follows the `/session/tasks` rules (no `Origin`,
`host.docker.internal` accepted, 404 without units). It resolves the unit like the page does: the
session's unit by `sessions`, else its task start, else the one active unit that claims the repo of
`cwd`.

A session gets it with `/cu:context`, a command in the `cu` Claude Code plugin that this repository
ships as a marketplace (`plugins/cu/`). A plugin is installed once (in claude-docker, in the shared
volume) and updates with the repository, so the command changes in the same commit as its routes;
no copy in a dotfiles or ai-wingman repo to drift. `/unit-tasks` moves into it as `/cu:update`. The
port is written in the commands (they try 47233, then 47232, or `$CC_COCKPIT_URL`). A line in the
user's global `CLAUDE.md` can ask Claude to run it at the start of a session.

## C5. The start race

A session that asks right at its start may not be in the feed yet, so a session started from the
page for a task is not yet claimed. The server already holds each pending start (pane, unit and
task) until the session shows up; it also keeps the start's repo (the last folder of its first
folder). An unknown session gets the unit and task of the one pending start for the repo of its
`cwd` that no other session has asked for, and that start is then its own: a second session in the
same repo never gets the first one's task. With no such start it falls back to the repo rule.

## C6. The automatic hook is opt-in

The goal is the right context without asking, and the one place a command cannot reach is a
compaction or `/clear`: the context is gone and nobody remembers to load it again. A SessionStart
hook covers that, but a hook only runs when a settings file lists it, and claude-docker reads
`~/.claude/settings.docker.json` only when it exists (else the volume's settings, which this repo
never touches). Wiring that into `install.sh` costs a settings editor, backups, an uninstall path
and a port setting, for a file many users do not have. So `install.sh` does not install it.

`cockpit hook install|uninstall|print` does it for whoever wants it: one shell command (no script
in the volume: the feed image is `FROM scratch`), found again by a marker; it asks
`GET /session/context?format=text` with a 3 s limit and prints the answer, which Claude Code adds to
the context, and on any failure prints nothing and exits 0. The entry has no matcher, so it also runs
after `/clear` and compaction. The Go editor keeps the file's key order and the user's hooks, writes
a dated backup first, never creates the file, and changes nothing when the entry is there. `--url`
names the server (default `http://host.docker.internal:47233`). The text answer is empty for a
session outside a unit, so the hook adds nothing to sessions that have nothing to do with units.

## C7. Size limits

What goes into a session's context is capped: instructions 8 KB, references 4 KB, the task
document 16 KB; a longer one is cut with a note saying where the full file is.

## C8. A session outside a unit gets a note, not context

A repo in no unit has an automatic group on the page, which has no file and so no context. That is
today's situation, not a new problem. The route answers `{ok: true, unit: null, note}`: the repo is
in no context unit (or in several, naming them), and it can be assigned on the cockpit page.
`/cu:context` says so in one line. The text form (the hook's) is empty then: a note at every start,
clear and compaction of every unrelated session would be noise. An
automatic group still becomes a unit file when a session is started from it, as today.

## C9. Paths open in Finder

A `path` reference is shown, passed on to sessions, and opened from the page: `POST /units/links/open`
runs `open <path>` on the Mac. Only an absolute path inside the user's home folder that exists is
opened (the same home rule as resume folders); anything else is refused.

## C9a. Documents stay in their unit

A task line is hand-editable, so its link could name another unit's folder. Only a document in the
task's own unit folder is read for a session or appended to; another link is ignored when reading
and refused when appending.

## C10. Decided in review

- Documents sit beside the unit file: `<units>/<slug>/<name>.md`.
- No upstream review first: the page and its routes are owned here.

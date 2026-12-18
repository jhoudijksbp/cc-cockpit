# Design

## C1. Everything stays in the units folder, as Markdown

`cockpit web` is the only writer of unit files. Context is plain Markdown in the unit file: a units
folder is often also a documentation site. No database, no second store.

## C2. The page is the body, handed over whole

The unit's page is its file's body: what the work is, where the rest of it is, where learnings go,
and its tasks as lines. A session gets all of it, as it is in the file (CRLF read as LF). The server
does not pick sections, summarise or cut: what a session cannot take whole is a page that has grown
too big, and the model's answer to that is to move text to a source the page names. A source
(a repo, a link, a path, a wiki) is read by the session when the work needs it; the cockpit does
not fetch it. The frontmatter is the cockpit's own and is not part of the page (`links` come
alongside it in the answer).

## C3. Tasks are lines, not documents

The first version gave a task its own document, linked from the task line. The model has no
documents per task: tasks are lines on the page, and what is known about the work is on the page
or in a source it names. The `[doc](<slug>/<name>.md)` suffix, its creation and append routes,
`doc_template` and the page's "Create document" are gone. A task line that still ends in such a
link keeps it as part of its text.

## C4. Sessions pull context through a route

`GET /session/context?id=<id>&cwd=<dir>` answers `{ok, unit, slug, page, bytes, links, task, note}`
(Markdown with `format=text`: name, task, page, links). It follows the `/session/tasks` rules (no
`Origin`, `host.docker.internal` accepted, 404 without units). It resolves the unit like the page
does: the session's unit by the unit state, else its task start, else the one active unit that
claims the repo of `cwd`. `/cu:context` (the `cu` plugin) fetches it on demand.

## C5. The start race

A session that asks right at its start may not be in the feed yet. The server holds each pending
start (unit, task and the repo of its first folder) until the session shows up. An unknown session
gets the unit and task of the one pending start for the repo of its `cwd` that no other session has
asked for, and that start is then its own. With no such start it falls back to the repo rule.

## C6. Loading at start belongs to a plugin

A command does not run after `/clear` or compaction. A SessionStart hook does, and it now ships as
the optional `cu-auto` plugin, which asks `GET /session/context?format=text`. The server has no hook
installer any more: a plugin is installed and updated like `cu`, and it does not edit the user's
settings files.

## C7. A session outside a unit, or in a closed one, gets a note

A repo in no unit has an automatic group on the page, which has no file and so no page. The route
answers `{ok: true, unit: null, note}`: the repo is in no context unit (or in several, naming
them). A unit with status `closed` gives `unit: null` and the note `the context unit <name> is
closed`: its page is a source now (model statement 11). The text form is empty for both: a note at
every start of every unrelated session would be noise.

## C8. A page change is proposed, approved, then applied

A session never changes the page on its own (statement 9). It proposes the wording, the owner
approves it in the session, and the session then sends the approved change to
`POST /session/page/edit {id, edits: [{old, new}]}`. The route is a plain applier: it does not judge
the content.

- Exact text: each `old` must occur exactly once in the body as it is when that edit is applied
  (so edits can build on each other); `old: ""` appends; `new: ""` removes. A missing or ambiguous
  `old` refuses the whole request, naming the edit, instead of guessing.
- All or nothing, 1 to 20 edits; `old`/`new` at most 16 KB each, the body at most 256 KB, no control
  characters other than tab and newline (`\r\n` becomes `\n`).
- Body only: the file's bytes up to the body are kept as they are, so hand-written frontmatter
  (comments, key order) survives. Written atomically.
- Tasks are not edited here: an edit whose text holds a task line, or that would change one, is
  refused with "tasks are changed with /session/tasks", so the task routes' `{line, raw}` checks and
  the task limits stay the only way to change tasks.
- A closed unit is refused, like it gets no context.
- Same access rules as the other `/session/*` routes: no `Origin`, a local Host or
  `host.docker.internal`, the session live in the feed and in a unit with a file.

## C9. Paths open in Finder

A `path` link is shown, passed on to sessions, and opened from the page: `POST /units/links/open`
runs `open <path>` on the Mac. Only an absolute path inside the user's home folder that exists, and
that the unit lists, is opened; anything else is refused.

## C10. Decided in review

- No upstream review first: the page and its routes are owned here.
- The model is the reference, not the first version of this change.

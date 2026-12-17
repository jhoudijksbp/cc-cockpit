## 1. Unit files: instructions, path links, task documents

- [x] 1.1 `internal/units`: read the `## Instructions` section (up to the next `##`) into the unit; unit tests for present, absent, last section and a heading inside a code block
- [x] 1.2 `internal/units`: accept link kind `path` (absolute path, kept as written); tests for a valid path, a relative path refused, and round-trip through the frontmatter writer (golden output unchanged for existing kinds)
- [x] 1.3 `internal/units`: parse a trailing `[doc](<slug>/<name>.md)` link off a task line into the task's document, not its text, owner, waiting-on or due; tests with each tag combination and a link elsewhere in the line (stays text)
- [x] 1.4 `internal/units`: keep the document link when a task is edited, moved or ticked; tests on the existing edit, reorder and done operations
- [x] 1.5 `internal/units`: create a task document (name from the task text, unique within the unit folder, never renamed) from `doc_template=<file>` (default `templates/task.md` beside the unit template, else a built-in body) and add the link to the task line; refuse when the task has one; tests for both, and for a stale `{line, raw}`

## 2. Page and its routes

- [x] 2.1 `/state`: carry each unit's instructions and each task's document path; test in `internal/web`
- [x] 2.2 `POST /units/tasks/doc` creates a task's document (answers `{ok, state}` or `{ok: false, reason}`); route test
- [x] 2.3 `POST /units/links/open` opens a `path` link with `open` through the Runner; only an existing absolute path inside home; route tests for accepted, outside home, missing and relative paths
- [x] 2.4 `cockpit.js`: instructions collapsed per unit, a document mark on tasks with "Create document" in the task menu, `path` links clickable (Finder); check in headless Chromium (see project memory) on a units folder with each case
- [x] 2.5 README: the `## Instructions` section (and that it does not repeat a repo's CLAUDE.md), `path` links, task documents and `doc_template`; reviewed against the specs

## 3. Context for sessions

- [x] 3.1 Keep the start's first folder in each pending start; existing pending tests still pass, plus one that checks the folder is kept
- [x] 3.2 `GET /session/context?id=&cwd=`: resolve by session, then by a single pending start for the repo of `cwd`, then by the one active unit with that repo; answer instructions, references (links plus `## References` text) and task with document; `unit: null` with a note for none or several units; caps of 8/4/16 KB with a note naming the file; route tests for each scenario in the spec, including `Origin` refused and the `host.docker.internal` Host
- [x] 3.3 `POST /session/docs/append {id, text}`: append to the session's task document, creating it when missing; refuse no task and text over 16 KB; route tests
- [x] 3.4 README: the session routes and what a session gets at start

## 4. Getting the context into sessions

- [x] 4.1 `/session/context?format=text` renders the context as Markdown, empty for a session outside a unit; route tests
- [x] 4.2 `plugins/cu/commands/context.md`: the `/cu:context` command (tries `$CC_COCKPIT_URL`, ports 47233 and 47232; one line on no unit, a refusal or an unreachable cockpit); in the `cu` plugin, with `/cu:update` (was ai-wingman's `/unit-tasks`)
- [x] 4.3 `cockpit hook install|uninstall|print` (opt-in, not run by `install.sh`): one shell command in an existing `settings.docker.json` (key order and the user's hooks kept, dated backup, idempotent, never creates the file); Go tests on settings files with the user's own hooks, and the command run with `sh` against a stub server (answer, ID from the environment, no ID, server down)
- [x] 4.4 Review fixes: a pending start goes to one session only; no text for a session outside a unit; appends written last; only the task's own unit folder is read or appended to; tests for each
- [x] 4.2a The repository is a plugin marketplace (`.claude-plugin/marketplace.json`) with the `cu` plugin; `claude plugin validate .` passes
- [ ] 4.5 (Mac) Install the `cu` plugin (`/plugin install cu --marketplace jhoudijksbp/cc-cockpit`), start a session from the page for a task with a document, run `/cu:context`, and check Claude knows the unit, the task and the document; run it in a repo in no unit and check the note
- [ ] 4.6 (Mac, optional) `cockpit hook install --url http://host.docker.internal:<port>`; start a session and check the context arrives without a command; stop `cockpit web` and check a session still starts within 3 s

## Workflow follow-up

- Land on SWB as its own merge commit; refresh the SWB → main PR.
- In the cc-cockpit unit: close task 4, and task 1 (share context between sessions) if the user agrees it is covered.
- The user's global `CLAUDE.md` (their file): a line asking Claude to run `/cu:context` at the start of a session.
- Task 3 (`/cu:update`) uses `/session/context` and `/session/docs/append`.

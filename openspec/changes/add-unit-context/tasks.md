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

## 4. The SessionStart hook

- [x] 4.0 Config key `listen=<addr>`: `cockpit web` uses it when `--listen` is not given (flag wins; loopback only, as the flag); config tests for set, unset and flag-wins; README

- [x] 4.1 The hook: one shell command (session ID from its input, else `$CLAUDE_CODE_SESSION_ID`; `GET /session/context?format=text` with a 3 s timeout; nothing and exit 0 on any failure), built and checked by `internal/hook`; `/session/context?format=text` renders the context as Markdown; tests run the command with `sh` against a stub server (answer, ID from the environment, no ID, server down)
- [x] 4.2 `cockpit hook install|uninstall|print` edits `settings.docker.json` (key order and the user's hooks kept, dated backup, idempotent, never creates the file); `install.sh` installs it when the file exists and prints it otherwise, `uninstall.sh` removes it; Go tests on settings files with the user's own hooks, run twice; `tests/install_test.sh` checks both paths
- [ ] 4.3 (Mac) Run `install.sh`, start a session from the page for a task with a document, and check that Claude knows the unit, the task and the document at its first turn; start one in a repo in no unit and check the note
- [ ] 4.4 (Mac) Stop `cockpit web`, start a session, and check it starts within 3 s without unit context

## Workflow follow-up

- Land on SWB as its own merge commit; refresh the SWB → main PR.
- In the cc-cockpit unit: close task 4, and task 1 (share context between sessions) if the user agrees it is covered.
- ai-wingman's `serve.sh`: move `--listen 127.0.0.1:47232` to `listen=` in the cockpit config, then rerun `install.sh`.
- Task 3 (`/cu:update`) uses `/session/context` and `/session/docs/append`.

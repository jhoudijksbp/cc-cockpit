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
- [ ] 2.4 `cockpit.js`: instructions collapsed per unit, a document mark on tasks with "Create document" in the task menu, `path` links clickable (Finder); check in headless Chromium (see project memory) on a units folder with each case
- [ ] 2.5 README: the `## Instructions` section (and that it does not repeat a repo's CLAUDE.md), `path` links, task documents and `doc_template`; reviewed against the specs

## 3. Context for sessions

- [ ] 3.1 Keep the start's first folder in each pending start; existing pending tests still pass, plus one that checks the folder is kept
- [ ] 3.2 `GET /session/context?id=&cwd=`: resolve by session, then by a single pending start for the repo of `cwd`, then by the one active unit with that repo; answer instructions, references (links plus `## References` text) and task with document; `unit: null` with a note for none or several units; caps of 8/4/16 KB with a note naming the file; route tests for each scenario in the spec, including `Origin` refused and the `host.docker.internal` Host
- [ ] 3.3 `POST /session/docs/append {id, text}`: append to the session's task document, creating it when missing; refuse no task and text over 16 KB; route tests
- [ ] 3.4 README: the session routes and what a session gets at start

## 4. The SessionStart hook

- [ ] 4.0 Config key `listen=<addr>`: `cockpit web` uses it when `--listen` is not given (flag wins; loopback only, as the flag); config tests for set, unset and flag-wins; README

- [ ] 4.1 Hook script: read `session_id` and `cwd` from stdin, call `/session/context` with a 3 s timeout, print `additionalContext` (unit, instructions, references, task and document, or the note); print nothing and exit 0 on any failure; shell tests with a stub server for a normal answer, a note, a timeout and a refusal
- [ ] 4.2 `install.sh`: write the hook into `/root/.claude/cockpit/` in the volume through a one-off container, with the URL from the config's `listen` (default port 47233); add one SessionStart entry to an existing `~/.claude/settings.docker.json` with a backup and only when missing, and only print the entry when the file does not exist; `uninstall.sh` removes exactly that entry and the hook; tests on a copy of a settings file with the user's own hooks, run twice
- [ ] 4.3 (Mac) Run `install.sh`, start a session from the page for a task with a document, and check that Claude knows the unit, the task and the document at its first turn; start one in a repo in no unit and check the note
- [ ] 4.4 (Mac) Stop `cockpit web`, start a session, and check it starts within 3 s without unit context

## Workflow follow-up

- Land on SWB as its own merge commit; refresh the SWB → main PR.
- In the cc-cockpit unit: close task 4, and task 1 (share context between sessions) if the user agrees it is covered.
- ai-wingman's `serve.sh`: move `--listen 127.0.0.1:47232` to `listen=` in the cockpit config, then rerun `install.sh`.
- Task 3 (`/cu:update`) uses `/session/context` and `/session/docs/append`.

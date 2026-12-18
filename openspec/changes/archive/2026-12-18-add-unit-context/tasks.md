## 1. Unit files: the page and path links

- [x] 1.1 `internal/units`: `Unit.Body` is the file's body as it is; tests for the body whole (headings, a fenced block) and CRLF
- [x] 1.2 `internal/units`: accept link kind `path` (absolute path, kept as written); tests for a valid path, a relative path refused, and round-trip through the frontmatter writer
- [x] 1.3 `internal/units`: `OpenTasks` as before; a trailing link on a task line is task text

## 2. Page and its routes

- [x] 2.1 `POST /units/links/open` opens a `path` link with `open` through the Runner; only an existing absolute path inside home that the unit lists; route tests
- [x] 2.2 `cockpit.js`: `path` links clickable (Finder); `node --check` and headless Chromium (see project memory)
- [x] 2.3 README: the page whole, `path` links, tasks as lines, closed units

## 3. Context for sessions

- [x] 3.1 Keep the start's first folder in each pending start; tests
- [x] 3.2 `GET /session/context?id=&cwd=`: resolve by session, then by a single pending start for the repo of `cwd`, then by the one active unit with that repo; answer the page whole, bytes, links and task; `unit: null` with a note for none, several units, or a closed unit; route tests for each scenario, including `Origin` refused and the `host.docker.internal` Host
- [x] 3.3 `format=text`: name, task, page as it is, links; empty for no unit; route tests
- [x] 3.4 `POST /session/page/edit {id, edits}`: exact-text edits to the body only, all or nothing, with the refusals of the spec; unit tests (order, byte-identical frontmatter, each refusal, nothing written on refusal) and route tests (Origin, Host, method, limit, answers)
- [x] 3.5 README: the session routes, what a session gets, the page edit route

## 4. Getting the context into sessions

- [x] 4.1 `plugins/cu/commands/context.md`: `/cu:context`; in the `cu` plugin with `/cu:update` (the repository is a plugin marketplace, `.claude-plugin/marketplace.json`)
- [x] 4.2 (Mac) Install the `cu` plugin (`/plugin install cu --marketplace jhoudijksbp/cc-cockpit`), start a session from the page for a task, run `/cu:context`, and check Claude knows the unit, the task and the page; run it in a repo in no unit and check the note
- [x] 4.3 (Mac) Approve a page change in a session and check `/session/page/edit` writes it and leaves the frontmatter as it was

## Revised to the model, 2026-12-18

The first version of this change (never released) gave a session sections of the page and a
document per task. The owner's model of a context unit replaced that; the code and these artifacts
were revised in place.

- **Removed, task documents** (model: no documents per task): the `[doc](<slug>/<name>.md)` suffix
  on task lines (`Task.Doc`), creating and appending documents, `POST /units/tasks/doc`,
  `POST /session/docs/append`, `doc_template` (config, `web.Config.DocTemplate`,
  `Store.DocTemplate`), `UnitTask.Doc` in `/state`, and "Create document" and the doc mark on the
  page. Tests of these went with them.
- **Removed, sections and caps** (the page is handed over whole): `Section`, `Unit.Instructions`,
  `Unit.References`, `/state`'s `instructions` and the page's "▸ instructions" toggle, the answer's
  `instructions`, `references`, `document`, and the 8/4/16 KB caps.
- **Removed, `cockpit hook`**: the hook is the optional `cu-auto` plugin now.
- **Added**: `Unit.Body`; `page`, `bytes` and `links` in `/session/context`; a closed unit gives no
  context; `POST /session/page/edit`.
- **Kept**: `path` links and "open in Finder", the pending-start logic, the text form.

## Workflow follow-up

- Land on SWB as its own merge commit; refresh the SWB → main PR.
- The `cu` and `cu-auto` plugin commands follow the new answer (`page`, no `instructions`), in `plugins/`.

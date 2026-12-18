# Proposal

## Why

A context unit is one piece of work as its owner groups it. Today it lists the work's sessions,
repos, tasks and links, but a session started in it knows none of that: every session starts cold,
and what one session learned is lost to the next. The unit should have one page that every session
on the work gets, so sessions share context through the unit instead of through the user.

The owner's model (statements 2, 9 and 11 of "What a context unit is") sets the shape: the page is
handed to a session whole; a session never changes the page on its own, it proposes and the owner
approves; a closed unit's page is a source, not instructions. This change implements that.

## What Changes

- **The page is the unit file's body**, handed to a session whole: no `## Instructions` or
  `## References` sections cut out of it, no size caps.
- **Links**: the unit's `links` get a `path` kind for a folder or file on the Mac (repo paths,
  shared drives), next to the URL kinds that exist; the page opens it in Finder.
- **Context for sessions**: `GET /session/context?id=<session>&cwd=<dir>` answers the unit's name,
  the page, the links and, for a session started for a task, that task. A closed unit gives no
  context (`unit: null` with a note). `format=text` gives the same as Markdown.
- **Applying an approved page change**: `POST /session/page/edit` applies exact-text edits to the
  body of the session's unit, never to the frontmatter, all or nothing. Tasks stay with
  `/session/tasks`.
- **`/cu:context`**: a slash command in the `cu` plugin (`plugins/cu/`, this repository is its
  marketplace) that loads the context on demand. An optional `cu-auto` plugin loads it at every
  start, `/clear` and compaction.

## Out of scope

- `/cu:update` and the plugins themselves: they are written in `plugins/`, not by this change.
- Where the unit file lives (the owner's knowledge base) and when an automatic group becomes a
  unit file.
- Choosing which context is relevant to a session: every session in a unit gets the whole page.
- Editing the page in the cockpit: it is a Markdown file for an editor, or a session's approved
  edit.
- Pushing context into sessions that are already running.

## Capabilities

### New Capabilities

- `unit-context`: the page a session gets, how it gets it, and how an approved change reaches it.

### Modified Capabilities

None.

## Impact

- `internal/units`: `Unit.Body`, `path` links, the page edit op.
- `internal/web`: `/session/context`, `/session/page/edit`, `/units/links/open`; page rendering in
  `cockpit.js`.
- `cockpit hook`, task documents (`doc_template`, `/units/tasks/doc`, `/session/docs/append`) and
  the unit instructions toggle existed in the first version of this change and are removed (see
  `tasks.md`).

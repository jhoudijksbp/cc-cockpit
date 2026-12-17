# Proposal

## Why

A context unit is the right context for AI on one piece of work: a project or an ongoing area, as
the user groups their work. Today it lists the work's sessions, repos, tasks and links, but a
session started in it knows none of that: every session starts cold, and what one session learned
about a task is lost to the next. The unit should hold its context (what the work is, how to work
on it, where things are, and what is known about each task) and hand it to every session that
works in it, so sessions share context through the unit instead of through the user.

This is one half of a loop: sessions load the unit's context at start (this change) and write back
what they learned (`/cu:update`, a later change that uses this change's routes).

## What Changes

- **Unit instructions**: an `## Instructions` section in the unit body: how sessions should work in
  this unit. Written by hand; shown on the page and given to the unit's sessions.
- **References**: the unit's `links` get a `path` kind for a folder or file on the Mac (repo paths,
  shared drives), next to the URL kinds that exist; the page opens it in Finder. The body's `## References` section is passed
  on as text.
- **Task documents**: a task can have a document, a Markdown file in a folder named after the unit
  (`<units>/<slug>/<name>.md`). The task line points to it with a link at its end
  (`- [ ] Fix the checkout [doc](webshop/fix-checkout.md)`), so the document stays with the task
  when its text is edited or reordered. The page creates a document from a task (from a
  template), shows that a task has one, and opens it; writing it happens in an editor or a session.
- **Context for sessions**: `GET /session/context?id=<session>` answers the unit's name,
  instructions, references and, for a session started for a task, that task and its document.
  `POST /session/docs/append` lets a session write what it learned
  into its task's document.
- **`/cu:context`**: a slash command in the `cu` plugin (`plugins/cu/`, this repository is its marketplace)
  that loads the session's unit context through that route on demand, the way `/unit-tasks` reaches
  the task routes today. No install step and no settings change.
- **Opt-in hook**: `cockpit hook install|uninstall|print` adds or removes a SessionStart hook in
  `~/.claude/settings.docker.json` that loads the context automatically at start, resume, `/clear`
  and compaction. `install.sh` does not run it.

## Out of scope

- `/cu:update` (proposing tasks, links and documents from a session): a separate command that
  uses the routes from this change.
- Choosing which context is relevant to a session: every session in a unit gets the same bundle,
  cut at fixed sizes (design C7). Selection comes later.
- Editing documents or instructions on the page: they are Markdown files for an editor or a session.
- Pushing context into sessions that are already running (they get it at their next resume).
- Anything outside the units folder (Slack, mail): at most a reference.

## Capabilities

### New Capabilities

- `unit-context`: what a unit holds beyond grouping (instructions, references, task documents),
  how the page shows it, and how sessions get it (route and hook).

### Modified Capabilities

None.

## Impact

- `internal/units`: parse `## Instructions`, task document links and `path` links; create documents.
- `internal/web`: `/session/context`, `/session/docs/append`, `/units/tasks/doc`,
  `/units/links/open`; page rendering in `cockpit.js`.
- A new `cockpit hook` command and the `cu` plugin (`/cu:context`, and `/cu:update` moved here from ai-wingman's `/unit-tasks`); `install.sh` is unchanged.
- Units folders that are also a documentation site get one subfolder per unit with documents.

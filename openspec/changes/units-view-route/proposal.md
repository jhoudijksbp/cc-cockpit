# Proposal

## Why

A session in no unit (or in a repo several units claim) has no page, and the owner has to go to the
cockpit page to give it one. The cockpit can show the owner's units to the session so it can
propose the ones that fit the prompt; the owner picks, and nothing becomes a unit or moves without
that pick.

## What Changes

- One read view of the units (`version 1`): slug, name, kind, status, ongoing, rank, repos, file,
  summary, open tasks, in the order of the page, archived units left out.
- `cockpit units [--json] [--units <dir>]` prints it without a server.
- `GET /session/units` returns it; `POST /session/assign {id, unit}` puts a session that is in no
  unit, or in "Which unit?", into a unit, with the effect of a move on the page.
- `/cu:context` (plugin `cu` 0.3.0) proposes one to three fitting units when the answer has no
  unit, and assigns only on the owner's pick.

## Out of scope

Creating units, moving a session that is already in a unit, and any change to the page UI.

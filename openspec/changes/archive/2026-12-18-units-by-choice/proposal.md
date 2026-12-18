# Proposal

## Why

The owner's model of a context unit says: an automatic group (the grouping the page shows for the
sessions of a repository that no unit claims) is not a unit until the owner gives it a page, and
a unit can only be closed when no session works for it. The server broke both: starting a session
in an automatic group, or moving one to it, wrote a unit file for it as a side effect, and a unit
with running sessions could be deleted.

## What Changes

- **A file only by choice.** An automatic group becomes a unit file when the owner gives it content
  or a status that needs a page: rename, link, task, park, ongoing, merge into it, add a preset to it,
  or rank it above a unit. A session that merely starts in it or moves to it creates no file.
  - Start in an automatic group: no file, no pin, no `Rekey`. Only the launch is kept, in the unit
    state under the group's key (`repo:<name>`); it moves to the new slug when the group becomes a
    unit file, and the New session dialog suggests it for the group in the meantime.
  - Move to an automatic group: the session's pin and task link are dropped, so its repo puts it in the
    group. For a session of another repo that cannot work without a file: the move is refused with
    "give the group a name first to make it a context unit".
  - Reorder: the automatic groups below the last unit get no file; one the owner put above a unit
    does. Until now one reorder wrote a file for every automatic group on the page.
- **No delete with running sessions.** `/units/delete` is refused while the feed lists sessions
  shown in the unit: "this context unit has running sessions: end them or move them to another
  unit first". Merging stays allowed.
- Merging an automatic group into a unit drops the group's state entry (the repo joins the unit).

## Out of scope

- Closing by other means (`status: closed`, merge): unchanged.
- Tasks for a start in a group without a file: still refused ("unknown task").
- A session started from an automatic group in a folder of another repo shows in the group of that
  repo (before, a pin kept it in the started group).

## Capabilities

### Modified Capabilities

- `units-view`: "Sessions by unit" (an automatic group has no file and no pin).

### New Capabilities in units-view

- An automatic group becomes a unit by the owner's choice; a unit with running sessions is not deleted.

## Impact

- `internal/units`: `edit.go` (`materialise` moves the group's state, `unassignSession`), `write.go`
  (`opMove`, `opOrder`, `opMerge`, `opDelete`, `opCtx`), `session_ops.go` (`opStart`, `LaunchOf`).
- `internal/web/sessions_units.go`: the launch suggestion also reads the state of an automatic group.
- README (two sentences); tests that asserted a file after a start, a move or a reorder.

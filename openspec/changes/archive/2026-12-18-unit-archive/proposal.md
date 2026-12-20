# Proposal

## Why

`closed` was only a side effect of merging a unit into another. The owner wants done work kept as
a reference source, set and undone on purpose. The status is renamed `archived`, with archive and
unarchive operations.

## What Changes

- Status `closed` becomes `archived`. A file that says `status: closed` is read as archived
  (no file is rewritten to migrate).
- `POST /units/archive {key}`: sets `archived`. Refused for an automatic group, for a unit with
  running sessions, and for a unit that is archived already.
- `POST /units/unarchive {key}`: an archived unit becomes `active` at the bottom of the ranking.
- Merge archives its source, as it closed it before.
- An archived unit is treated as a closed one was: not on the board, claims no repository, gives a
  session no context, its page is not edited.

## Out of scope

Buttons and other UI for archive and unarchive.

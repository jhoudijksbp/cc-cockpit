# Design

## D1. Read compatibility

`Parse` maps `status: closed` to `archived`. Files are not rewritten; a unit is written as
`archived` only when something changes its status.

## D2. Archive

`opArchive` works on the unit file, not on the shown groups, so a parked unit without sessions can
be archived. Refusals: already archived, automatic group (no file), running sessions (the same
reason as delete). No state change is needed: no live session is attached, and what the state holds
for a unit (pins of ended sessions) stays like it does for a merged source.

## D3. Unarchive

`opUnarchive` is `opUnpark` for an archived unit: `status: active`, priority at the bottom.

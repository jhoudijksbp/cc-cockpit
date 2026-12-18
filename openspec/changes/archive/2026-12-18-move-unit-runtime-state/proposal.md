# Proposal

## Why

A unit file is the user's content: Markdown in a folder that is kept in git. Today `cockpit web`
also writes runtime state into each file's frontmatter: `sessions` (the IDs of the sessions in the
unit), `task_sessions` (session ID → text of the task it was started for) and `launch` (folders
and flags of the last start). Every session that is started, moved, linked or resumed changes a
unit file, so the user's repository churns with machine bookkeeping that is meaningless on another
machine (session IDs belong to this host's Claude volume) and that causes merge conflicts.

The state belongs in cockpit's own state folder, next to what it already keeps there.

## What Changes

- **State file**: `<StateDir>/unit-state.json` holds `sessions`, `task_sessions` and `launch` per
  unit slug. `unit_state=<file>` in the config and `cockpit web --unit-state <file>` choose another
  file (the flag wins; `~` expanded, like `history` / `--history`).
- **Reading**: a unit's sessions, task links and launch come from the state, not from the
  frontmatter. **BREAKING**: `sessions` and `task_sessions` in a unit file are no longer read.
  A `launch` key in a file is still read as a hand-written fallback when the state has none for
  that unit; the server never writes it again.
- **Writing**: every operation that changed those keys now changes the state, in the same
  operation as its unit-file writes (rename, merge, delete, park, create from an auto group, move,
  link to a task, start, resume). **BREAKING**: new unit files have no `sessions:` key; existing
  files stop being rewritten for session bookkeeping.
- **Migration at start**: `cockpit web` with a units folder moves the three keys of every unit
  file into the state, then removes them from the file. Idempotent; a crash between the two
  steps loses nothing. A `launch` in another form (for example `cwd`/`args`) stays in the file. It
  runs again after every successful "Sync now".
- **History default**: with a units folder and no `history` setting, the session history is kept in
  `<StateDir>/session-history.json`. Until now there was no history without the setting, so no
  Resume and no "recent" list. An explicit setting still wins.
- HTTP answers (`/state`, `/units/*`, `/session/*`, `/sessions/*`) keep their shape; with the
  history default, `recent` appears for users who had not set `history`.

## Out of scope

- Pruning the IDs of ended sessions from the state (they stay, as they stayed in the files).
- Changes in other repos (`ai-wingman`, the `cu` plugin's commands do not read the files).
- The format of the session history file. Only its default location and creating its folder change.
- Re-running the migration at other moments than start and after "Sync now": a `git pull` outside the
  page waits for the next start; until then the keys are ignored.

## Capabilities

### New Capabilities

- `unit-state`: the state file (location, format, atomic write, a damaged file), keeping it in step
  with unit-file writes, the migration out of the frontmatter, and the history default.

### Modified Capabilities

- `units-view`: "Read context units" (state is read too; the server writes unit files only for unit
  edits, never runtime state) and "Sessions by unit" (sessions are listed in the state, not in the
  file).

## Impact

- `internal/units`: new `state.go` (state types, read, write, damaged-file handling) and
  `migrate.go`; `units.go`, `edit.go`, `write.go`, `session_ops.go`, `docs.go` change as listed in
  the design.
- `internal/web`: the six `units.Load` callers use the store; `Config.UnitState`.
- `internal/config`: `UnitState`, history default. `cmd/cockpit`: `--unit-state`, the migration at
  start, the history default.
- `internal/history`: creates its folder when it writes (the default folder may not exist).
- Tests and goldens that assert frontmatter content; `gen_golden.py`, `dump_units.py`; README.
- Users: one unit-file rewrite per file at the first start (the frontmatter is rewritten in the
  existing format; comments inside it go, as on every write today). Units folders in git show that
  once, then stop changing for session bookkeeping.

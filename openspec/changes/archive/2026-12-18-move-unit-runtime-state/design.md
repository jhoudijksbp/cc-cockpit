# Design

## S1. Where the state lives in the code

A new file `internal/units/state.go` in the `units` package (not a package of its own: it needs
`Launch`, `synthetic` and the `Edit` internals, and a separate package would import `units` while
`units` imports it).

```go
type State struct {
    Version int                   `json:"version"`
    Units   map[string]*UnitState `json:"units"`
}
type UnitState struct {
    Sessions     []string          `json:"sessions,omitempty"`
    TaskSessions map[string]string `json:"task_sessions,omitempty"`
    Launch       *Launch           `json:"launch,omitempty"`
}
```

`Launch` (units.go) gets `json:"folders"` / `json:"flags"` tags. Empty keys and empty unit entries
are omitted; output is `json.MarshalIndent(…, "", "  ")` plus a newline (map keys come out sorted, so
the file is stable and diffable).

Reading and writing:

- `readState(path) stateFile` (unexported; `stateFile` holds the `*State`, the status, the error and the raw bytes): the status is `ok`, `missing`, `damaged` (not
  valid JSON) or `unusable` (cannot be read, or `version` is not 1). The returned `*State` is always
  usable (empty for anything but `ok`). Entries are cleaned on read, like `build` and
  `readTaskSessions` do today: temporary IDs (`pid:`, `tty:`; `synthetic`) are dropped, a
  `task_sessions` value must be a non-empty string, a `launch` needs a non-empty `folders` list and a
  `flags` list, duplicates in `sessions` are dropped.
- `(*State).save(path)`: marshal, then `writeFileAtomic(path, data, 0o600, sync=true)`: `MkdirAll(dir,
  0o700)` (like `internal/alert`), temp file in the same folder, `Chmod 0600`, `Sync`, `Rename`, sync
  of the folder. `writeAtomic` in `edit.go` (unit files, no `Sync`, keeps the file's mode) stays as it
  is; the two are not merged because the state needs the sync and a fixed mode.
- No change when the marshalled bytes equal the file's bytes (no write, same "no churn" rule as for
  unit files).

`Store` (write.go) gets `StatePath string` (set by `web.unitStore()` from `Config.UnitState`, and part
of the "make the store again when the config changed" test there) and `Logf func(string, ...any)`
(default: stderr with the `cockpit: ` prefix). Both are needed for the problems below to be logged.
`NewStore(dir, template)` keeps its signature.

An empty `StatePath` is a programming error, not a mode: `Apply` and `Load` treat it as an empty
state and `Apply` refuses a state change with a `WriteError`. `cmd/cockpit` always sets it when
there is a units folder, and the `web` tests set it to a temp file. No default is computed inside
`web` or `units` (the default comes from `config`, S9).

## S2. Reading

`Parse(slug, text)` reads the frontmatter only. It no longer fills `Unit.Sessions` or
`Unit.TaskSessions` (the keys are ignored); `Unit.Launch` is still read from the frontmatter with
`readLaunch` (both the `{folders, flags}` and the old `{cwd, args}` form), because that is the
hand-written fallback (D3). The `Unit` fields stay, so `Compute`, `group.go`, `SessionTask` and all
of `internal/web` that read `u.Sessions`, `u.TaskSessions`, `u.Launch` keep working unchanged.

`Load(dir string, st *State)` gets the state: after `Parse` it calls `u.applyState(st.Units[slug])`:
`Sessions` and `TaskSessions` from the state; `Launch` from the state when it has one, else the
frontmatter's. `st == nil` is an empty state.

`(*Store).Load()` is the entry point for `web`: it takes `Store.mu` (so a read never sees the
half of an `Apply`), reads the state with `ReadState`, logs a problem once (S6), and calls `Load`. The
six callers of `units.Load(s.cfg.UnitsDir)` in `internal/web` switch to `s.unitStore().Load()`:
`units.go:72`, `sessions_units.go:178`, `:737`, `:835`, `session_context.go:46`, `unit_context.go:35`.
`Compute` is untouched: it groups from `Unit.Sessions`, so the grouping rule ("the first unit in file
name order whose sessions list the ID") is the same as before.

A frontmatter `sessions`/`task_sessions` that is still in a file (not migrated yet) has no effect
(D3). A reader that gets a unit file by hand-edit or `git pull` sees the session ungrouped until the
next start migrates it (open question Q1).

## S3. Writing: the Edit holds the state

`Apply` loads the state next to the unit files (under `Store.mu`) and gives it to the `Edit`:
`newEdit(dir, template, docs, state)`. `Edit` gets `state *State` (a working copy) and `stateWas
[]byte` (the bytes it was read from, `nil` when the file was missing). The helper `e.unitState(slug)`
returns the entry, created when missing.

The `migrated` map of `loadDocs`/`newEdit` and `dropTemporary` (edit.go:33) go away: they rewrote a
file only to drop `pid:`/`tty:` IDs from its `sessions`, and `sessions` in a file is no longer
authoritative. The same cleaning now happens in `ReadState`, and the cleaned state is written with
the next state write.

What each operation does to the state (unit-file behaviour is unchanged unless noted):

| Operation | Today (frontmatter) | New (state) |
|---|---|---|
| `assignSession(sid, slug)` (edit.go:211; used by move, link, claim) | remove `sid` from every other doc's `sessions` and `task_sessions`; add to `slug`'s `sessions` | same on `e.state.Units`, over **all** state entries (also ones without a file) |
| `links`, `setLinks`, `unlinkSession`, `linkTask`, `relinkTasks` (edit.go:232-289) | read/write `task_sessions` as a `*Map` | read/write `UnitState.TaskSessions`; an empty map or empty entry is removed. `sameLinks` and `readTaskSessions` go (a map compare, and the cleaning in `ReadState`) |
| `create` (edit.go:155) | writes `sessions: []` (the `sessions` parameter goes: no caller passes any) | no `sessions` key in the new file; the state entry of the new slug is **reset** (`delete`), so a slug that was used before never inherits old pins |
| `opMerge` (write.go:341) | `sessions` of `src` appended to `dst`, `src`'s emptied | the same on the state; `task_sessions` and `launch` stay with `src`, as today. `dst`'s file is still changed through `repos` |
| `opDelete` (write.go:399) | the file goes with its keys | the file goes and `delete(state.Units, slug)` |
| `opPark` (write.go:411) | pins the live sessions into `sessions`, sets `status: parked` | pins them into the state; only `status` changes in the file. An auto group that is parked still becomes a file (`materialise`) |
| `opUnpark`, `opOrder`, `opRename`, `opOngoing`, links, tasks (not the relink) | no session keys | unchanged. Rename keeps the slug, so the state needs no move |
| `opMove` (write.go:882) | `assignSession`; new unit via `create` | same; the new slug's entry is reset first |
| `opLinkSession` (write.go:838) | `assignSession`, `linkTask`, `unlinkSession` | same, on the state |
| `tick`, `update` (write.go:652, 667) | `relinkTasks` on `task_sessions` | the same on the state, together with the body change |
| `opStart` (session_ops.go:122) | sets `launch` in the file | sets `UnitState.Launch` (a copy; only with at least one folder, as today). The task check and `materialise` are unchanged, so an auto group still becomes a file and a `Rekey` |
| `opClaim` (session_ops.go:157) | `assignSession` and `linkTask` | the same, state only: **no unit file is written any more**, so `Claim` never touches the user's repo |
| `opSessionDocAppend` (docs.go:157) | `unitOf(d)` reads `task_sessions` from the doc | uses `e.unit(slug)`: the doc's `Unit` with the state applied (`unitOf(d)` becomes `unitOf(d, state)`) |
| `Apply` itself (write.go:183) | builds `us` from the docs | `unitOf(d, state)` for each doc, so `Compute` and `c.res` see the state |

"Creating a unit from an auto group" does not itself write session keys (`materialise` creates the
file with `create(n, []string{repo}, nil)`); the state changes in park (pins), start (launch, claim)
and move (assign), through the rows above. `Rekey` (history) is unaffected.

## S4. Write order and failure

`Edit.write()` becomes: `writeDocs` (new task documents) → remove unit files → write changed unit
files → **write the state** → `writeAppends` (appends to task documents, still last, so a retry never
appends twice).

Why the state after the unit files: the unit file decides whether a unit exists; the state hangs off
the slug. After a failure at any point the two files are in a state that is safe and that a retry
repairs:

- unit file written, state failed: no state entry for a new unit (it has no pins yet), or a stale
  entry for a deleted one. A state entry without a unit file is ignored on read and reset when the
  slug is created again (S3). For a merge, the sessions are still in `src` (closed, shown while it has
  live sessions), so nothing disappears; the merge can be repeated. For a park, the sessions fall back
  to their repo group until the park is repeated.
- the reverse order would let a failed delete wipe the pins of a unit that is still there.

`Apply` reports the failure like today: `WriteError{"could not write the unit file: …"}` for a unit
file, `WriteError{"could not write the unit state: …"}` for the state. The page then reloads `/state`,
which shows what actually happened. There is no rollback of files already written (there is none
today either, between two unit files).

The state is written only when its bytes changed, so an operation that only edits a body (an
`addItems`, a reorder) does not touch it.

Two cockpits on one state file: the last writer wins (atomic rename). Not supported, as for the
history file today.

## S5. Atomicity and durability

State: temp file, `fsync`, rename, `fsync` of the folder (S1). Temp files that a crash leaves
(`.unit-state.json.*.tmp`) are harmless and are not read. The unit files keep `writeAtomic` (rename, no
`fsync`); the migration is the one place where a unit-file write must not overtake the state write, and
it orders them itself (S7).

## S6. A missing or damaged state file

- **Missing**: empty state, silent. The first write creates the file and its folder.
- **Damaged** (not valid JSON): reads as empty; one log line per run naming the file and the error.
  Before the first write the file is **renamed** to `unit-state.json.damaged-<UTC stamp>` (never
  overwritten), then a fresh file is written from the empty state plus the change. So the user keeps
  the old content, and the units start again without pins.
- **Unusable** (unreadable for another reason, for example permissions, or `version` ≠ 1): reads as
  empty, logged once; state writes are **refused** with a `WriteError` ("the unit state file … could
  not be read: …"), so an older cockpit never overwrites a newer file. Writes that change only unit
  files are not affected: they have no state change, so they never reach the state write.
- The migration (S7) does nothing while the state is unusable or damaged, so no key is removed from a
  unit file while its data is not safely in a readable state file. (For damaged it quarantines the
  file first, like a write.)

"Logged once": the `Store` remembers the last problem it logged (file + message) and logs again only
when it changes or after the file was fine in between.

## S7. Migration

`(*Store).Migrate() (files int, err error)`, in `internal/units/migrate.go` (under `Store.mu`, so it
never interleaves with a write). `web.Server.MigrateUnits()` calls it and logs; `cmd/cockpit` calls that
after `web.New` and before it serves, when there is a units folder, and `runSync` calls it after every
successful sync command. It uses the same file filter and parser as `loadDocs`
(`parseDoc`, the slug rules, skip files that do not parse), so a file that the server cannot read is
never touched.

1. `ReadState`. For `unusable`: log, return (nothing changes). For `damaged`: quarantine as in S6,
   continue with an empty state.
2. For each unit file (sorted by slug), read the bytes and `parseDoc`. Collect what it holds:
   - `sessions`: a list. Items that are strings and not temporary IDs. The key counts as migratable
     when it is a list (also an empty one). Anything else (a scalar) stays in the file.
   - `task_sessions`: a mapping. String keys with non-empty string values, not temporary. The key
     counts as migratable when it is a mapping.
   - `launch`: migratable only in the machine-written form: a mapping with exactly the keys `folders`
     and `flags`, that `readLaunch` accepts (non-empty list of strings, list of strings). Any other
     form (`cwd`/`args`, extra keys, invalid values) stays in the file and keeps working as the fallback.
3. Merge into the in-memory state, per unit slug, **the state wins**:
   - `sessions`: the state's list, then the file's IDs that are not in it, in file order (a union).
     An ID that the state already lists under a *different* unit is skipped: that is the newer
     decision (a stale file after `git pull` must not take a session back).
   - `task_sessions`: pairs whose ID the state already links (in any unit) are skipped; others are added.
   - `launch`: taken only when the state has none for that slug.
4. Write the state (S5). If the bytes did not change, no write. If it fails: log, return the error; **no
   file has been touched**.
5. Only after step 4 succeeded: for each file that had a migratable key, take the doc, delete the
   migratable keys from its `Meta` and write it with `dumpDoc`/`writeAtomic`, using the same
   symlink-safe target rule as `Edit.write` (so it is built on an `Edit` with those slugs dirty). The
   frontmatter comes out in the existing format (the `# Written by the cockpit helper` header, PyYAML
   style); the body is byte-identical. Before writing, the file is read again: when its bytes are
   not those read in step 2 (someone edited it meanwhile) it is skipped, and the next start
   migrates it.
6. `MigrateUnits` logs, when `files > 0`, one line: `cockpit: moved the session state of N unit files to
   <path>`; an error (state not usable or not writable, or a file that could not be written; the other
   files are still done) is logged as `cockpit: could not move the session state out of the unit files: …`.

Idempotent: a second run finds no migratable key, the state bytes do not change, nothing is written
or logged. Crash safety: the state is complete and synced before the first file changes (step 4
before 5); a crash after 4 re-runs 3 with the same data (a no-op for the state) and then 5; a crash
inside a file write leaves the old file (rename). The only files a crash can leave are temp files.

The migration runs at start and after every successful "Sync now" (the sync command is usually a
`git pull`, which can bring unit files with the old keys); a failed sync migrates nothing. While it did
not run for a file, that file's `sessions` and `task_sessions` are ignored (D3), and its `launch` works
as the fallback. A test hook (`Store.afterMigrateState`) runs between steps 4 and 5 so the "edited
meanwhile" guard can be tested.

## S8. Tests, goldens and the Python scripts

- `testdata/gen_golden.py`: the cases `unit`, `unit-unicode` and `unit-quoted-name` model what the server
  writes; their `sessions`/`task_sessions`/`launch` (machine form) go, and a new case `unit-handwritten-launch`
  keeps a `launch: {cwd, args}`. The source cases `block-lists` and `template` stay: they test the
  parser and emitter on arbitrary keys and also what the migration rewrites. `golden.json` is regenerated
  with `uv run --no-project --with pyyaml python gen_golden.py`; only those cases change.
- `testdata/dump_units.py` mirrors the retired helper's load → dump; its two lines that drop temporary IDs
  from `sessions` go, because the Go side no longer does that (`TestRoundTripRealUnits`, still skipped
  without `COCKPIT_REAL_UNITS`).
- Unit tests that assert frontmatter (`write_test.go:218, 425, 642, 1240-1412`; `session_ops_test.go:132`;
  `units_test.go:14-60`) assert the state file instead; the fixture `fx` gets a temp `StatePath` and helpers
  to read it. `TestTaskSessionsKeepOrderAndRoundTrip` (task_sessions order in the file) goes: a JSON object
  has no order to keep. `write_test.go:720-722` (an unknown key and a hand-written `launch` survive a
  rewrite) stays as is.
- New: state read/write (missing, damaged → quarantine, unusable → refused, version, cleaning, atomic
  write and mode 0600, creates its folder), the failure order (state write fails after the unit files:
  what the next read shows), migration (each key, `cwd`/`args` stays, state wins, session in another
  unit skipped, empty `sessions: []`, idempotent, crash between steps = run only 1-4, file edited
  meanwhile, unusable state touches nothing, body untouched byte for byte), config (`unit_state`,
  `--unit-state`, defaults), history default and folder creation.

## S9. Config, flags and the history default

`internal/config`:

- `UnitState(unitsDir string) string`: `unit_state` in the config (`~` expanded); else
  `<StateDir()>/unit-state.json` when `unitsDir != ""`; else `""`.
- `History(unitsDir string) string`: `history` (`~` expanded) as today; else
  `<StateDir()>/session-history.json` when `unitsDir != ""`; else `""`. (The signature changes; its callers
  are `cmd/cockpit/main.go:332` and `config_test.go`.)

`cmd/cockpit/main.go` (`runWeb`, 291-340): a flag `--unit-state` next to `--history`; after the units
folder is known, `unitState := config.UnitState(units)` (flag wins, `tilde()`), `histPath :=
config.History(units)` (flag wins). `hist` is opened when `histPath != "" && units != ""`, as today.
`web.Config` gets `UnitState string`, and `web.unitStore()` sets `Store.StatePath` from it.

`internal/history/history.go` `save()` (line 237) does `os.WriteFile` into the file's folder without
creating it; with the default, `<StateDir>` may not exist yet (it is created by the alerts, which may
never have run). It gets `os.MkdirAll(filepath.Dir(path), 0o700)` first. Nothing else in history
changes (D6): its damaged-file behaviour stays (an unreadable history is an empty history and the next
save replaces it).

Effect to name: users with a units folder and no `history=` now get a history, so Resume, the `recent`
list and the observer goroutine (`cmd/cockpit/main.go:373`) start for them. That is intended (D2).

## S10. Risks

- **A hand-renamed unit file** (`git mv a.md b.md`) used to keep its sessions with the file; now the
  state is keyed by the slug, so the pins and task links of `a` are orphaned (`b` starts empty). The
  rename route keeps the slug, so only hand-renames are hit. Documented in the README; a `git pull`
  that renames a unit has the same effect.
- **A pull that brings old frontmatter** (a unit file from another machine or an old branch with
  `sessions:`) is ignored until the next migration: after the next "Sync now" or start (Q1). A `git pull`
  outside the page waits for the next start.
- **One-time rewrite** of every unit file that had the keys: the frontmatter is dumped in the helper
  format, so comments in it and its spacing change once. Same thing that every write does today.
- **The state is not in git**, so a second machine does not see sessions, task links or the launch of a
  unit. Session IDs are per host, so that is the point; the `launch` suggestion is the one thing that
  was portable by accident (the fallback key in the file still travels).
- **Orphans**: entries of deleted or renamed units stay in the state until the unit's slug is created
  again (reset) — the pruning is out of scope (D6).
- **In-flight change `add-unit-context`** touches the same files (`docs.go`, `session_ops.go`,
  `write.go`): this change is written against the tree as it is on this branch; none of its specs
  mention the three keys.

## S11. Where the decisions did not fit exactly

- D3 says `launch` in the frontmatter is "a hand-written fallback". Today `readLaunch` also accepts the
  `{cwd, args}` form, so the fallback keeps both forms. D5's "machine-written form" is therefore
  exactly the `{folders, flags}` form with no other keys.
- D4 lists "creating a unit from an auto group" as an operation that keeps the state in step. In the
  code that creation writes no session key (S3); the state changes in the operations that create it
  (park, start, move).
- D1 says an unreadable file is "never overwritten blindly". For an invalid-JSON file the design
  renames it aside and starts fresh (S6) rather than refusing all writes: refusing would block every
  move and start until the user fixes a file they do not know about. Unreadable-for-another-reason and
  a newer version are refused.
- D2: the history's own `save` has to create the folder (S9), a one-line change in a package that D6
  otherwise leaves alone.

## S12. Decided open questions

- **Q1.** The migration also runs after a successful "Sync now" (S7). A pull outside the page waits for
  the next start.
- **Q2.** Quarantined `damaged-<stamp>` files are not cleaned up.
- **Q3.** The history keeps its damaged-file behaviour (D6).
- **Q4.** `golden.json` is regenerated with `uv` (PyYAML could be fetched); only `unit`, `unit-unicode`
  and `unit-quoted-name` changed, `unit-handwritten-launch` was added.

## S13. As built (where the code differs from the text above)

- `Migrate` is a method of `Store` (S7), not a package function taking paths and a logger.
- `Load(dir, st)` stays a package function; `(*Store).Load()` wraps it with the state and `Store.mu`.
- `Store.Logf` and the log-once memory exist as described; a state file that is an empty state and not
  written (no change) is never created.
- A state write is skipped when the state is "damaged" or "unusable" and the operation left it empty:
  an operation that does not need the state never quarantines or refuses.

## 1. The state file (internal/units)

- [x] 1.1 `state.go`: `State`, `UnitState`, JSON tags on `Launch`; `ReadState(path)` with the statuses ok / missing / damaged / unusable and the cleaning on read (temporary IDs, empty values, bad launch, duplicates); tests for each status and each cleaning rule
- [x] 1.2 `state.go`: `writeFileAtomic` (0600, `MkdirAll` 0700, `Sync`, rename, folder sync) and `(*State).save` (no write when the bytes are equal); tests: mode, creates the folder, no leftover temp file on a failed write, no rewrite when unchanged
- [x] 1.3 `state.go`: quarantine of a damaged file (`<file>.damaged-<UTC stamp>`) before the first write; an unusable file refuses the write with a `WriteError`; test both, and that the old content survives
- [x] 1.4 `Store`: `StatePath`, `Logf`, log-once per problem; `(*Store).Load()` under `Store.mu`; tests that the problem is logged once per run and again when it changes

## 2. Reading from the state

- [x] 2.1 `units.go`: `build` stops reading `sessions` and `task_sessions`; keeps `readLaunch(m["launch"])` as the fallback; `Load(dir, st *State)` and `applyState` (state launch wins, else the frontmatter's); update the doc comments of `Unit.Sessions`, `Unit.TaskSessions`, `Unit.Launch` and the package comment ("Read-only" is stale)
- [x] 2.2 Change `units_test.go` (`TestParseFrontmatter`, `TestLoad`): keys in the frontmatter are ignored, state is applied, `launch` fallback in both forms; `session_ops_test.go` `TestParsePresetsAndLaunch` stays as the fallback test
- [x] 2.3 `internal/web`: the six `units.Load(s.cfg.UnitsDir)` callers (`units.go:72`, `sessions_units.go:178, 737, 835`, `session_context.go:46`, `unit_context.go:35`) use `s.unitStore().Load()`; `Config.UnitState`; `unitStore()` sets `StatePath` and re-makes the store when it changes; fix the web tests that build units with frontmatter `sessions`/`task_sessions` (`sessions_units_test.go`, `presets_test.go`, `units_test.go`, `session_context_test.go`, `web_test.go`) to write the state instead

## 3. Writing to the state

- [x] 3.1 `Apply`/`loadDocs`/`newEdit`: load the state into the `Edit`; drop `dropTemporary` and the `migrated` map; `unitOf(d, state)` for the grouping and for `opSessionDocAppend` (docs.go:168)
- [x] 3.2 `edit.go`: `assignSession`, `links`, `setLinks`, `unlinkSession`, `linkTask`, `relinkTasks` on the state; remove `readTaskSessions`, `sameLinks`; `create` loses its `sessions` parameter, adds no `sessions` key and resets the slug's state entry
- [x] 3.3 `write.go`: `opMerge`, `opDelete`, `opPark` on the state; `opMove`, `opLinkSession`, `tick`, `update` follow from 3.2; `session_ops.go`: `opStart` sets `UnitState.Launch`, `opClaim` writes only the state
- [x] 3.4 `Edit.write()`: order docs → removed files → changed files → state → appends; the state error is a `WriteError` with its own reason; tests: the order, a state write that fails after the files (what the next read shows; a merge can be repeated; a created unit has no pins; a deleted slug is reset on reuse), a body-only edit does not touch the state file
- [x] 3.5 Update the tests that assert frontmatter (`write_test.go:218, 425, 642, 1240-1412`, `session_ops_test.go:132`) to assert the state; fixture `fx` with a temp `StatePath` and state helpers; drop `TestTaskSessionsKeepOrderAndRoundTrip`; add: every operation of the table in the design keeps the state in step, a unit file is byte-identical after a move/link/start/claim, no `sessions:` key in a new unit
- [x] 3.6 Goldens: edit `testdata/gen_golden.py` (S8), regenerate `golden.json` (`uv run --no-project --with pyyaml python gen_golden.py`; check the diff touches only those cases), edit `testdata/dump_units.py`; `go test ./internal/units/...`

## 4. Migration

- [x] 4.1 `migrate.go`: `Migrate(dir, statePath, logf)` as in design S7 (collect, merge with state-wins and the other-unit rule, write the state, then strip the keys on an `Edit` for the symlink-safe write, skip a file that changed meanwhile)
- [x] 4.2 Tests (table-driven over the scenarios of `unit-state`): all three keys, `cwd`/`args` stays, state wins, union, session in another unit, empty `sessions: []`, scalar `sessions` stays, body byte-identical, other keys and key order kept, symlinked unit file, file edited between read and write, idempotent (second run writes nothing, logs nothing), crash after the state (stop after step 4, run again), unusable state touches no file, damaged state is quarantined first, a file that does not parse is untouched
- [x] 4.3 `web.Server.MigrateUnits` (runs `Store.Migrate`, logs) is called from `cmd/cockpit/main.go` before it serves and from `runSync` after a successful sync command; tests: a sync that brings a file with `sessions:` migrates it, a failed sync does not

## 5. Config, flags, history default

- [x] 5.1 `config.UnitState(unitsDir)` and `config.History(unitsDir)` with the defaults of S9; update `config_test.go` (setting, `~`, default, no units folder)
- [x] 5.2 `cockpit web --unit-state <file>` (flag wins, `tilde()`); the history default in `runWeb`; `web.Config.UnitState`; a test of the flag handling if `runWeb` has one, else of the helper that resolves them
- [x] 5.3 `internal/history/history.go`: `save()` creates the file's folder (`MkdirAll` 0700); test: save into a folder that does not exist; the file format test stays unchanged

## 6. Documentation

- [x] 6.1 README, units section (around line 368-390): remove `sessions`, `task_sessions` from the frontmatter keys list; say the state lives in `unit-state.json` in the state folder (`unit_state=`, `--unit-state`), that it is keyed by the file name (a renamed file loses its pins), and that old keys are moved out at start; fix "so both can write the same files" (the Python helper is retired)
- [x] 6.2 README, presets/launch (around 411-425): `launch` is in the state, the key in a file is only a hand-written fallback; the session goes to the unit's state, not "`sessions`"
- [x] 6.3 README, history (around 431): the default `session-history.json` in the state folder, `history=` and `--history` still win; the format sentence stays
- [x] 6.4 README, the config keys list and the state-folder sentence (line 186): add `unit-state.json` and `session-history.json`

## 7. Verify

- [x] 7.1 `go vet ./...`, `go test ./...`, `openspec validate move-unit-runtime-state`
- [x] 7.2 Run `cockpit web` against a copy of a real units folder (a temp `XDG_STATE_HOME`): the migration log line, `git diff` of the copy shows only frontmatter changes, `/state` before and after the migration is identical (`diff` of the JSON), start/move/link/resume leave the unit files byte-identical
- [x] 7.3 (Mac) Start `cockpit web` with the real units folder: one migration line; `git status` of the units repo shows the one-time frontmatter changes; start, move and resume a session and check `git status` stays clean; restart and check nothing is logged and the grouping is the same

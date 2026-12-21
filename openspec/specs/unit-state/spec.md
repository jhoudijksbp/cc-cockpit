# unit-state Specification

## Purpose

Keeps runtime state (sessions per unit, sessions per task, launch settings, session history) in the cockpit's own state file, so unit files hold only content. Includes the one-time migration of runtime keys out of unit files.

## Requirements

### Requirement: Unit state file
With a units folder, the server SHALL keep, per unit (by slug), the IDs of its sessions, the task
text each session was started for, and the folders and flags of its last launch in one JSON file:
`unit-state.json` in the cockpit's state folder, or the file named by `unit_state=<file>` in the
config or `cockpit web --unit-state <file>` (the flag wins; a leading `~` is expanded). The file
SHALL read `{"version": 1, "units": {"<slug>": {"sessions": [...], "task_sessions": {"<id>":
"<task text>"}, "launch": {"folders": [...], "flags": [...]}}}}`. The server SHALL write it
atomically (a temporary file in the same folder, then a rename), with mode `0600`, and SHALL create
its folder on the first write. Temporary session IDs (`pid:…`, `tty:…`) SHALL NOT be kept in it.

#### Scenario: Default location
- **GIVEN** a units folder and no `unit_state` in the config and no `--unit-state` flag
- **WHEN** a session is moved to a unit
- **THEN** `unit-state.json` exists in the state folder, with mode `0600`, and lists the session
  under that unit's slug

#### Scenario: The flag wins
- **GIVEN** `unit_state=~/a.json` in the config and `--unit-state ~/b.json`
- **WHEN** the server writes the state
- **THEN** it writes `~/b.json` (with `~` expanded) and not `~/a.json`

#### Scenario: A missing file
- **GIVEN** no state file
- **WHEN** the page asks for the state
- **THEN** every unit has no pinned sessions and no task links, and nothing is logged

#### Scenario: Temporary IDs
- **GIVEN** a state file that lists `pid:42` in a unit's `sessions`
- **WHEN** the server reads it
- **THEN** `pid:42` is not in the unit

### Requirement: A damaged state file
The server SHALL treat a state file it cannot read as an empty state and SHALL log the problem once.
It SHALL NOT overwrite a damaged file: a file that is not valid JSON SHALL be renamed to
`<file>.damaged-<time>` before the next write, and a file that cannot be read, or whose `version` is
not 1, SHALL make writes of the state fail with a reason and SHALL be left as it is.

#### Scenario: Not valid JSON
- **GIVEN** a state file that holds `{not json`
- **WHEN** the page asks for the state, and then a session is moved
- **THEN** the page showed no pinned sessions, one line was logged, the old file now exists as
  `unit-state.json.damaged-<time>` with its content, and `unit-state.json` is valid with the move

#### Scenario: A newer version
- **GIVEN** a state file with `"version": 2`
- **WHEN** a session is moved
- **THEN** the move is refused with a reason, and the file is unchanged

### Requirement: State changes with the unit
Every operation that changed a unit's sessions, task links or launch SHALL change the unit state
instead of the unit file, in the same operation as its unit-file writes: renaming, merging,
deleting, parking and unparking a unit, creating one from an automatic group, moving a session to a
unit, linking a session to a task, ticking, editing or removing a task a session is linked to, and
starting, resuming or claiming a session. The server SHALL write the unit files first and the unit
state after them. A new unit file SHALL have no `sessions` key. A state entry of a unit that is
deleted SHALL be removed, and the entry of a newly created unit SHALL start empty.

#### Scenario: Merge
- **GIVEN** unit `a` with state sessions `[s1]` and active unit `b`
- **WHEN** `a` is merged into `b`
- **THEN** `b`'s state sessions include `s1`, `a`'s are empty, and neither file has a `sessions` key

#### Scenario: Delete
- **GIVEN** a unit with state sessions and a task link
- **WHEN** the unit is deleted and a new unit gets the same file name
- **THEN** the new unit has no sessions and no task link

#### Scenario: Park
- **GIVEN** an active unit with two live sessions
- **WHEN** it is parked
- **THEN** both sessions are in its state sessions, and only `status` changed in the file

#### Scenario: Start from an automatic group
- **GIVEN** the automatic group of repo `shop`
- **WHEN** a session is started in it for folders `/workspaces/shop` with flag `--yolo`
- **THEN** a unit file for `shop` exists without `sessions` or `launch`, and the unit's state has
  that launch; when the session appears it is in the unit's state sessions, linked to the task if it
  was started for one

#### Scenario: A task is ticked
- **GIVEN** a session linked to an open task through the state
- **WHEN** the task is ticked
- **THEN** the task line is changed in the file and the link is gone from the state

#### Scenario: The state write fails
- **GIVEN** a state file that cannot be written
- **WHEN** a session is moved to a new unit
- **THEN** the page gets a refusal with a reason, the new unit file may exist without sessions, and
  nothing in the state shows the session in a unit that has no file

### Requirement: Migration of runtime keys
When `cockpit web` starts with a units folder, and after every successful run of the sync command, it SHALL move the `sessions` list, the `task_sessions`
mapping and a `launch` of the form `{folders, flags}` out of every unit file into the unit state
and then remove those keys from the file. It SHALL merge into what the state already holds: the
state wins on a conflict, the sessions of file and state are united, and a session or task link the
state already holds for another unit is not taken from the file. It SHALL write the state before it
changes any unit file and SHALL change no unit file when the state cannot be written or read. The
frontmatter SHALL be rewritten in the existing format and the body SHALL stay as it was. A `launch`
in another form (for example `cwd` and `args`) SHALL stay in the file. Running it again SHALL change
nothing. It SHALL log one line with the number of files it changed, and none when it changed none.

#### Scenario: A unit with all three keys
- **GIVEN** a unit file with `sessions: [s1]`, `task_sessions: {s1: Fix it}`,
  `launch: {folders: [/workspaces/shop], flags: [--yolo]}`, other keys and a body
- **WHEN** `cockpit web` starts
- **THEN** the state holds those three for the unit's slug, the file has none of them, its other
  keys and its body are unchanged, and one line says 1 file was moved

#### Scenario: The state wins
- **GIVEN** a state that links `s1` to "One" and a file whose `task_sessions` links `s1` to "Two" and
  `s2` to "Three", and a state `launch` for the unit and a file `launch`
- **WHEN** the migration runs
- **THEN** `s1` is linked to "One", `s2` to "Three", and the launch is the state's

#### Scenario: Sessions are united
- **GIVEN** a state with sessions `[s1]` for a unit and its file with `sessions: [s2, s1]`
- **WHEN** the migration runs
- **THEN** the state's sessions for the unit are `[s1, s2]`

#### Scenario: A session already in another unit
- **GIVEN** a state that lists `s1` under unit `a`, and the file of unit `b` that lists `s1`
- **WHEN** the migration runs
- **THEN** `s1` stays only under `a`, and `b`'s file no longer has the key

#### Scenario: Another launch form stays
- **GIVEN** a unit file with `launch: {cwd: /home/me/shop, args: [--yolo]}`
- **WHEN** the migration runs
- **THEN** the key is still in the file and the unit's launch is read from it

#### Scenario: Idempotent
- **GIVEN** a migration that has run
- **WHEN** `cockpit web` starts again
- **THEN** no unit file and not the state file is written and nothing is logged

#### Scenario: A crash between the two steps
- **GIVEN** a migration that wrote the state and stopped before it changed any unit file
- **WHEN** `cockpit web` starts again
- **THEN** the state still holds everything, the files lose their keys, and no session or link is
  lost

#### Scenario: A sync brings an old file
- **GIVEN** a running server and a sync command that, when it succeeds, leaves a unit file with
  `sessions: [s1]` in the folder
- **WHEN** the user runs "Sync now"
- **THEN** `s1` is in the unit's state sessions and the key is gone from the file; when the sync
  command fails, the file is left as it is

#### Scenario: The state cannot be used
- **GIVEN** a state file that cannot be written
- **WHEN** `cockpit web` starts
- **THEN** no unit file is changed and the reason is logged

### Requirement: Session history default
With a units folder and no `history` setting and no `--history` flag, the server SHALL keep the
session history in `session-history.json` in the cockpit's state folder, and SHALL create that
folder when it writes. An explicit `history=<file>` or `--history <file>` SHALL win. Without a
units folder there SHALL be no history, as before. The format of the history file is unchanged.

#### Scenario: Default history
- **GIVEN** a units folder and no history setting
- **WHEN** the server has seen a live session for 30 seconds
- **THEN** `session-history.json` exists in the state folder (created with the folder) and Resume is offered for that
  session once it has ended

#### Scenario: An explicit file wins
- **GIVEN** `history=~/h.json` in the config
- **WHEN** the server saves the history
- **THEN** it writes `~/h.json` and not `session-history.json` in the state folder

#### Scenario: No units folder
- **GIVEN** no units folder
- **THEN** no history is kept

### Requirement: Migration into folders
At start and after a successful Sync, the server SHALL move each legacy `<slug>.md` whose
`<slug>/index.md` does not exist to `<slug>/index.md`: create the folder, write the new file
atomically, then remove the old file. The relative targets of Markdown links, images and reference
definitions in the body (not starting with a scheme, `/` or `#`; `<target>` too) SHALL get `../`
in front; the frontmatter, fenced code blocks, inline code spans and all other bytes SHALL stay as
they are. When a step fails the old file SHALL stay and the failure SHALL be logged. It SHALL log
"moved N unit files into folders (<slug>/index.md)" and SHALL do nothing on a second run.

#### Scenario: Relative link
- **GIVEN** `shop.md` with `[doc](docs/a.md)` and `[web](https://x.y)`
- **WHEN** the migration runs
- **THEN** `shop/index.md` has `[doc](../docs/a.md)` and `[web](https://x.y)`, and `shop.md` is gone

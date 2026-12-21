# units-view Specification

## Purpose

TBD - created by archiving change add-units-view. Update Purpose after archive.

## Requirements

### Requirement: Units are optional
Without a units folder configured, `/state` SHALL carry `units: null` and the page SHALL look and
behave as before, with no toggle.

#### Scenario: No units folder
- **GIVEN** no `units` in the config and no `--units` flag
- **WHEN** the page loads
- **THEN** it shows sessions by preset and no view toggle

### Requirement: Read context units
With a units folder, the server SHALL read every unit file in it (YAML frontmatter with a `name`)
on each `/state`, skip files it cannot read with a reason in `units.errors`, and take the sessions
of a unit, the tasks its sessions were started for and its last launch from the unit state file,
not from the unit file. The server SHALL write a unit file only for an edit of the unit itself
(its name, order, status, links, tasks and the like) and SHALL never write a session list, a task
link or a launch into it.

#### Scenario: A broken file
- **GIVEN** a unit file whose frontmatter is not valid YAML
- **WHEN** the page asks for the state
- **THEN** the other units are shown and the file is named in the errors

#### Scenario: Runtime keys in a file are ignored
- **GIVEN** a unit file with `sessions: [s1]` and `task_sessions: {s1: Fix it}` in its frontmatter
  that has not been migrated, and a unit state that does not list `s1`
- **WHEN** the page asks for the state
- **THEN** `s1` is not in that unit and no task is linked to it

#### Scenario: A hand-written launch is a fallback
- **GIVEN** a unit file with `launch: {cwd: /home/me/shop, args: [--yolo]}` and a unit state with no
  launch for that unit
- **WHEN** the page asks for the unit's presets
- **THEN** the unit's launch suggestion is that launch

#### Scenario: The state's launch wins
- **GIVEN** the same file, and a unit state that has a launch for that unit
- **WHEN** the page asks for the unit's presets
- **THEN** the unit's launch suggestion is the one from the state

#### Scenario: Session bookkeeping does not change the file
- **GIVEN** a unit file in a git repository
- **WHEN** a session is started in the unit, moved to another unit, linked to a task or resumed
- **THEN** the unit file's text is the same as before

### Requirement: Sessions by unit
A session SHALL belong to the unit whose entry in the unit state file lists its ID in `sessions`;
else to the one active unit whose `repos` lists its repository; else to an automatic group of its
repository. A repository in more than one active unit SHALL put its sessions under "Which unit?".
The `sessions` key of a unit file SHALL NOT decide this. An automatic group SHALL have no file and
no pin: a session SHALL be in it only because of its repository.

#### Scenario: A repository in two units
- **GIVEN** two active units that both list `shop` in `repos`
- **WHEN** a session runs in `/workspaces/shop`
- **THEN** it is under "Which unit?"

#### Scenario: An explicit session wins
- **GIVEN** a unit whose state entry lists a session's ID in `sessions`, and another unit with its
  repository
- **THEN** the session is in the first unit

#### Scenario: Not decided by the file
- **GIVEN** a unit file whose frontmatter lists a session's ID in `sessions`, and a unit state that
  does not
- **THEN** the session is not in that unit because of the file

### Requirement: Order and rank
Groups SHALL be ordered: "Which unit?", ongoing units, then the other units by `priority` and
name, then automatic groups by repository. Ongoing units and "Which unit?" SHALL have no rank; the
others SHALL be ranked P1, P2… in that order. Parked units SHALL be listed apart and their
sessions SHALL not be in Needs you.

#### Scenario: Ongoing first
- **GIVEN** an ongoing unit and two projects with priority 1 and 2
- **THEN** the ongoing unit comes first without a rank, the projects are P1 and P2

### Requirement: Open tasks
Each unit SHALL show its open `- [ ]` tasks in file order, with owner `(Name)`, `(waiting on
Name)` and `(due YYYY-MM-DD)` as tags, and the live sessions started for a task.

#### Scenario: A task with a deadline
- **GIVEN** `- [ ] (Sam) Send the list (due 2026-01-05)`
- **THEN** the page shows "Send the list" with owner Sam and the deadline

### Requirement: The toggle
With units, the page SHALL offer "Context units" and "Presets", remember the choice per browser,
and keep `1`–`9` from acting in the units view.

#### Scenario: Switching
- **WHEN** the user chooses Presets and reloads
- **THEN** the page shows sessions by preset

### Requirement: An automatic group becomes a unit by choice
The server SHALL write a unit file for an automatic group only when the owner gives the group
content or a status that needs a page: renaming it, adding a link, a task or a preset, parking it,
marking it ongoing, merging into it, or ranking it above a unit. Starting a session in an
automatic group or moving a session to it SHALL NOT create a file. A start SHALL keep the launch
(folders and flags) in the unit state under the group's key (`repo:<name>`), so the next start from the
group suggests it; when the group becomes a unit file that state SHALL move to the unit's slug. A
session SHALL be moved to an automatic group by dropping its pin and task link, which works for a
session of the group's repository; a session of another repository SHALL be refused with "give the
group a name first to make it a context unit". A task SHALL NOT be given to a start in a group
without a file. Reordering groups SHALL NOT create a file for an automatic group listed after the
last unit.

#### Scenario: A start creates no file
- **GIVEN** an automatic group `repo:tools` and a units folder
- **WHEN** a session is started in it with a launch
- **THEN** no unit file exists for it, the session is in the automatic group once it runs, and the
  unit state holds the launch under `repo:tools`

#### Scenario: The launch follows the owner's choice
- **GIVEN** the start above
- **WHEN** the owner renames the group to "Tools"
- **THEN** a unit file `tools.md` exists, the launch is in the state under `tools` and no longer
  under `repo:tools`, and the New session dialog suggests it for the unit

#### Scenario: A move to the group of its own repo
- **GIVEN** a session of repo `b` pinned to a unit, and an automatic group `repo:b`
- **WHEN** the session is moved to `repo:b`
- **THEN** no file is created, the session's pin and task link are gone and it is shown in `repo:b`

#### Scenario: A move to the group of another repo
- **GIVEN** a session of repo `a` and an automatic group `repo:b`
- **WHEN** the session is moved to `repo:b`
- **THEN** the move is refused with "give the group a name first to make it a context unit" and
  nothing is written

#### Scenario: A choice makes a file
- **GIVEN** an automatic group
- **WHEN** the owner renames it, adds a link or a preset, parks it, marks it ongoing or merges into it
- **THEN** a unit file exists for it

#### Scenario: A reorder
- **GIVEN** two automatic groups and a unit
- **WHEN** the owner puts one automatic group above the unit
- **THEN** that group is a unit file with a rank and the other is still without a file

### Requirement: A unit with running sessions is not deleted
The server SHALL refuse to delete a context unit while a session the feed lists is shown in it
(a parked unit too), with the reason "this context unit has running sessions: end them or move
them to another unit first". Merging a unit into another SHALL stay allowed; it moves the sessions.

#### Scenario: Delete with a session
- **GIVEN** a unit with a running session
- **WHEN** the owner deletes it
- **THEN** the delete is refused with the reason and the file is unchanged

#### Scenario: Delete after the session left
- **GIVEN** the same unit, and the session moved to another unit
- **WHEN** the owner deletes it
- **THEN** its file is removed

#### Scenario: Merge
- **GIVEN** a unit with a running session
- **WHEN** it is merged into another unit
- **THEN** the merge succeeds and the session is in the target

### Requirement: A unit is archived and unarchived on purpose
`POST /units/archive {key}` SHALL set the status of a context unit to `archived`. It SHALL be
refused with "this context unit has running sessions: end them or move them to another unit first"
while a session the feed lists is shown in the unit, with "give the group a name first: only a
context unit with a file can be archived" for an automatic group, and with "this context unit is
already archived" for an archived unit. `POST /units/unarchive {key}` SHALL set an archived unit
to `active` at the bottom of the ranking, and refuse any other unit with "unknown archived unit".

#### Scenario: Archive a unit
- **GIVEN** a unit without running sessions
- **WHEN** the owner archives it
- **THEN** its status is `archived` and it is not on the board

#### Scenario: Archive with a session
- **GIVEN** a unit with a running session
- **WHEN** the owner archives it
- **THEN** the request is refused with the reason and the file is unchanged

#### Scenario: Unarchive
- **GIVEN** an archived unit
- **WHEN** the owner unarchives it
- **THEN** its status is `active` and its priority is below every other unit

#### Scenario: Unarchive a unit that is not archived
- **WHEN** the owner unarchives an active or parked unit
- **THEN** the request is refused with "unknown archived unit"

### Requirement: An archived unit is off the board
Merging a unit into another SHALL archive the merged unit. An archived unit SHALL NOT be on the
board and SHALL NOT claim a repository.

#### Scenario: Merge
- **GIVEN** two units
- **WHEN** the owner merges one into the other
- **THEN** the merged unit has the status `archived` and is not on the board

### Requirement: The page archives and unarchives
`/state` SHALL list in `units.archived` (`key`, `name`, `kind`, sorted by name without regard to case, an empty array when none) the archived units that are not on the board. The ⋯ menu of a unit card, not of an automatic group, SHALL have "Archive…", which asks for confirmation and then posts `/units/archive`. After the Parked section the page SHALL show a collapsed "Archived (n)" toggle, hidden when there are none and respecting the hidden-kinds filter, whose list has an "Unarchive" link per unit that posts `/units/unarchive`. A refusal SHALL show as "Not done: <reason>".

#### Scenario: Archived list
- **GIVEN** two archived units and an active one
- **WHEN** the page loads `/state`
- **THEN** `units.archived` has the two, by name, and "Archived (2)" is collapsed after "Parked"

#### Scenario: Archive from the menu
- **GIVEN** a unit with running sessions
- **WHEN** the owner confirms Archive
- **THEN** the page shows "Not done: this context unit has running sessions: end them or move them to another unit first"

### Requirement: A new unit's frontmatter
When the server creates a unit file it SHALL set `name`, `parents`, `priority`, `status` and
`repos` itself and SHALL copy every other frontmatter key of the unit template, with its value, after
them in the template's order. A template key the server owns (`name`, `parents`, `priority`,
`status`, `repos`, `ongoing`, `links`, `presets`) SHALL be ignored. Without a template, or with a
template without readable frontmatter, the new unit SHALL have no `kind` and no `tags`. The template
SHALL be `unit_template` in the config file or `--unit-template`, else a built-in body; no other
location SHALL be searched. The frontmatter SHALL start with the comment
`# Written by cockpit web; edit the body below, not this block.`, and a file with another comment or
none SHALL be read as before.

#### Scenario: Kind and tags from the template
- **GIVEN** a template whose frontmatter has `kind: task   # customer | task`, `tags: [context-unit]` and `priority: 9`
- **WHEN** the owner creates a unit
- **THEN** the unit has `kind: task` and `tags: [context-unit]`, and its priority is the next free rank

#### Scenario: No template
- **GIVEN** no `unit_template` and no `--unit-template`
- **WHEN** the owner creates a unit
- **THEN** the unit has no `kind` and no `tags`

#### Scenario: Old header comment
- **GIVEN** a unit file whose frontmatter starts with `# Written by the cockpit helper; ...`
- **WHEN** it is read, then written
- **THEN** it is read normally and written with the new comment

### Requirement: Read view of the units
`cockpit units --json --units <dir>` and `GET /session/units` SHALL answer
`{"version": 1, "units": [...]}` with, per unit, `slug`, `name`, `kind` (`""` when absent), `status`,
`ongoing`, `rank`, `repos`, `file` (absolute path), `summary` and `tasks` (`text`, `owner`, `waiting`,
`due`; the open tasks in file order). Units SHALL be in the order of the page: ongoing units
(`rank` null), active projects by priority (`rank` 1, 2, ... counting active non-ongoing units
only), then parked units (`rank` null). Archived units SHALL be left out. The CLI SHALL read the
folder without a server and SHALL NOT write any file; it SHALL exit non-zero with a message when the
folder cannot be read.

#### Scenario: Order and ranks
- **GIVEN** an ongoing unit, two active projects, a parked unit and an archived unit
- **WHEN** the view is read
- **THEN** the units are ongoing, P1, P2, parked, with ranks null, 1, 2, null, and no archived unit

### Requirement: Unit summary
`summary` SHALL be the first paragraph of the page after its `# heading` as plain text of at most
about 300 characters, cut at a word boundary with "…". HTML comments, blank lines and placeholder
lines starting with "To fill in" or "What this is, in a few lines" SHALL be skipped, and the search
SHALL stop at the first `## ` heading. It SHALL be `""` when there is none.

#### Scenario: Placeholders and comments
- **GIVEN** a page with a comment and a placeholder line before its first real paragraph
- **WHEN** the view is read
- **THEN** the summary is that paragraph

### Requirement: The file field is the page file
`file` in the units view SHALL be the absolute path of the unit's page: `.../<slug>/index.md`, or the
legacy `.../<slug>.md` while it is not migrated. The CLI SHALL stay read-only.

#### Scenario: Both layouts
- **GIVEN** a unit folder `a/index.md` and a legacy `b.md`
- **WHEN** `cockpit units --json` runs
- **THEN** `file` is `.../a/index.md` for `a` and `.../b.md` for `b`

# Spec Delta

## MODIFIED Requirements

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

## ADDED Requirements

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

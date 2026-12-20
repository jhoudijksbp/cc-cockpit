# Spec Delta

## MODIFIED Requirements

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
The `sessions` key of a unit file SHALL NOT decide this.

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

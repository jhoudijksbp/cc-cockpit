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
on each `/state`, skip files it cannot read with a reason in `units.errors`, and never write them.

#### Scenario: A broken file
- **GIVEN** a unit file whose frontmatter is not valid YAML
- **WHEN** the page asks for the state
- **THEN** the other units are shown and the file is named in the errors

### Requirement: Sessions by unit
A session SHALL belong to the unit whose `sessions` lists its ID; else to the one active unit
whose `repos` lists its repository; else to an automatic group of its repository. A repository in
more than one active unit SHALL put its sessions under "Which unit?".

#### Scenario: A repository in two units
- **GIVEN** two active units that both list `shop` in `repos`
- **WHEN** a session runs in `/workspaces/shop`
- **THEN** it is under "Which unit?"

#### Scenario: An explicit session wins
- **GIVEN** a unit whose `sessions` lists a session's ID, and another unit with its repository
- **THEN** the session is in the first unit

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

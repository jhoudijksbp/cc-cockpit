# Spec Delta

## RENAMED Requirements

- FROM: `### Requirement: A closed unit gives no context`
- TO: `### Requirement: An archived unit gives no context`

## MODIFIED Requirements

### Requirement: An archived unit gives no context
For a session whose unit has the status `archived`, the route SHALL answer `unit: null` and the note
`the context unit <name> is archived`, and no page. A unit file that says `closed` SHALL be read as
`archived`.

#### Scenario: A session of a closed unit
- **GIVEN** a unit with status `archived` that a session is still pinned to
- **WHEN** the session asks for its context
- **THEN** the answer has no unit, no page, and the note that the unit is archived

#### Scenario: The old status name
- **GIVEN** a unit file with `status: closed`
- **WHEN** the file is read
- **THEN** the unit is archived

### Requirement: Tasks are not changed through the page edit
An edit whose `old` or `new` contains a task line (`- [ ]` or `- [x]`), or that would change one,
SHALL be refused with the reason "tasks are changed with /session/tasks". An archived unit SHALL be
refused too.

#### Scenario: A task line in an edit
- **WHEN** an edit's `new` adds the line `- [ ] sneaky`
- **THEN** the request is refused with "tasks are changed with /session/tasks"

#### Scenario: A closed unit
- **GIVEN** a unit with status `archived`
- **WHEN** one of its sessions sends an edit
- **THEN** it is refused and nothing is written

### Requirement: Context on demand
The `/cu:context` command SHALL fetch `/session/context` for the session it runs in and give the
answer to Claude as context, saying in one line which unit the session works in, or why there is
none (the cockpit unreachable, a refusal, no unit, an archived unit).

#### Scenario: Load the context
- **GIVEN** a session in a unit
- **WHEN** the user runs `/cu:context`
- **THEN** Claude has the unit's page and links, and names the unit

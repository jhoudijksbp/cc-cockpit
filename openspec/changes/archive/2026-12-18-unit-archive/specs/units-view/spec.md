# Spec Delta

## ADDED Requirements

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

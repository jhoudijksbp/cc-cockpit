# Spec Delta

## ADDED Requirements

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

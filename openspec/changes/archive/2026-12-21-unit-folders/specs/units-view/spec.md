# Spec Delta

## ADDED Requirements

### Requirement: The file field is the page file
`file` in the units view SHALL be the absolute path of the unit's page: `.../<slug>/index.md`, or the
legacy `.../<slug>.md` while it is not migrated. The CLI SHALL stay read-only.

#### Scenario: Both layouts
- **GIVEN** a unit folder `a/index.md` and a legacy `b.md`
- **WHEN** `cockpit units --json` runs
- **THEN** `file` is `.../a/index.md` for `a` and `.../b.md` for `b`

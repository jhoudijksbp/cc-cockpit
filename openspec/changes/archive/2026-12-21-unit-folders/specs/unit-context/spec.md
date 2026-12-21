# Spec Delta

## ADDED Requirements

### Requirement: A unit is a folder
A unit SHALL be `<units>/<slug>/index.md`. Other files in that folder SHALL belong to the unit and
SHALL NOT be read as units. A folder without `index.md`, a folder named `index` or `ambiguous`, and a
top-level `index.md` or `.pages` SHALL NOT be units. A legacy file `<units>/<slug>.md` SHALL still be
read as the unit with the same slug; when `<slug>/index.md` also exists the folder SHALL win and the
file SHALL be reported under the units errors. Slugs and the unit state SHALL not change.

#### Scenario: Other pages are not units
- **GIVEN** `shop/index.md` and `shop/notes.md`
- **WHEN** the units are read
- **THEN** there is one unit, `shop`

#### Scenario: Folder wins
- **GIVEN** `shop/index.md` and `shop.md`
- **WHEN** the units are read
- **THEN** the unit is the folder's page and `shop.md` is listed under the errors

### Requirement: Writes find the page
A new unit (and an auto group that becomes a unit) SHALL be created as `<slug>/index.md`, with a slug
that is free as `<slug>.md` and as `<slug>`. Delete SHALL remove the unit's folder with everything in
it (and a legacy file of the same slug), after the running-sessions check. Every other write SHALL go
to the page file where it is, folder or legacy. Files SHALL be written atomically.

#### Scenario: Delete
- **GIVEN** a unit folder with `index.md` and `notes.md`
- **WHEN** the unit is deleted
- **THEN** the folder is gone

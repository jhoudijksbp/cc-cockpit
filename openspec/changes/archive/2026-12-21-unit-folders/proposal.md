# Proposal

## Why

A unit has one page, but the work often has more pages (decisions, notes, images). Beside a flat
`<slug>.md` they would be taken for units or sit loose in the units folder. A unit as a folder gives
the page and its own pages one place.

## What Changes

- A unit is `<units>/<slug>/index.md`. Other files in the folder belong to the unit and are never
  read as units. A folder without `index.md` is not a unit.
- Legacy `<units>/<slug>.md` files are still read as units (same slug). When both exist the folder
  wins and the file is listed under the units errors.
- `file` of the units view is the page file (`<slug>/index.md`, or the legacy file until migrated).
- New units (and auto groups that become units) are created as `<slug>/index.md`; delete removes the
  unit's whole folder; every other write goes to the page file wherever it lives.
- `cockpit web` moves each legacy file to `<slug>/index.md` at start and after "Sync now", rewriting
  the relative links of the body so they still resolve.

## Out of scope

Changing slugs or the unit state. A page-side rename of the slug (rename changes the name only).
Reading the other pages of a unit into a session's context.

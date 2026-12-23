# Spec Delta

## ADDED Requirements

### Requirement: The repos of a unit are managed on the page
The ⋯ menu of a unit card, not of an automatic group, SHALL have "Repos…", which lists the unit's
repos with a way to add one and to remove each after a confirmation. `/units/repos/add` SHALL accept a
folder name, or a path of which it keeps the last folder, and SHALL refuse a repo the unit already has.
Both routes SHALL refuse an automatic group and SHALL change only the frontmatter.

#### Scenario: Add a repo without a running session
- **GIVEN** a unit and no session in the repo `webshop`
- **WHEN** the owner adds `~/git/webshop`
- **THEN** the unit's `repos` has `webshop`

#### Scenario: Remove a repo
- **GIVEN** a unit with repo `b`, one session of `b` the owner moved to the unit and one that landed there
- **WHEN** the owner removes `b`
- **THEN** the moved session stays in the unit and the other goes to the group of its repo

### Requirement: A repo in several units is shown
`/state` SHALL give each repo of a unit with the names of the other active units that list it
(`repos: [{name, alsoIn}]`). The dialog SHALL say for such a repo which units those are and that its
sessions the owner has not placed go to "Which unit?".

#### Scenario: Shared repo
- **GIVEN** the active units Alpha and Beta that both list `infra`
- **WHEN** the owner opens "Repos…" of Alpha
- **THEN** `infra` says it is also in Beta

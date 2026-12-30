# Spec Delta

## MODIFIED Requirements

### Requirement: An automatic group becomes a unit by choice
The server SHALL write a unit file for an automatic group only when the owner gives the group
content or a status that needs a page: renaming it, adding a preset, parking it,
marking it ongoing, merging into it, or ranking it above a unit. Starting a session in an
automatic group or moving a session to it SHALL NOT create a file. Adding a link, a repo or a task to an automatic group SHALL be refused. A start SHALL keep the launch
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
- **WHEN** the owner renames it, adds a preset, parks it, marks it ongoing or merges into it
- **THEN** a unit file exists for it

#### Scenario: A reorder
- **GIVEN** two automatic groups and a unit
- **WHEN** the owner puts one automatic group above the unit
- **THEN** that group is a unit file with a rank and the other is still without a file

## ADDED Requirements

### Requirement: Links are the links under References
The links of a unit SHALL be the Markdown links with an `https://` address or an absolute path under
the `References` heading of its page, each address once. Links in code, comments and images, and
links elsewhere on the page, SHALL NOT count. The card SHALL show an icon for each; its kind SHALL
follow from the address.

#### Scenario: A session adds a source
- **GIVEN** a page edit the owner approved that adds `- [Channel](https://acme.slack.com/archives/C0123ABCDEF)` under References
- **WHEN** the page is written
- **THEN** the unit's card shows a Slack icon for it

### Requirement: The cockpit changes only lines that are a link
Adding a link on the page SHALL add a list item with only that link at the end of References, and the
section at the end of the page when it is missing. Renaming and removing SHALL change only list items
that hold the link and nothing else; for a link in a sentence they SHALL be refused, and the dialog
SHALL offer neither. The rest of the file SHALL stay byte for byte as it was. A link that would not
read back SHALL be refused.

#### Scenario: A link in a sentence
- **GIVEN** the line `- The open PR is [#19](https://example.com/19), from SWB.` under References
- **WHEN** the owner opens Links…
- **THEN** the link is listed without Rename and Remove

### Requirement: Frontmatter links move to the page
At start and after a sync the server SHALL move each link in the frontmatter `links` of a unit file to
References, unless its address is there already, and remove the key. An entry that is no usable link
SHALL stay. Until a file is moved its frontmatter links SHALL be shown, and changing one SHALL move them.

#### Scenario: Move once
- **GIVEN** a unit file with two links in its frontmatter, one of which is also under References
- **WHEN** the server starts twice
- **THEN** the other is added under References once, and the frontmatter has no `links`

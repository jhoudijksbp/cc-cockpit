# Spec Delta

## ADDED Requirements

### Requirement: A new unit's frontmatter
When the server creates a unit file it SHALL set `name`, `parents`, `priority`, `status` and
`repos` itself and SHALL copy every other frontmatter key of the unit template, with its value, after
them in the template's order. A template key the server owns (`name`, `parents`, `priority`,
`status`, `repos`, `ongoing`, `links`, `presets`) SHALL be ignored. Without a template, or with a
template without readable frontmatter, the new unit SHALL have no `kind` and no `tags`. The template
SHALL be `unit_template` in the config file or `--unit-template`, else a built-in body; no other
location SHALL be searched. The frontmatter SHALL start with the comment
`# Written by cockpit web; edit the body below, not this block.`, and a file with another comment or
none SHALL be read as before.

#### Scenario: Kind and tags from the template
- **GIVEN** a template whose frontmatter has `kind: task   # customer | task`, `tags: [context-unit]` and `priority: 9`
- **WHEN** the owner creates a unit
- **THEN** the unit has `kind: task` and `tags: [context-unit]`, and its priority is the next free rank

#### Scenario: No template
- **GIVEN** no `unit_template` and no `--unit-template`
- **WHEN** the owner creates a unit
- **THEN** the unit has no `kind` and no `tags`

#### Scenario: Old header comment
- **GIVEN** a unit file whose frontmatter starts with `# Written by the cockpit helper; ...`
- **WHEN** it is read, then written
- **THEN** it is read normally and written with the new comment

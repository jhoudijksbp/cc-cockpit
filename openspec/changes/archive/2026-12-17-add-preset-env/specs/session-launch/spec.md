# Spec Delta

## ADDED Requirements

### Requirement: Variables per preset
The presets file MAY hold `env` lines, `env <target> NAME=value`, where the target is `*` for
every preset or the name of one. Starting a preset SHALL type its variables before
`claude-docker`, as written: the `*` ones first, with a preset's own line replacing a `*` one of
the same name. The value SHALL be passed unquoted, as shell code; a `#` after a space starts a
comment. An `env` line whose target is no preset SHALL be reported with its line number.
Without `env` lines a preset SHALL start as before.

#### Scenario: A token per preset
- **GIVEN** the lines `env * GH_TOKEN=$(tool token personal)` and `env shop GH_TOKEN=$(tool token work)`
- **WHEN** the user starts `shop`
- **THEN** its window shows and runs `GH_TOKEN=$(tool token work) claude-docker <folder> --gh`

#### Scenario: The default
- **GIVEN** the same lines and a preset `cockpit` without its own `env` line
- **WHEN** the user starts `cockpit`
- **THEN** its command starts with `GH_TOKEN=$(tool token personal)`

#### Scenario: A typo
- **GIVEN** the line `env shpo A=1` and no preset `shpo`
- **WHEN** the inbox reads the presets
- **THEN** it reports that line as not matching a preset, and the presets still start

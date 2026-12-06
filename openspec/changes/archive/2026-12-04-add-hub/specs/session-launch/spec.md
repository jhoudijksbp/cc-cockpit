# Spec Delta

## Purpose

Starts a new Claude Code session in claude-docker from the inbox, from a short list of the
user's own presets, so the next task is one key and one choice away.

## ADDED Requirements

### Requirement: Presets
The user SHALL keep their presets in one file in cc-cockpit's configuration directory: per line
a name, a folder, and optional claude-docker options.

#### Scenario: A preset
- **GIVEN** the line `shop  ~/Projects/webshop  --gh`
- **WHEN** the inbox reads the presets
- **THEN** it offers `shop`, which starts claude-docker on that folder with `--gh`

#### Scenario: No presets file
- **WHEN** the user presses `n` and there is no presets file
- **THEN** the inbox says where the file goes and what a line looks like

### Requirement: Start a session from a preset
In the inbox, `n` SHALL show the presets; choosing one SHALL open a new tmux window named after
the preset, start claude-docker there with the preset's folder and options, and show that window.

#### Scenario: Start the next task
- **WHEN** the user presses `n` and chooses `shop`
- **THEN** a tmux window `shop` opens running claude-docker on the webshop folder with `--gh`, and tmux shows it

#### Scenario: Change of mind
- **WHEN** the user presses `n` and then Escape
- **THEN** the list of sessions shows again and nothing starts

### Requirement: The window outlives the session
The new window SHALL keep a shell after claude-docker ends, so the user can read its last output
or start it again.

#### Scenario: Session ends
- **WHEN** the user types `/exit` in a session started from a preset
- **THEN** its window stays, with a shell prompt

# session-launch Specification

## Purpose
Starts a new Claude Code session in claude-docker from the inbox, from a short list of the
user's own presets, so the next task is one key and one choice away.

## Requirements

### Requirement: Presets
The user SHALL keep their presets in one file in cc-cockpit's configuration directory: per line
a name, a folder, and optional claude-docker options.

#### Scenario: A preset
- **GIVEN** the line `shop  ~/Projects/webshop  --gh`
- **WHEN** the inbox reads the presets
- **THEN** it offers `shop`, which starts claude-docker on that folder with `--gh`

#### Scenario: No presets file
- **WHEN** the user presses `n` and there is no presets file
- **THEN** the inbox says where the file goes, what a line looks like, and that `e` opens it

### Requirement: Edit the presets from the inbox
In the inbox, `e` SHALL open the presets file in the user's editor (`$VISUAL`, else `$EDITOR`,
else `vi`, as their shell sets them), creating it with a commented example when missing. When
the editor closes, the presets list SHALL show with the first new preset selected.

#### Scenario: Add a preset from the inbox
- **GIVEN** presets `shop` and `cockpit`
- **WHEN** the user presses `e`, adds a line `infra ~/Projects/infra` and closes the editor
- **THEN** the presets list shows with `infra` selected, and Enter starts it

### Requirement: Start a session from a preset
In the inbox, `n` SHALL show the presets; choosing one SHALL ask for a name, then open a new tmux
window, start claude-docker there with the preset's folder and options, and show that window.
The window SHALL be named with the name typed, or after the preset when the name is empty.
Escape at the name SHALL go back to the presets without starting anything.

#### Scenario: Start the next task
- **WHEN** the user presses `n`, chooses `shop` and presses Enter at the name without typing one
- **THEN** a tmux window `shop` opens running claude-docker on the webshop folder with `--gh`, and tmux shows it, and the session keeps Claude Code's name

### Requirement: Name the new task at its start
A name typed at the start SHALL be given to the session that appears in the new window's pane,
as if the user had named it with `r`. It SHALL wait at most 10 minutes for that session; sessions
that were already there SHALL not get it.

#### Scenario: Name the new task
- **WHEN** the user presses `n`, chooses `shop`, types `fix login` and presses Enter
- **THEN** a tmux window `fix login` opens running claude-docker, and once the session shows up in the inbox its row says `fix login`

#### Scenario: Change of mind
- **WHEN** the user presses `n` and then Escape
- **THEN** the list of sessions shows again and nothing starts

### Requirement: The window outlives the session
The new window SHALL keep a shell after claude-docker ends, so the user can read its last output
or start it again.

#### Scenario: Session ends
- **WHEN** the user types `/exit` in a session started from a preset
- **THEN** its window stays, with a shell prompt

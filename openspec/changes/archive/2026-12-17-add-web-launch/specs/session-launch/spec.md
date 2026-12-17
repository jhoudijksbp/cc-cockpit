# Spec Delta

## MODIFIED Requirements

### Requirement: Presets
The user SHALL keep their presets in one file in cc-cockpit's configuration directory: per line
an optional name, a folder, and optional claude-docker options. The folder SHALL be the first
word that starts with `/`, `~` or `.`; the words before it, joined by single spaces, are the
name (one word, several words, or none), and the words after it are the options. A line in which
no word starts with `/`, `~` or `.` SHALL be read the old way: first word the name, second word
the folder. A preset without a name SHALL show as its launch label: the folder's base name
followed by the options as written. A relative folder SHALL start with `./` or `../`.

#### Scenario: A preset
- **GIVEN** the line `shop  ~/Projects/webshop  --gh`
- **WHEN** the inbox reads the presets
- **THEN** it offers `shop`, which starts claude-docker on that folder with `--gh`

#### Scenario: A name of several words
- **GIVEN** the line `billing fixes  ~/Projects/billing-api  --gh`
- **WHEN** the inbox reads the presets
- **THEN** it offers `billing fixes`, with that folder and `--gh`

#### Scenario: No name
- **GIVEN** the line `~/Projects/web-shop --yolo --gh`
- **WHEN** the inbox reads the presets
- **THEN** it offers `web-shop --yolo --gh`

#### Scenario: A relative folder
- **GIVEN** the line `api  ./api  --gh`
- **WHEN** the inbox reads the presets
- **THEN** the folder is `./api` and the name is `api`

#### Scenario: An old file
- **GIVEN** a presets file written before this change, with lines like `shop  ~/Projects/webshop  --gh` and `infra  infra`
- **WHEN** the inbox reads it
- **THEN** every line reads as before, `infra` with the folder `infra`

#### Scenario: No presets file
- **WHEN** the user presses `n` and there is no presets file
- **THEN** the inbox says where the file goes, what a line looks like, and that `e` opens it

### Requirement: Start a session from a preset
In the inbox, `n` SHALL show the presets by name, or by launch label when a preset has no name;
choosing one SHALL ask for a name, then open a new tmux window, start claude-docker there with
the preset's folder and options, and show that window. The window SHALL be named with the name
typed, else after the preset, else after the preset's launch label. Escape at the name SHALL go
back to the presets without starting anything.

#### Scenario: Start the next task
- **WHEN** the user presses `n`, chooses `shop` and presses Enter at the name without typing one
- **THEN** a tmux window `shop` opens running claude-docker on the webshop folder with `--gh`, and tmux shows it, and the session keeps Claude Code's name

#### Scenario: A preset without a name
- **GIVEN** the preset `~/Projects/web-shop --yolo`
- **WHEN** the user starts it and types no name
- **THEN** the tmux window is called `web-shop --yolo`

## ADDED Requirements

### Requirement: Quoted names in env lines
An `env` target that is a name with spaces SHALL be written in double quotes:
`env "billing fixes" NAME=value`. An `env` line SHALL NOT address a preset without a name; such
a preset only gets the `*` lines.

#### Scenario: A name with spaces
- **GIVEN** the preset `billing fixes  ~/Projects/billing-api` and the line `env "billing fixes" GH_TOKEN=$(tool token work)`
- **WHEN** the user starts that preset
- **THEN** its command starts with `GH_TOKEN=$(tool token work)`

#### Scenario: A preset without a name
- **GIVEN** the preset `~/Projects/web-shop` and the lines `env * A=1` and `env "web-shop" B=2`
- **WHEN** the user starts it
- **THEN** its command has `A=1`, and the second line is reported as matching no preset

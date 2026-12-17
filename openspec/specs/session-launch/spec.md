# session-launch Specification

## Purpose
Starts a new Claude Code session in claude-docker from the inbox, from a short list of the
user's own presets, so the next task is one key and one choice away.

## Requirements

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

### Requirement: Edit the presets from the inbox
In the inbox, `e` SHALL open the presets file in the user's editor (`$VISUAL`, else `$EDITOR`,
else `vi`, as their shell sets them), creating it with a commented example when missing. When
the editor closes, the presets list SHALL show with the first new preset selected.

#### Scenario: Add a preset from the inbox
- **GIVEN** presets `shop` and `cockpit`
- **WHEN** the user presses `e`, adds a line `infra ~/Projects/infra` and closes the editor
- **THEN** the presets list shows with `infra` selected, and Enter starts it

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

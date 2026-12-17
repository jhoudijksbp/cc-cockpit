# Spec Delta

## ADDED Requirements

### Requirement: Go to a session in a Ghostty tab
A click on a row, or `Enter` on the selected row, SHALL go to the session as the inbox does: tmux
switches to its pane and Ghostty comes to the front, or, when the session runs in a plain Ghostty
tab, that tab is focused. When that fails, the row SHALL show the reason. This replaces "Go to a
session" of `add-web-page`.

#### Scenario: A Ghostty tab
- **GIVEN** a session started in a Ghostty tab outside tmux
- **WHEN** the user clicks its row
- **THEN** that tab is focused

#### Scenario: A tmux session
- **GIVEN** a session in a tmux pane
- **WHEN** the user clicks its row
- **THEN** tmux shows that pane and Ghostty is in front

#### Scenario: Not findable
- **WHEN** no pane or tab can be found
- **THEN** the row shows why, and nothing else changes

### Requirement: New session from the page
The key `n`, and a button in the summary bar, SHALL open a New session dialog with the presets
(by label, with folder and options), and under them "From running sessions": the launches of
running sessions that no preset covers, each once, with a "Save as preset" action. Arrow keys
move, Enter starts the selected one, Esc closes. While starting, the dialog SHALL show that it is
busy; on success it SHALL close and say where the session opened; on failure it SHALL show the
reason.

#### Scenario: Start a preset
- **GIVEN** the preset `shop  ~/Projects/web-shop  --gh`
- **WHEN** the user presses `n`, selects `shop` and presses Enter
- **THEN** a window opens running claude-docker on that folder with `--gh`, and the page says where

#### Scenario: Start a suggestion
- **GIVEN** a running session started with `~/Projects/web-shop --yolo` and no preset for that
- **WHEN** the user opens New session
- **THEN** `web-shop --yolo` is listed under "From running sessions", and Enter starts it

#### Scenario: Save a suggestion
- **WHEN** the user chooses "Save as preset" on a suggestion
- **THEN** a preset line for that folder and options is added to the presets file and the dialog lists it as a preset

#### Scenario: Failure
- **WHEN** the start fails
- **THEN** the dialog stays open and shows the reason

### Requirement: Only presets and suggestions start
The page SHALL start only a preset of the file, identified by its line and its text, or a
current suggestion, identified by its folder and options. Any other request SHALL be refused, and
a preset whose line changed SHALL be refused with 409 and the fresh list.

#### Scenario: Not a preset
- **WHEN** a request names a folder and options that match no preset and no current suggestion
- **THEN** it is refused and nothing starts

#### Scenario: A changed file
- **WHEN** a request names a preset line whose text is not in the file now
- **THEN** the answer is 409 and nothing starts

### Requirement: Name a new session at its start
An optional name given at the start SHALL be given to the first new session that shows up in the
pane or tty that was opened, within 10 minutes, as if the user had renamed it. Sessions that were
already there SHALL not get it.

#### Scenario: A name at the start
- **WHEN** the user starts `shop` from the page with the name `fix login`
- **THEN** once the session shows up, its row says `fix login`

#### Scenario: Too late
- **WHEN** no new session shows up in that pane or tty within 10 minutes
- **THEN** the name is dropped

### Requirement: Where a new session opens
The `terminal` setting in `~/.config/cc-cockpit/config` SHALL be `tmux` or `ghostty`. With `tmux`,
or when it is not set, a new session SHALL open in a new tmux window, as the inbox does. With
`ghostty`, it SHALL open in a new Ghostty tab in the preset's folder and type the same command
line. The inbox's `n` SHALL stay in tmux.

#### Scenario: Default
- **GIVEN** no `terminal` setting
- **WHEN** the user starts a preset from the page
- **THEN** a new tmux window opens

#### Scenario: Ghostty
- **GIVEN** `terminal=ghostty`
- **WHEN** the user starts a preset from the page
- **THEN** a new Ghostty tab opens in the preset's folder, with the same command line

#### Scenario: The inbox stays in tmux
- **GIVEN** `terminal=ghostty`
- **WHEN** the user starts a preset with `n` in the inbox
- **THEN** a new tmux window opens, as before: the setting is for the page

### Requirement: Edit the presets from the page
The key `e`, and a button in the summary bar, SHALL open a Presets dialog that lists the presets
and `env` lines, and lets the user add, change and delete each. A change SHALL edit that one line
of the file in place, keeping every other line and comment as it was, and SHALL be written
atomically; a missing file SHALL be created with the commented example.

#### Scenario: Add a preset
- **WHEN** the user adds a preset `infra`, folder `~/Projects/infra`, options `--gh`
- **THEN** the line `infra  ~/Projects/infra  --gh` is added after the last preset line, and the file's other lines and comments are unchanged

### Requirement: Edits are guarded
A change or deletion
SHALL carry the line number and the line as the page read it, and SHALL be refused when that line
is not exactly that now: the page then shows "the presets file changed; it has been reloaded"
and the fresh list.

#### Scenario: The file changed meanwhile
- **GIVEN** the page shows line 3, and the user edits the file in an editor
- **WHEN** the user saves a change to line 3 on the page
- **THEN** nothing is written, and the page shows the reload message with the fresh list

### Requirement: Valid preset and env lines only
A name SHALL NOT start with `/`, `~`, `.` or `#`, and SHALL NOT be `env`; a folder SHALL be one
word, and a folder with spaces SHALL be refused with that reason; options SHALL be words without
`#`; an `env` name SHALL match `[A-Za-z_][A-Za-z0-9_]*` and its value SHALL be one line without
` #`.

#### Scenario: A folder with spaces
- **WHEN** the user saves a preset whose folder contains a space
- **THEN** it is refused and the reason says folders with spaces are not supported yet

#### Scenario: A name that would read as a folder
- **WHEN** the user saves a preset named `.hidden`
- **THEN** it is refused, because the line would read back differently

### Requirement: Env lines are confirmed on the Mac
Saving a new or changed `env` line from the page SHALL first show the exact line in a native
macOS dialog (buttons Cancel and Save, default Cancel, giving up after 120 seconds), and SHALL save only when the user chooses Save. When it is cancelled or times out,
nothing SHALL be written and the page SHALL say "not confirmed on the Mac". Deleting an `env`
line and saving one unchanged SHALL need no dialog. The page SHALL say next to Save that this is
confirmed on the Mac.

#### Scenario: Confirm
- **WHEN** the user saves `env * GH_TOKEN=$(tool personal)` on the page and chooses Save in the Mac dialog
- **THEN** the line is in the file

#### Scenario: Cancel
- **WHEN** the user chooses Cancel, or the dialog times out
- **THEN** the file is unchanged and the page says it was not confirmed on the Mac

#### Scenario: A page that is not the user
- **GIVEN** a script on an allowed embedding site posts a new `env` line
- **WHEN** nobody answers the dialog
- **THEN** nothing is saved

#### Scenario: Delete
- **WHEN** the user deletes an `env` line
- **THEN** it is removed without a dialog

### Requirement: Risky preset changes are confirmed on the Mac
Saving a preset from the page SHALL first ask in the same native dialog, showing the new line and
why, when the preset has (or by its new name gets) `env` lines of its own and is new, renamed or
moved to another folder, or when it gets a folder among its options that it did not have. Other
preset saves SHALL need no dialog. Cancel or a timeout SHALL write nothing.

#### Scenario: A token does not move unseen
- **GIVEN** preset `billing` with `env billing GH_TOKEN=$(tool work)`
- **WHEN** the page saves it with another folder
- **THEN** the Mac dialog says its env lines go with it to that folder, and only Save writes it

#### Scenario: An extra folder
- **WHEN** the page adds `~/.ssh` to a preset's options
- **THEN** the Mac dialog says it mounts more folders, and only Save writes it

#### Scenario: A flag needs no dialog
- **WHEN** the page adds `--yolo` to a preset with `env` lines, keeping its name and folder
- **THEN** it is saved at once

### Requirement: Keys for New session and Presets
The page SHALL also handle `n` and `e`, in the capture phase, and stop the host page from also
acting on them; `p` SHALL stay unhandled. While a dialog is open the list's hotkeys SHALL not act. This replaces "Keys that do not clash" of `add-web-page`
where it says `n` and `e` are not handled.

#### Scenario: Embedded in a host that binds `n`
- **GIVEN** the page embedded in a site that binds `n`
- **WHEN** the user presses `n` while the page is visible
- **THEN** New session opens and the host does not act

#### Scenario: Typing in a dialog
- **WHEN** a dialog is open and the user types `1` in its name field
- **THEN** it is text, and no priority changes

### Requirement: Dialogs inside the mount
Dialogs SHALL be modal over the page's mount, not the whole host page, keep focus inside, close
with Esc, work with mouse and keyboard, use the scoped styles in light and dark colours, and fit
375 px.

#### Scenario: A host page stays usable
- **GIVEN** the page embedded in a host with its own menu
- **WHEN** a dialog is open
- **THEN** it covers only the page's mount, and the host's menu is not covered

#### Scenario: Esc
- **WHEN** a dialog is open and the user presses Esc
- **THEN** it closes and nothing changes

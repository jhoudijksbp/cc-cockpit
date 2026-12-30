# web-page Specification

## Purpose

TBD - created by archiving change add-web-page. Update Purpose after archive.

## Requirements

### Requirement: A web page next to the inbox
`cockpit web` SHALL serve a page at `http://127.0.0.1:47232` that shows the live sessions of the
feed with their priority, name, state, title, repository and branch or worktree, time in state,
and stats, using the same priorities and names as the inbox. It SHALL refresh every two seconds
while the page is visible, and SHALL say plainly when the feed or the server cannot be reached.

#### Scenario: Open the page
- **GIVEN** `cockpit web` runs and the feed has three sessions
- **WHEN** the user opens `http://127.0.0.1:47232`
- **THEN** the three sessions show, with a summary line of how many wait, how many are your turn and how many sessions there are

#### Scenario: Feed down
- **GIVEN** the feed is not running
- **WHEN** the page asks for the state
- **THEN** it shows that the feed is not reachable, and no sessions

#### Scenario: Hidden tab
- **WHEN** the browser tab is hidden
- **THEN** the page stops polling, and refreshes at once when the tab is shown again

### Requirement: Loopback only
`cockpit web` SHALL listen on a loopback address only and SHALL refuse any other `--listen`
value.

#### Scenario: Not loopback
- **WHEN** the user runs `cockpit web --listen 0.0.0.0:47232`
- **THEN** it exits with an error and listens on nothing

### Requirement: Local Host header
Every request SHALL carry a `Host` of `127.0.0.1`, `localhost` or `[::1]` with the server's
port; any other request SHALL be answered 403.

#### Scenario: DNS rebinding
- **WHEN** a request arrives with `Host: evil.example:47232`
- **THEN** the answer is 403

### Requirement: Allowed origins for the API
A POST to the API SHALL be accepted only with an `Origin` that is the server's own origin or one
given with `--origin`. `GET /state` SHALL be accepted without `Origin` or with an allowed one.
An allowed foreign origin SHALL get `Access-Control-Allow-Origin` for that origin and
`Vary: Origin`, and its preflight SHALL be answered; a refused request SHALL get no CORS header.
A POST body SHALL be JSON (415 otherwise), at most 4 KiB, and malformed JSON SHALL be 400.

#### Scenario: Another site
- **WHEN** a page from `https://other.example` POSTs to `/go`
- **THEN** the answer is 403, nothing happens in tmux, and there is no CORS header

#### Scenario: A POST without Origin
- **WHEN** a request without `Origin` POSTs to `/priority`
- **THEN** the answer is 403 and no priority changes

#### Scenario: An embedding page
- **GIVEN** `cockpit web --origin http://127.0.0.1:8000`
- **WHEN** a page from `http://127.0.0.1:8000` sends a preflight and then a POST to `/priority`
- **THEN** the preflight is answered with that origin allowed, and the POST is accepted

#### Scenario: Not JSON
- **WHEN** a POST arrives with `Content-Type: text/plain`
- **THEN** the answer is 415

### Requirement: Grouped by preset
The page SHALL group sessions by the preset whose folder has the session's repository as its
base name. Presets that share a folder SHALL form one group named by their names joined with
` / `. A session that matches no preset SHALL get a group named after its repository and marked
as automatic. Only groups with live sessions SHALL show. Sessions in a group SHALL be in the
inbox's order, and groups SHALL be ordered by their most urgent session.

#### Scenario: One preset
- **GIVEN** a preset `shop` on `~/Projects/web-shop` and two sessions in `/workspaces/web-shop`
- **WHEN** the page shows them
- **THEN** both are in the group `shop`

#### Scenario: Two presets on one folder
- **GIVEN** presets `shop` and `shop-gh` on the same folder
- **WHEN** a session in that folder shows
- **THEN** its group is called `shop / shop-gh`

#### Scenario: No preset
- **GIVEN** a session in `/workspaces/infra` and no preset on a folder `infra`
- **WHEN** the page shows it
- **THEN** it is in an automatic group `infra`

#### Scenario: Most urgent first
- **GIVEN** group `a` with only a busy session and group `b` with a waiting one
- **WHEN** the page shows them
- **THEN** `b` comes before `a`

### Requirement: Priority from the page
The page SHALL let the user set a session's priority to P1 to P9 with a menu on its badge or the
keys `1` to `9`, store it like the inbox does, and show the new order at once. A priority for a
session the feed does not list SHALL be refused with 404.

#### Scenario: From the menu
- **WHEN** the user clicks the `P2` badge of a session and picks `P1`
- **THEN** the session shows as P1, and the inbox shows it as P1 too

#### Scenario: From the inbox
- **GIVEN** the page is open
- **WHEN** the user sets a session to P3 in the inbox
- **THEN** the page shows P3 within a few seconds, and a priority set on the page afterwards does not undo other sessions' changes

### Requirement: Name from the page
The page SHALL let the user type a name for a session with the pencil or `r`: Enter saves,
Escape changes nothing, an empty name brings back Claude Code's name. The name SHALL be stored
like the inbox stores it, and a non-empty name SHALL rename the session's tmux window; a failed
rename SHALL not undo the stored name.

#### Scenario: Rename
- **WHEN** the user presses `r` on a selected session, types `review` and presses Enter
- **THEN** the row shows `review`, the name is in the inbox too, and the tmux window is called `review`

#### Scenario: Escape
- **WHEN** the user presses `r`, types and presses Escape
- **THEN** the name is unchanged

### Requirement: Go to a session
A click on a row, or `Enter` on the selected row, SHALL switch tmux to the session's pane. When
that fails, the row SHALL show the reason.

#### Scenario: Click
- **WHEN** the user clicks a session's row
- **THEN** tmux shows that session's pane

#### Scenario: A failed jump
- **WHEN** the jump fails
- **THEN** the row shows why, and nothing else changes

### Requirement: Keys that do not clash
The page SHALL handle `↑` `↓` `k` `j`, `Enter`, `r` and `1` to `9`, in the capture phase, and SHALL
stop the host page from also acting on them. Keys SHALL be ignored while the user types in a
field and while Ctrl, Meta or Alt is held. `n`, `e` and `p` SHALL NOT be handled, so a host
page keeps them.

#### Scenario: Embedded in a host that binds `p`
- **GIVEN** the page embedded in a site that binds `p` to "previous page"
- **WHEN** the user presses `p`
- **THEN** the host acts and the page does not

#### Scenario: Typing a name
- **WHEN** the user types `1` in the rename field
- **THEN** it is text in the field and no priority changes

### Requirement: Embeddable
The page SHALL mount on every element with `data-cc-cockpit`, using `data-helper` as the API
base URL (same origin when empty), and SHALL scope its styles so that it does not change the
host page, in light and dark colours.

#### Scenario: In another site
- **GIVEN** a page on `http://127.0.0.1:8000` with `<div data-cc-cockpit data-helper="http://127.0.0.1:47232">`, and `--origin http://127.0.0.1:8000`
- **WHEN** it loads the script and stylesheet
- **THEN** the sessions show inside that element, and the host's own styling is unchanged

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
acting on them; `p` SHALL stay unhandled. While a dialog is open the list's hotkeys SHALL not act,
and the host page SHALL NOT act on keys pressed in the dialog or with the focus nowhere. This replaces "Keys that do not clash" of `add-web-page`
where it says `n` and `e` are not handled.

#### Scenario: Embedded in a host that binds `n`
- **GIVEN** the page embedded in a site that binds `n`
- **WHEN** the user presses `n` while the page is visible
- **THEN** New session opens and the host does not act

#### Scenario: Typing in a dialog
- **WHEN** a dialog is open and the user types `1` in its name field
- **THEN** it is text, and no priority changes

#### Scenario: Typing before a dialog has loaded
- **GIVEN** the page embedded in a site that opens its search on `s`
- **WHEN** New session is still loading and the user types `s`
- **THEN** the search does not open and the focus stays in the dialog

#### Scenario: The host's search is open
- **GIVEN** a dialog is open and the user opened the site's search
- **WHEN** the user clicks a field of the dialog and types
- **THEN** the text goes in that field and the focus stays there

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

### Requirement: Cold cache mark
The page SHALL mark a session that is waiting or your turn and has a context of 100k tokens or more
with the state of its prompt cache. The cache SHALL count as expired one hour after the session's
last state change, or five minutes when the session's model wrote nothing to the 1-hour cache. In
the 20 minutes before that the mark SHALL count down; after it, the mark SHALL show the estimated
price of loading the context again, or no price when the model's price is unknown. Before those 20
minutes, and for other sessions, there SHALL be no mark.

#### Scenario: Cache about to run out
- **GIVEN** a session with 355k tokens of context that has been your turn for 50 minutes
- **WHEN** the page shows it
- **THEN** its row says "cold in 10m"

#### Scenario: Cache ran out
- **GIVEN** the same session on Opus 5.6, 61 minutes after its last answer
- **WHEN** the page shows it
- **THEN** its row says "cold ≈$2.84"

#### Scenario: Small or working session
- **GIVEN** a session with 40k tokens of context that has been your turn for two hours, and a busy
  session with 300k
- **WHEN** the page shows them
- **THEN** neither has a mark

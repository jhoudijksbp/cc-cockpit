# Spec Delta

## ADDED Requirements

### Requirement: A web page next to the inbox
`cockpit web` SHALL serve a page at `http://127.0.0.1:47233` that shows the live sessions of the
feed with their priority, name, state, title, repository and branch or worktree, time in state,
and stats, using the same priorities and names as the inbox. It SHALL refresh every two seconds
while the page is visible, and SHALL say plainly when the feed or the server cannot be reached.

#### Scenario: Open the page
- **GIVEN** `cockpit web` runs and the feed has three sessions
- **WHEN** the user opens `http://127.0.0.1:47233`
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
- **WHEN** the user runs `cockpit web --listen 0.0.0.0:47233`
- **THEN** it exits with an error and listens on nothing

### Requirement: Local Host header
Every request SHALL carry a `Host` of `127.0.0.1`, `localhost` or `[::1]` with the server's
port; any other request SHALL be answered 403.

#### Scenario: DNS rebinding
- **WHEN** a request arrives with `Host: evil.example:47233`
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
- **GIVEN** a page on `http://127.0.0.1:8000` with `<div data-cc-cockpit data-helper="http://127.0.0.1:47233">`, and `--origin http://127.0.0.1:8000`
- **WHEN** it loads the script and stylesheet
- **THEN** the sessions show inside that element, and the host's own styling is unchanged

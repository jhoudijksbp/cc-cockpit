# Spec Delta

## MODIFIED Requirements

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

### Requirement: Embeddable
The page SHALL mount on every element with `data-cc-cockpit`, using `data-helper` as the API
base URL (same origin when empty), and SHALL scope its styles so that it does not change the
host page, in light and dark colours.

#### Scenario: In another site
- **GIVEN** a page on `http://127.0.0.1:8000` with `<div data-cc-cockpit data-helper="http://127.0.0.1:47232">`, and `--origin http://127.0.0.1:8000`
- **WHEN** it loads the script and stylesheet
- **THEN** the sessions show inside that element, and the host's own styling is unchanged

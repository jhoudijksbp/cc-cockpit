# p1-alerts Specification

## Purpose
Tells the user, outside tmux, the moment a P1 session needs them, so the most important work
never waits unnoticed.

## Requirements

### Requirement: Alert when a P1 session needs the user
cc-cockpit SHALL show one macOS notification when a P1 session becomes waiting or idle, with
its title (or name), its state and its repository; and again only after it has been busy in
between. A session waiting on background tasks does not need the user yet: it alerts only when
its turn ends with no task left.

#### Scenario: P1 session finishes its turn
- **GIVEN** a P1 session that is busy
- **WHEN** it becomes idle
- **THEN** one notification says it is the user's turn, with the session's title and repository

#### Scenario: No repeats
- **GIVEN** a notification for a P1 session that is still idle
- **WHEN** the status bar refreshes again
- **THEN** no second notification appears

#### Scenario: Not for P2 or P3
- **WHEN** a P2 session becomes waiting
- **THEN** no notification appears

### Requirement: No alerts for the past
The first time cc-cockpit runs, it SHALL take the sessions already waiting or idle as known,
without a notification.

#### Scenario: After install
- **GIVEN** two P1 sessions already idle when cc-cockpit starts
- **WHEN** the status bar refreshes for the first time
- **THEN** no notification appears

### Requirement: Click to go there
When `terminal-notifier` is installed, clicking the notification SHALL bring Ghostty to the
front and show that session's tmux pane; without it, the notification SHALL still appear,
without the click action.

#### Scenario: Click
- **GIVEN** `terminal-notifier` is installed and a notification for a P1 session
- **WHEN** the user clicks it
- **THEN** Ghostty comes to the front with that session's pane

#### Scenario: Click that cannot jump
- **GIVEN** a notification for a session that has since ended
- **WHEN** the user clicks it
- **THEN** Ghostty comes to the front, and `click.log` in the state directory says why it could not jump

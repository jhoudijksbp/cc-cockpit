# Spec Delta

## ADDED Requirements

### Requirement: Home window
The inbox SHALL live in a tmux window named `inbox` that stays open. The inbox key binding SHALL
go to that window from any window of the tmux session, and create it when it does not exist.

#### Scenario: Back home
- **GIVEN** the user is in a session's window
- **WHEN** they press the inbox key binding
- **THEN** tmux shows the `inbox` window with the list

#### Scenario: No home window yet
- **GIVEN** a tmux session without an `inbox` window
- **WHEN** the user presses the inbox key binding
- **THEN** an `inbox` window opens with the list

### Requirement: Preview of the selected session
A key SHALL open and close, under the list, the last lines of the pane of the selected session.
The preview SHALL be closed when the inbox starts and SHALL follow the selection.

#### Scenario: Read the question without going there
- **GIVEN** a waiting session in a tmux pane and the preview closed
- **WHEN** the user selects it and presses the preview key
- **THEN** the last lines of that pane show under the list, and the same key closes them

#### Scenario: Session outside tmux
- **WHEN** the preview is open on a session that does not run in a tmux pane
- **THEN** the preview says there is nothing to show and why

## MODIFIED Requirements

### Requirement: Jump to a session
Enter on a row SHALL switch tmux to the window and pane that run that session. The inbox window
SHALL stay open as it was, so the user can come back to it.

#### Scenario: Session runs in tmux
- **GIVEN** a session whose container was started in a tmux pane
- **WHEN** the user selects it and presses Enter
- **THEN** tmux shows that window with that pane active

#### Scenario: Session runs outside tmux
- **GIVEN** a session whose container was not started in tmux
- **WHEN** the user presses Enter on it
- **THEN** the inbox says it cannot jump there and stays open

## REMOVED Requirements

### Requirement: Popup and window
**Reason**: The user works from one home screen; opening and closing a popup for every session
is a chore. Replaced by "Home window".
**Migration**: The inbox key binding now goes to the `inbox` window; `install.sh` changes the
binding.

# inbox Specification

## Purpose
Shows the user, in tmux, which Claude Code sessions need them and lets them go to one with a
single key, so no split has to be checked by hand.

## Requirements

### Requirement: Two sections
The inbox SHALL show two sections: "Needs you" with the waiting and idle sessions, and below it
"Agents at work" with the busy ones, those waiting on background tasks (and any session in a
state the inbox does not know). A session moves between them as its state changes.

#### Scenario: A session starts working
- **GIVEN** a session under "Needs you" as "your turn"
- **WHEN** the user answers it and its state becomes busy
- **THEN** it moves to "Agents at work"

#### Scenario: Nothing needs the user
- **GIVEN** only busy sessions
- **WHEN** the inbox shows the list
- **THEN** "Needs you" says that nothing needs the user, and the sessions are under "Agents at work"

### Requirement: Order of the list
The inbox SHALL list sessions in this order: those waiting on the user first, then those that
finished (idle), then those waiting on background tasks, then busy ones; within each group by priority (P1 first), then by the longest
time in that state.

#### Scenario: Waiting outranks priority
- **GIVEN** a P3 session that waits and a P1 session that is busy
- **WHEN** the inbox shows the list
- **THEN** the P3 waiting session comes first

#### Scenario: Within waiting, priority then time
- **GIVEN** a P2 session waiting for 10 minutes and a P1 session waiting for 1 minute
- **WHEN** the inbox shows the list
- **THEN** the P1 session comes first

### Requirement: What each row shows
Each row SHALL show the session's priority, state, name, working directory (repository, and
worktree when there is one), how long it has been in that state, and what it waits for.

#### Scenario: A waiting session in a worktree
- **GIVEN** a session in `/workspaces/repo/.claude/worktrees/fix-x` waiting for input
- **WHEN** the inbox shows it
- **THEN** the row shows `repo` and `fix-x`, the wait time, and "input needed"

### Requirement: Name a session
In the inbox, a key SHALL let the user type a name for the selected session, starting from the
name it has. The name SHALL be kept on the host per session ID, SHALL show in the list and in P1
notifications instead of Claude Code's own name, and SHALL become the name of the session's tmux
window when that window holds only that session's pane. An empty name SHALL bring back Claude
Code's name; Escape SHALL change nothing.

#### Scenario: Two sessions on one preset
- **GIVEN** two sessions started from preset `billing`, named by Claude `billing-api-5d` and `billing-api-8f`
- **WHEN** the user selects the second, presses `r`, types `review` and presses Enter
- **THEN** the row shows `review`, and its tmux window is called `review`

#### Scenario: Back to Claude's name
- **GIVEN** a session the user named `review`
- **WHEN** the user presses `r`, clears the name and presses Enter
- **THEN** the row shows Claude Code's name again

### Requirement: Two kinds of "needs the user"
The inbox SHALL show a waiting session (Claude stopped mid-task for an answer) as "waiting" and an
idle session (Claude finished its turn) as "your turn", each in its own clearly visible colour;
a busy session SHALL look subdued. A session waiting on background tasks SHALL look subdued too,
say "bg tasks" and how many tasks it waits on, and count neither as waiting nor as your turn.

#### Scenario: Idle session
- **GIVEN** a session that finished its turn 20 minutes ago
- **WHEN** the inbox shows it
- **THEN** its row says "your turn" with 20m, distinct from "waiting" rows

#### Scenario: Claude waits on background tasks
- **GIVEN** a session whose turn ended while 2 background tasks it started still run
- **WHEN** the inbox shows it
- **THEN** its row is under "Agents at work" and says "bg tasks" and "waits on 2 background
  tasks", and the header does not count it as your turn

### Requirement: Count in every tmux window
The tmux status bar SHALL show in every window how many sessions are waiting and how many are
idle (your turn), as two separate counts, and how many of those are P1, refreshed at least every
5 seconds.

#### Scenario: Waiting and idle sessions
- **GIVEN** one session waiting and two idle, one of the three P1
- **WHEN** the user looks at any tmux window
- **THEN** the status bar shows 1 waiting, 2 your turn, and that 1 is P1

#### Scenario: Only busy sessions
- **WHEN** every session is busy
- **THEN** the status bar shows no count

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

### Requirement: Live updates
The open inbox SHALL update rows as states change, without the user doing anything, and keep
the selection on the same session.

#### Scenario: State changes while open
- **WHEN** a session in the open inbox changes from busy to waiting
- **THEN** its row moves to its new place and the cursor stays on the session it was on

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

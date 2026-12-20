# session-priority Specification

## Purpose
Lets the user say which sessions matter most, so the inbox puts their questions first, without
changing anything in the session itself.

## Requirements

### Requirement: Set priority with a key
In the inbox, keys `1` to `9` SHALL set the selected session's priority to P1 to P9; P1 matters
most.

#### Scenario: Raise a session
- **WHEN** the user selects a P2 session and presses `1`
- **THEN** the session shows as P1 and the list is re-ordered at once

#### Scenario: Lower than P3
- **WHEN** the user selects a session and presses `7`
- **THEN** the session shows as P7 and comes after the P1 to P6 sessions in the same state

### Requirement: Default priority
A session without a priority set by the user SHALL be P2.

#### Scenario: New session
- **WHEN** a new session appears
- **THEN** the inbox shows it as P2

### Requirement: Priority is kept
A priority SHALL be kept per session ID across restarts of the inbox, of tmux and of the Mac,
and SHALL also apply when the session is resumed in a new container. When another cc-cockpit
process (the inbox and `cockpit web` both write it) changed the stored priorities, a read or a
write SHALL see that change, and a write SHALL never overwrite it with an older state.

#### Scenario: Inbox restarted
- **GIVEN** a session set to P1
- **WHEN** the inbox is closed and opened again
- **THEN** the session is still P1

#### Scenario: Session resumed
- **GIVEN** a session set to P1 that ended
- **WHEN** it is resumed with the same session ID in a new container
- **THEN** it is P1

#### Scenario: Two processes
- **GIVEN** the inbox and the web page both running, and session A set to P1 in the inbox
- **WHEN** the user sets session B to P3 on the page
- **THEN** A is still P1 and B is P3, in both

### Requirement: Priority stays on the host
Priorities MUST be stored only in cc-cockpit's own state on the host, not in the shared volume or
the session.

#### Scenario: Where it is stored
- **WHEN** the user sets a priority
- **THEN** only cc-cockpit's state file on the host changes

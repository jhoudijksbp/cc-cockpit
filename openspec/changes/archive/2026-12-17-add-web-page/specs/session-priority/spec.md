# Spec Delta

## MODIFIED Requirements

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

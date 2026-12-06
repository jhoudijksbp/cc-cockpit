# Spec Delta

## MODIFIED Requirements

### Requirement: Read-only towards sessions
The feed MUST NOT write to the shared volume, to the containers of the sessions, or to the
sessions' processes. From a session's transcript it SHALL take only the fields named in the
session-stats spec, and MUST NOT keep, log or serve message content.

#### Scenario: Volume mounted read-only
- **WHEN** the feed runs
- **THEN** it has the shared volume mounted read-only and does not exec into session containers

#### Scenario: Transcript content stays out
- **GIVEN** a transcript with user and assistant messages
- **WHEN** the feed serves the session
- **THEN** the response holds no message text, only the session-stats fields

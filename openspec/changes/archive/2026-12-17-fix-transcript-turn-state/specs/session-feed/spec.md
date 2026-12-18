# Spec Delta

## ADDED Requirements

### Requirement: Turn state from the transcript
The feed SHALL take where a session is in its turn from its transcript: an answer that ends with
`end_turn` ends the turn, so the session is idle even when Claude Code wrote no `turn_duration`.
An open question to the user is not in the transcript: Claude Code writes it only once it is
answered. The summary a `/compact` writes SHALL NOT start a turn.
A state file that says `busy` SHALL give way to the transcript when the transcript's turn
changed after the file's last update. A state file that says `waiting` or `idle` SHALL always
win: neither a permission prompt nor an open question is in the transcript.

#### Scenario: A turn ends without turn_duration
- **GIVEN** a session whose last answer has `stop_reason` `end_turn` and no `turn_duration` after it
- **WHEN** the feed reports the sessions
- **THEN** it reports that session as idle, since the time of that answer

#### Scenario: A stale busy file
- **GIVEN** a state file that says `busy`, last updated before the transcript's last answer ended the turn
- **WHEN** the feed reports the sessions
- **THEN** it reports the session as idle

#### Scenario: A waiting file with an older time
- **GIVEN** a state file that says `waiting` for a permission, older than the transcript's last
  record, and a transcript that shows a busy turn
- **WHEN** the feed reports the sessions
- **THEN** it reports the session as waiting with that permission, since the file's time

#### Scenario: A compact
- **GIVEN** an idle session whose transcript ends with the summary of a `/compact`
- **WHEN** the feed reports the sessions
- **THEN** the session is still idle

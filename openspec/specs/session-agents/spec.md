# session-agents Specification

## Purpose

Shows which subagents and teammates a Claude Code session has at work, so a busy session can be
told from several, without changing anything in the sessions or the shared volume.

## Requirements

### Requirement: Subagents of a session
The feed SHALL report, per live session, its subagents that are not finished and those finished
in the last ten minutes, with their type, description, status (`running` or `done`) and the time
of their last record. A subagent that never finished and has been silent for 24 hours SHALL be
left out.

#### Scenario: A running subagent
- **GIVEN** a session with a subagent whose meta file says `finished: false` and whose transcript
  has a record from a minute ago
- **WHEN** the feed reports the session
- **THEN** the session carries that subagent as `running`

#### Scenario: An old finished subagent
- **GIVEN** a subagent finished an hour ago
- **WHEN** the feed reports the session
- **THEN** it is not listed

### Requirement: Teammates of a session
The feed SHALL report, per live session that leads an agent team, the team's members other than
the lead, with their name, model and status (`active` or `idle`) and the time of their last
record, taken from the teammate's own transcript or else from when it joined.

#### Scenario: A session leads a team
- **GIVEN** a team whose `leadSessionId` is the session's ID, with one active teammate
- **WHEN** the feed reports the session
- **THEN** the session carries that teammate as `active`

#### Scenario: No teams folder
- **WHEN** the feed runs without a teams folder
- **THEN** sessions carry their subagents and no teammates

### Requirement: A team after a continued session
When no team names the session, the feed SHALL attach a team found by working directory only if
the session has a known process start, it is the only live session in that directory, exactly one
team has a member there, no other live session leads that team, the team's config changed in the
last 24 hours, and that config changed, or a member joined, at or after the process start.
Otherwise it SHALL attach no team.

#### Scenario: A continued session that started before its team
- **GIVEN** a session continued with `--continue` whose process started before the team was
  made, and a team in its folder that still names the earlier session ID
- **WHEN** the feed reports the session
- **THEN** it carries that team's teammates

#### Scenario: A team of an earlier session
- **GIVEN** a team in the same folder whose config and members are older than the session's process
- **WHEN** the feed reports the session
- **THEN** it carries no teammates

#### Scenario: Process start unknown
- **GIVEN** a session without a known process start and a team that only the folder links to it
- **WHEN** the feed reports the session
- **THEN** it carries no teammates

### Requirement: Agent files are read, not their content
The feed MUST NOT keep, log or serve message content of an agent's transcript; of it, it SHALL
read only timestamps and the agent and team names.

#### Scenario: Message text stays out
- **GIVEN** agent transcripts with message text
- **WHEN** the feed serves the sessions
- **THEN** the response holds no message text

# agent-states Specification

## Purpose

TBD - created by archiving change add-agent-states. Update Purpose after archive.

## Requirements

### Requirement: Honest agent status
The feed SHALL report each agent's status as `unknown`, `running` or `done` for a subagent and
`unknown`, `busy` or `idle` for a teammate. An agent seen joining (a subagent's meta file, a
teammate in the team config) with no transcript entry since SHALL be `unknown`, never `idle` by
default. Each agent SHALL carry `lastActivity`, the time of its last transcript entry (absent when
there is none), and `since`, the time its status last changed.

#### Scenario: A teammate hung on its first request
- **GIVEN** a teammate that joined and wrote no transcript entry
- **WHEN** the feed reports its session
- **THEN** the teammate is `unknown`, without `lastActivity`, since the time it joined

#### Scenario: A working teammate
- **GIVEN** a teammate marked active that wrote an entry a minute ago
- **WHEN** the feed reports its session
- **THEN** it is `busy` with that `lastActivity`

#### Scenario: A teammate whose turn ended
- **GIVEN** a teammate marked inactive with transcript entries
- **WHEN** the feed reports its session
- **THEN** it is `idle`

#### Scenario: A teammate of the tmux backend
- **GIVEN** a teammate with `backendType: "tmux"` that writes its transcript in the lead's project folder
- **WHEN** the feed reports its session
- **THEN** its `lastActivity` comes from that transcript, as for an in-process teammate

### Requirement: Stuck agents
An agent that works (`running`, `busy` or `unknown`) but has been silent for more than 5 minutes
SHALL be reported with `stuck: true`, silence counted from `lastActivity`, or from `since` when
it is `unknown`. A `running` agent without `lastActivity` SHALL never be stuck.

#### Scenario: Never heard from
- **GIVEN** a teammate that joined 11 minutes ago and wrote nothing
- **THEN** it is `unknown` and stuck

#### Scenario: Silent mid-turn
- **GIVEN** a busy teammate whose last entry is 6 minutes old
- **THEN** it is stuck

### Requirement: Stuck is shown in red
The page and the inbox SHALL show `stuck?` in red for a session with a stuck agent; the page also
on the agent's line. It is a question: a long tool call is silent too.

#### Scenario: The page
- **GIVEN** a session with a stuck teammate
- **WHEN** the page shows it
- **THEN** the teammate's line says `stuck?` in red

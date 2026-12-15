# Spec Delta

## ADDED Requirements

### Requirement: Sessions from claude-docker's registry
The feed SHALL also read the state files claude-docker publishes per container in
`sessions.d/<container>/` of the shared volume, and SHALL skip a container directory whose
heartbeat is missing or more than 10 seconds old. Any session can write a heartbeat, so one whose
`ts` is not a plain integer, or lies more than 5 seconds in the future, SHALL count as missing.
The feed SHALL read only regular files there and SHALL NOT block on any other kind. It SHALL read
only directories named as the engine names a container by default (the first 12 hex characters of
its ID), and SHALL match such a directory only to the container with exactly that ID prefix. A state file from the registry SHALL be matched
only to the Claude processes of its own container, and the processes of a container that publishes
to the registry SHALL NOT be matched to a state file in `sessions/`. A missing `sessions/` SHALL
NOT be an error when the registry exists.

#### Scenario: Two containers, same PID, with the registry
- **GIVEN** two containers whose Claude processes have the same PID inside their containers, each
  publishing its own state file to the registry
- **WHEN** the feed reports the sessions
- **THEN** both sessions are in the report, each with its own container and the state of its own file

#### Scenario: An old file in the sessions directory
- **GIVEN** a state file left in `sessions/` from before the registry, with the PID of a Claude
  process in a container that publishes to the registry
- **WHEN** the feed reports the sessions
- **THEN** that file is not taken for the process's state file, and its session is not reported

#### Scenario: A container is gone
- **GIVEN** a registry directory whose heartbeat is more than 10 seconds old
- **WHEN** the feed reports the sessions
- **THEN** none of its state files are read

#### Scenario: A forged heartbeat
- **GIVEN** a registry directory whose heartbeat `ts` lies an hour in the future, or is not an integer
- **WHEN** the feed reports the sessions
- **THEN** none of its state files are read

#### Scenario: A planted directory
- **GIVEN** a registry directory `a` with a fresh heartbeat and a copy of another container's state
  file with a forged state, where that container's ID starts with `a`
- **WHEN** the feed reports the sessions
- **THEN** that directory is not read, and the other container's session keeps its own state

#### Scenario: A FIFO in the registry
- **GIVEN** a FIFO in place of a heartbeat or a state file
- **WHEN** the feed reports the sessions
- **THEN** it skips that file and reports the others, without waiting on it

#### Scenario: claude-docker without a registry
- **GIVEN** no `sessions.d/` in the volume
- **WHEN** the feed reports the sessions
- **THEN** it reads `sessions/` as before

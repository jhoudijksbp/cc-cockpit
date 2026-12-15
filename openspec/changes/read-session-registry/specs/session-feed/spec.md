# Spec Delta

## ADDED Requirements

### Requirement: Sessions from claude-docker's registry
The feed SHALL also read the state files claude-docker publishes per container in
`sessions.d/<container>/` of the shared volume, and SHALL skip a container directory whose
heartbeat is missing or more than 10 seconds old. A state file from the registry SHALL be matched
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

#### Scenario: claude-docker without a registry
- **GIVEN** no `sessions.d/` in the volume
- **WHEN** the feed reports the sessions
- **THEN** it reads `sessions/` as before

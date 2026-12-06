# Spec Delta

## Purpose

Tells the cockpit which Claude Code sessions run in claude-docker containers right now and what
state each one is in, without changing anything in those sessions or their shared volume.

## ADDED Requirements

### Requirement: Live sessions with their state
The feed SHALL report every live Claude Code session in the shared volume with its session ID,
name, working directory, state (`waiting`, `idle` or `busy`), what it waits for when it waits,
and the time its state last changed.

#### Scenario: A session asks for input
- **WHEN** a session's state in the volume changes to `waiting` with "input needed"
- **THEN** the feed reports that session as waiting, with "input needed" and the time of the change

#### Scenario: A session works
- **WHEN** a session's state is `busy`
- **THEN** the feed reports it as busy

### Requirement: Ended sessions are left out
The feed SHALL leave out a session whose process no longer runs, even when its state file is
still in the volume.

#### Scenario: A container was killed
- **GIVEN** a state file of a session whose container no longer runs
- **WHEN** the feed reports the sessions
- **THEN** that session is not in the report

#### Scenario: Liveness cannot be determined
- **WHEN** the feed cannot tell whether processes run (for example it lacks access)
- **THEN** it reports every session marked as "liveness unknown" instead of hiding any

### Requirement: Session linked to its container
The feed SHALL report, for each live session, the ID of the container it runs in.

#### Scenario: Two sessions of the same repository
- **GIVEN** two containers both started on the same workspace
- **WHEN** the feed reports the sessions
- **THEN** each session carries the ID of its own container

### Requirement: Read-only towards sessions
The feed MUST NOT write to the shared volume, to the containers of the sessions, or to the
sessions' processes.

#### Scenario: Volume mounted read-only
- **WHEN** the feed runs
- **THEN** it has the shared volume mounted read-only and does not exec into session containers

### Requirement: Changes reach the inbox quickly
The feed SHALL deliver a change of state to its reader within 2 seconds.

#### Scenario: State changes
- **WHEN** a session's state changes in the volume
- **THEN** the reader receives the new state within 2 seconds

# session-feed Specification

## Purpose
Tells the cockpit which Claude Code sessions run in claude-docker containers right now and what
state each one is in, without changing anything in those sessions or their shared volume.

## Requirements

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

### Requirement: Claude waits on background tasks
The feed SHALL report an idle session as `background`, with the number of tasks, while background
tasks that Claude started in that session's process still run (shell commands run in the
background, agents launched async), or while one of its agents works (`running`, `busy` or
`unknown`): Claude goes on by itself when they finish, so it is not the user's turn. A task runs
from the tool result that launched it until its notification reaches Claude (delivered, or taken
from the queue mid-turn) or Claude stops it. The feed takes from the transcript only the task IDs
and their start times. A session with a stuck agent SHALL stay idle, so it needs the user.

#### Scenario: Turn ends while a task runs
- **GIVEN** a session whose state file says `idle`, with a background shell command started after
  its process started and no notification of it in the transcript
- **WHEN** the feed reports the sessions
- **THEN** it reports that session as `background` with 1 task

#### Scenario: The task finishes
- **WHEN** the task's notification reaches Claude
- **THEN** the session is no longer `background`: busy while Claude works on the result, then idle

#### Scenario: Tasks of an earlier process
- **GIVEN** a resumed session whose transcript holds a background task started before its process
  started, without a notification
- **WHEN** the feed reports the sessions
- **THEN** that task does not count and the session is reported as idle

#### Scenario: Turn ends while agents work
- **GIVEN** an idle session with a busy teammate that wrote an entry a minute ago
- **WHEN** the feed reports the sessions
- **THEN** it reports that session as `background`

#### Scenario: A stuck agent
- **GIVEN** an idle session with one working teammate and one stuck one
- **WHEN** the feed reports the sessions
- **THEN** the session stays `idle` and is in Needs you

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

#### Scenario: Two sessions share a state file
- **GIVEN** two containers started from the same preset, whose Claude processes have the same PID
  inside their containers, so that Claude Code keeps one state file for both (holding the first
  session's ID and the state the last one wrote)
- **WHEN** the feed reports the sessions
- **THEN** both sessions are in the report, each with its own container, and each with the state
  its transcript shows (busy or your turn). An open question shows as busy: Claude Code writes it
  to the transcript only once it is answered, so only the state file can show it waiting

#### Scenario: A session in a shared state file ran /clear
- **GIVEN** two sessions sharing a state file, where one ran /clear: its process now runs a new
  session, keeps the first session's folder open, and its /clear put the new session's ID in the
  file under the other process's start time
- **WHEN** the feed reports the sessions
- **THEN** that process is reported as the new session, with the state of the new transcript,
  the other process as its own session, and the session from before /clear not at all

#### Scenario: Which session a process runs cannot be told
- **GIVEN** a Claude process left out of a shared state file that holds no open file naming its session
- **WHEN** the feed reports the sessions
- **THEN** it reports a session with state "unknown" for that process, instead of hiding it

### Requirement: Read-only towards sessions
The feed MUST NOT write to the shared volume, to the containers of the sessions, or to the
sessions' processes; of a process it reads only /proc entries, among them the links of its open
files. From a session's transcript it SHALL take only the fields named in the session-stats spec
and, for a shared state file, where the session is in its turn and its working directory, and the
IDs and start times of background tasks, and MUST
NOT keep, log or serve message content.

#### Scenario: Volume mounted read-only
- **WHEN** the feed runs
- **THEN** it has the shared volume mounted read-only and does not exec into session containers

#### Scenario: Transcript content stays out
- **GIVEN** a transcript with user and assistant messages
- **WHEN** the feed serves the session
- **THEN** the response holds no message text, only the session-stats fields

### Requirement: Changes reach the inbox quickly
The feed SHALL deliver a change of state to its reader within 2 seconds.

#### Scenario: State changes
- **WHEN** a session's state changes in the volume
- **THEN** the reader receives the new state within 2 seconds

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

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
background, agents launched async): Claude goes on by itself when they finish, so it is not the
user's turn. A task runs from the tool result that launched it until its notification reaches
Claude (delivered, or taken from the queue mid-turn) or Claude stops it. The feed takes from the
transcript only the task IDs and their start times.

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

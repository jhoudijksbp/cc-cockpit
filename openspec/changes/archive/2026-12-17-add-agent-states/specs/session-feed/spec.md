# Spec Delta

## MODIFIED Requirements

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

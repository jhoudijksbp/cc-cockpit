# Tasks

## 1. Feed
- [x] 1.1 Check where tmux-backend teammates write a transcript (the lead's project folder, with `agentName` and `teamName`).
- [x] 1.2 `session.Agent`: `lastActivity`, `stuck`; `session.Working`, `StuckAfter`.
- [x] 1.3 Statuses `unknown | running | done` and `unknown | busy | idle`; `since` is the last status change.
- [x] 1.4 Session state: idle with working agents is `background`; a stuck agent keeps it idle.
- [x] 1.5 Tests: hung teammate, working and finished teammate, tmux-backend teammate, subagent, stuck thresholds, session states.

## 2. Display
- [x] 2.1 Page: working count, `stuck?` in red on the agent line and the row.
- [x] 2.2 Inbox: `stuck?` in red on the row.
- [x] 2.3 README.

## 3. On the Mac
- [x] 3.1 A session with a team: an idle lead whose teammates work is under "Agents at work", not Needs you.
- [x] 3.2 A teammate that never starts: after 5 minutes `stuck?` in red, and the session in Needs you.

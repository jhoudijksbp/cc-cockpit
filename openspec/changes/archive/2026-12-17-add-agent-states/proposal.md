# Proposal

## Why

The feed reports a teammate that joined but never did anything as `idle`, so a teammate hung on
its first request looks finished, and a session whose turn ended while its agents still work
lands in Needs you although Claude goes on by itself. The web page helper in ai-wingman fixed this
in its own `/state` (agent states, "stuck?"); the rules belong in the feed, so the inbox, the
status bar, P1 alerts and both pages agree.

## What Changes

- Per agent, the feed adds `lastActivity` (its last transcript entry, absent when none) and
  `stuck`, and `since` becomes the time of the last status change.
- Statuses: subagent `unknown | running | done`, teammate `unknown | busy | idle`. `unknown`:
  joined, nothing written since; never `idle` by default. Teammates were `active | idle`; `busy`
  replaces `active` (readers treat both as working).
- An idle session whose agents still work is `background`; a stuck agent (working, silent for
  more than 5 minutes) keeps it idle, so it is in Needs you.
- The page and the inbox show `stuck?` in red.
- Teammates of the tmux backend: checked, they write their transcript in the lead's project
  folder with `agentName` and `teamName`, as in-process ones do, so the same signal is used.

## Capabilities

### New Capabilities

- `agent-states`: what an agent's status, activity and stuck flag mean, and how they are shown.

### Modified Capabilities

- `session-feed`: "Claude waits on background tasks" also counts working agents.

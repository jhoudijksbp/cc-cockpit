# Proposal

## Why

The inbox says who needs the user, but not what a session is about or how heavy it is: the name
(`webshop-c7`) does not say what the session works on, and nothing shows a session
whose context is nearly full or that has cost a lot. And a P1 session that waits is only noticed
when the user looks at tmux.

## What Changes

- The feed also reads each live session's transcript, for numbers and labels only: the model,
  effort, git branch, Claude's short title of the session, the context in use, and the tokens per
  model. It never serves or keeps message content. **This widens what the feed reads**: so far
  only the state files.
- The inbox shows per session, on a second line, the title, branch, model, effort and context,
  and an estimated cost at list prices; the header shows the total of the live sessions.
- **P1 alerts**: a macOS notification when a P1 session starts waiting or is the user's turn;
  clicking it brings Ghostty to the front at that session.

Out of scope: lines added or removed and total duration (Claude Code writes them only when a
session ends), costs of ended sessions, alerts for P2 and P3.

## Capabilities

### New Capabilities

- `session-stats`: model, effort, branch, title, context and usage of each live session, and
  how the inbox shows them, with the cost estimate.
- `p1-alerts`: notifications for P1 sessions that need the user.

### Modified Capabilities

- `session-feed`: the read-only requirement now covers the transcripts too, and says what may
  be read from them.

## Impact

- Feed: reads `/h/projects/*/<session>.jsonl` (read-only, incrementally).
- `cockpit`: two-line rows, a price table (overridable in `~/.config/cc-cockpit/prices`), an
  alert step in `cockpit status`, state in `~/.local/state/cc-cockpit/`.
- `install.sh`: suggests `brew install terminal-notifier` (optional).

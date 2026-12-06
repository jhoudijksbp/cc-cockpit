# Proposal

## Why

The user drives four or more Claude Code sessions at once, each in its own claude-docker
container in a Ghostty split. Finding which session waits for an answer means checking every
split; that switching costs time and attention, and sessions are forgotten. Claude Code already
records each session's state (`busy`, `waiting`, `idle`) in the shared volume, so one list of
"where am I needed", sorted by what matters most, is within reach.

## What Changes

- A **feed** that reads the state of every live Claude Code session from the shared volume,
  read-only, and drops sessions whose container is gone.
- An **inbox** in tmux: a count in the status bar of every window, and a popup (and window 0)
  listing every session, those waiting on the user first, then by priority, then by wait time.
- **Priority** per session (P1, P2, P3), set with a key in the inbox and kept across restarts.
- **Jump**: Enter in the inbox switches to the tmux window that runs that session.
- **Installation**: `install.sh` and `uninstall.sh` plus a README, for a Mac with Ghostty,
  tmux, Docker and claude-docker.

Out of scope for this change (later changes): hooks that add context per session ("wants to run
`git push`"), macOS notifications, the `cc` launcher with presets, a director session that
messages the other sessions, and any change to claude-docker.

## Capabilities

### New Capabilities

- `session-feed`: which Claude Code sessions are live and what state each is in, read from the
  shared volume without changing it.
- `inbox`: the list of sessions in tmux (status bar count, popup, window), its order, and
  jumping to a session's window.
- `session-priority`: a priority per session, set by the user and kept across restarts.
- `installation`: installing and removing cc-cockpit on the Mac, safely and repeatably.

### Modified Capabilities

None.

## Impact

- New Go module (inbox and feed in one binary; Bubble Tea for the interface), shell scripts for
  install and uninstall.
- Host: a tmux configuration snippet sourced from `~/.tmux.conf`, a binary in `~/.local/bin`,
  state in `~/.config/cc-cockpit` and `~/.local/state/cc-cockpit`.
- Docker: one small read-only container (the feed) next to the claude-docker containers.
- claude-docker and the Claude sessions themselves are not changed.

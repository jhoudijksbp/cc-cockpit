# Proposal

## Why

Sessions showed the wrong state. Claude Code writes `turn_duration` for only some turns, so a
session whose turn had ended stayed busy; a state file that stopped being written kept saying
`busy` for a week; and a `/compact` summary looked like a new prompt. Separately, the name a user
gives a session with `/name` is not in the state file, so the cockpit could not show it.

## What Changes

- An answer with `stop_reason` `end_turn` ends the turn, also without `turn_duration`.
- A state file that says `busy` loses to a transcript whose turn ended or waits on a question
  later than the file's last update. A `waiting` or `idle` file always wins.
- The summary a `/compact` writes starts no turn.
- The feed also serves `customTitle`, the name from `/name`, next to Claude's own title.

Out of scope: showing `customTitle` in the inbox, and agents per session (a separate change).

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `session-feed`: the turn state is also taken from the transcript, with the rules above.
- `session-stats`: the stats include the title the user gave with `/name`.

## Impact

- `internal/transcript` reads two more record types (`custom-title`, `stop_reason`) and skips the
  compact summary; `internal/feed` applies the transcript's turn to a stale busy file.
- Still no message text is kept or served.

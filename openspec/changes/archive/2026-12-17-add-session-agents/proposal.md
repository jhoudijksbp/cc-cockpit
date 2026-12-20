# Proposal

## Why

A session that has handed work to subagents or to a team of teammates looks the same as one that
works alone, so the user cannot tell whether "busy" means one agent or five, or whether a
finished-looking session still has agents running. Claude Code keeps small files for both next to
the transcripts, in the shared volume the feed already reads.

## What Changes

- The feed serves, per session, its **agents**: subagents (from the session's `subagents/`
  folder, running or finished in the last ten minutes) and teammates (from the team the session
  leads).
- A new `--teams` flag on `cockpit feed` (default `/h/teams`, empty = no teammates).
- For a session continued with `--continue`, a team may still name the earlier session ID; a
  careful fallback by working directory finds it (see design.md).

Out of scope: showing agents in the inbox, alerts about agents, and anything about the content of
an agent's work: only names, types, descriptions, status and times are read.

## Capabilities

### New Capabilities

- `session-agents`: the subagents and teammates of each live session.

### Modified Capabilities

None.

## Impact

- New `internal/agents`; `Session.Agents` in the feed's JSON (omitted when empty); the transcript
  reader exposes the path of a session's transcript.
- Reads two more places in the read-only volume: `projects/<folder>/<session>/subagents/` and
  `teams/*/config.json`. No message text is kept or served.
- `install.sh` does not change: it mounts the whole volume at `/h` read-only, so `/h/teams` is
  already there.

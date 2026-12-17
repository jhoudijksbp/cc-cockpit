# Design

## Context

Observed with Claude Code on 2026-12-08:

- A subagent has `<session>/subagents/agent-<id>.meta.json` (`agentType`, `description`,
  `finished`) and an `agent-<id>.jsonl` transcript next to it.
- A team has `teams/<name>/config.json` with `leadSessionId` and `members` (`name`, `agentId`,
  `model`, `isActive`, `cwd`, `joinedAt` in ms). A teammate writes its own transcript in the
  lead's project folder, with `agentName` and `teamName` on its records.
- After `--continue` the session has a new ID, while the team's `leadSessionId` can still be the
  earlier one.

## Decisions

### A1. Files are cached by modification time
Everything is read once and again only when mtime or size changes, so a pass over unchanged
files costs a stat each. Meta files untouched for 24 hours are skipped without being opened.

### A2. Team by `leadSessionId`, else a fallback by working directory
`leadSessionId` equal to the session's ID is exact and always used. The fallback exists because
a continued session would otherwise lose its team. A wrong team shows someone else's teammates,
so the fallback only attaches a team when all of this holds:

- the session has a working directory and is the only live session in it (otherwise two sessions
  would claim one team);
- exactly one team has a member in that directory (two candidates: attach neither);
- no other live session leads the team (then it is theirs);
- the team's config changed in the last 24 hours;
- **the team is not older than the session's process**: the config's mtime, or a member's
  `joinedAt`, is at or after the process start (`Session.Started`). Without a known start there
  is no fallback.

The last rule is the one that keeps an earlier session's team out. A team made in the same
folder by a session that has ended has a config and members older than the new process, so it
fails; a continued session that started before the team was made passes, because the team's
config is newer than its process.

Alternatives: match on the teammates' transcripts in the project folder (reads far more, and a
teammate only writes after it is spawned), or no fallback (a continued session never shows
teammates). Cost of the chosen rule: a continued session whose team never changes after the
process started and whose members joined before it gets no teammates; no agents is the safer
miss than the wrong ones.

### A3. Teammate times from its own transcript
A teammate's `since` is the last timestamp in its transcript, found by the `agentName` and
`teamName` on its first records and by a file mtime after `joinedAt`. A transcript without those
yet is read again when it changes; a search of a folder runs at most every ten seconds.

### A4. Time is injected
All age checks use the `now` the feed passes in, never the clock, so tests are deterministic.

## Risks / Trade-offs

- The file formats are internal to Claude Code and undocumented; a change there shows as no
  agents, not as an error.

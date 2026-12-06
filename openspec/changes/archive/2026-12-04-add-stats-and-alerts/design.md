# Design

## Context

See proposal.md for why. Observed on 2026-12-04 (Claude Code 2.1.330), in
`/root/.claude/projects/<cwd>/<sessionId>.jsonl`, one JSON record per line:

- `assistant` records: `message.id`, `message.model`, `message.usage` (`input_tokens`,
  `output_tokens`, `cache_read_input_tokens`, `cache_creation_input_tokens`, and
  `cache_creation.ephemeral_5m_input_tokens` / `ephemeral_1h_input_tokens`), plus `effort`,
  `gitBranch`, `timestamp`. One answer can appear in several records with the same `message.id`.
- `ai-title` records: `aiTitle`, Claude's own short title of the session.
- `cost-state` records hold Claude's own `totalCostUSD`, but only at a session's end or resume:
  5 records in a session of 2,461 lines, the last one 1,300 lines old. Not live.
- Transcripts grow to megabytes (8.9 MB for one day's session).

## Goals / Non-Goals

**Goals:**
- Stats within the feed's 2-second update, without re-reading megabytes every second.
- The feed keeps reading facts only; the estimate (prices) lives on the Mac.

**Non-Goals:**
- Exact billing: on a subscription nothing is billed per token; the cost is a weight indicator.

## Decisions

### S1. Find the transcript by session ID
`/h/projects/*/<sessionId>.jsonl`. The directory is named after the folder the session started
in, which can differ from its current `cwd` (worktrees), so the feed globs on the ID and keeps
the path it found.

### S2. Read incrementally, keep only the fields
Per transcript the feed keeps its size and the totals so far, and on each refresh reads only the
bytes added since (whole lines). A file that got shorter or was replaced is read again from the
start. Each line is decoded into a struct with only the stats fields; message text is never
decoded into a field, so it cannot leak into the response or logs.
Alternatives: re-read the whole file each second (MBs per session per second); Claude's
`cost-state` (not live, see Context).

### S3. Answers once, with their last record
Usage is kept per `message.id`, replaced by later records of the same ID, and summed per model.
The context is input + cache read + cache write of the last answer in the file.

### S4. Cost on the Mac, from a price table
The feed serves tokens per model; `cockpit` multiplies them by a price table: built-in list
prices (claude-api skill, 2026-11-03: Opus 5.5 $4 / $20 per MTok, cache read $0.20; Sonnet 5.5
$2 / $10, cache read $0.10; Haiku 5.5 $0.10 / $0.50, cache read $0.01; Fable 5.2 $8 / $40,
cache read $0.20), cache writes at 1.25x input (5 minutes) and 2x input (1 hour). A file
`~/.config/cc-cockpit/prices` (`model input output cache_read`, per million tokens) overrides
or adds models. Shown as `≈$8.93`.
Alternative: prices in the feed (a container; harder for the user to change).

### S5. Alerts from `cockpit status`
`cockpit status` already runs every 5 seconds while tmux runs. After printing the line it
compares the P1 sessions that need the user with `~/.local/state/cc-cockpit/alerted.json`
(session ID -> the state change time it alerted for) and notifies for new ones. A session that
is busy again is dropped from the file, so its next wait alerts again. With no file yet, the
current sessions are written without alerting (spec: no alerts for the past). Several tmux
clients run `status` at once, so the file is updated under a lock file (`O_EXCL`), and a
client that does not get the lock skips its alert step.
Alternative: a launchd agent (one more thing to install and keep running).

### S6. Delivery
`terminal-notifier` when found (PATH, `/opt/homebrew/bin`, `/usr/local/bin`; tmux's PATH can be
short): `-title "cc-cockpit · P1" -subtitle <title> -message "<state>: <repo>" -group
cc-cockpit-<id> -activate com.mitchellh.ghostty -execute "<bin> jump <id>"`. Otherwise
`osascript -e 'display notification ...'`, without a click action. `cockpit jump` runs outside a
tmux client then, so when `switch-client` fails for want of a current client, it switches the
most recently active client (`list-clients`).

## Risks / Trade-offs

- [The feed now opens files that hold conversations] → only the stats fields are decoded (S2);
  a test checks that a response holds no message text; the volume stays read-only.
- [Transcript format changes] → unknown records and fields are skipped; missing stats show as
  empty, the session is still listed.
- [Prices change] → the table carries its date; `~/.config/cc-cockpit/prices` overrides.
- [A notification while the user is already in that session] → accepted for now.

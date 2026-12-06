# Tasks

## 1. Stats in the feed (session-stats, session-feed)

- [x] 1.1 Transcript reader (S1-S3): find by session ID, read incrementally, decode only the
  stats fields, count answers once, context of the last answer. Verify: tests on a fixture with
  repeated message IDs, an `ai-title`, two models, growth between reads, a replaced file, and a
  check that no message text ends up in the result.
- [x] 1.2 The feed serves the stats per session. Verify: feed test that a session's JSON holds
  the stats and no message text; a session without a transcript is served without stats.

## 2. Stats in the inbox (session-stats)

- [x] 2.1 Price table with built-in prices and `~/.config/cc-cockpit/prices` (S4). Verify: tests
  for a known model (1M cache read of `claude-opus-5-5` = $0.20), 5m/1h cache writes, an
  override, an unknown model.
- [x] 2.2 Second line per row and the header total (`≈`, incomplete when a model is unknown).
  Verify: model test for the spec scenario "Row with stats"; short model names
  (`claude-opus-5-5` -> `opus-5.5`); context as `463k`.
- [x] 2.3 README: what the stats mean, that the cost is an estimate. Verify: the prices example
  parses.

## 3. P1 alerts (p1-alerts)

- [x] 3.1 Alert decision and state file with lock (S5). Verify: tests for: first run without
  alerts, idle P1 alerts once, still idle no repeat, busy then idle alerts again, P2 never, lock
  held by another client skips.
- [x] 3.2 Delivery (S6): terminal-notifier with click action, osascript fallback; `cockpit jump`
  outside a tmux client. Verify: tests of the exact commands for both, and of the client
  fallback for `switch-client`.
- [x] 3.3 `install.sh` mentions `brew install terminal-notifier` when it is missing; README.
  Verify: install test sees the hint.

## 4. On the Mac

- [x] 4.1 (Mac) `brew install terminal-notifier`, merge, `./install.sh`; check the second line
  and the header total for a few sessions. Verify: model, context and branch match the session.
- [x] 4.2 (Mac) Set a session to P1, give it a task, switch to another window: a notification
  when it is done; click it. Verify: the p1-alerts scenarios, checked off.

## Workflow follow-up

- Archive the change after 4.2.

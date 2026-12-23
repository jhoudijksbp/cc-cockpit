# Proposal

## Why

Claude's prompt cache lasts an hour. The first prompt after that loads the whole context again, at
40 times the price of a cache read on Opus, and `/compact` does so too. The cockpit knows the
context size, the state and the price of every session, but doesn't say when this is about to happen.

## What Changes

- The web page marks a session with 100k tokens of context or more that waits for the user:
  `cold in 12m` in the last 20 minutes of its cache, then `cold ≈$2.84`.
- Built-in prices for Opus 5.6 and Sonnet 5.6, which showed no cost.

Not changed: the tmux inbox, the status bar and the alerts.

## Capabilities

### Modified Capabilities

- `web-page`: the mark on a session row.

## Impact

`internal/cost`, `internal/web` (state, page script and style), the README.

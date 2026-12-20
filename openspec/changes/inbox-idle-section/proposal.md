# Proposal

## Why

The web page's Inbox view folds sessions that have been "your turn" for a long time into a
collapsed **Idle** section, so **Needs you** holds only what is worth answering now. The tmux inbox
kept every your-turn session under **Needs you**, however old, so the two views of the same
sessions disagreed.

## What Changes

- The tmux inbox shows three sections like the web page: **Needs you** (waiting, and your turn for
  less than the idle setting), **Agents at work** and a folded **Idle** (your turn for longer).
- `i` opens and closes **Idle**; `a` steps the setting through 1h, 4h, 12h, 24h and never. The
  default is 4h, as on the web page. The cursor moves only over the rows shown.
- The header counts idle sessions apart: `1 waiting · 1 your turn · 1 idle · 4 sessions`.
- Both choices are kept in `<state dir>/inbox.json`, as the web page keeps them per browser.

Not changed: the tmux status bar and the alerts still count every your-turn session.

## Capabilities

### Modified Capabilities

- `inbox`: the sections of the list.

## Impact

`internal/inbox` (new `prefs.go`), `cmd/cockpit/main.go`, the README.

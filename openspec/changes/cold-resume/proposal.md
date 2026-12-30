# Proposal

## Why

Claude's prompt cache lasts an hour. Within it, resuming a session costs next to nothing; after it,
the first prompt loads the whole context again, whether the session was closed or left open. The
page marks this on live sessions only, and offers nothing to do about it. An ended session gives no
hint before it is resumed.

The mark is also wrong in two cases: a session resumed without a prompt looks warm, because the
clock starts at its last state change; and after `/compact` the old context size counts until the
next answer.

## What Changes

- The history remembers per session what its cache depends on: context size, model, cache kind and
  the time of the last answer.
- The Resume menus say what a resume costs: warm sessions with the time left, cold ones with their
  price. Large cold ones (100k tokens or more) are dimmed and come last.
- For a large cold session the Resume form has **Start fresh** as its main button, with **Resume
  anyway** next to it. Start fresh opens New session with the same unit, task, folders and flags.
- A live session marked `cold` offers Start fresh too: a click on the mark, or its menu.
- The feed reports when the last answer came, and the context size after a compaction.

Out of scope: blocking or confirming a resume, compacting or keeping a cache warm automatically,
the tmux inbox, the alerts, the cu plugins.

## Capabilities

### Modified Capabilities

- `web-page`: the cold mark, the Resume menus and form.
- `session-stats`: the time of the last answer; the context after a compaction.

## Impact

`internal/transcript`, `internal/history`, `internal/web` (state, sessions, page script and style),
the README. The feed must be updated along with the page; with an older feed the clock starts at the
last state change, as now.

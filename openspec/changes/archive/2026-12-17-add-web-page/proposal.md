# Proposal

## Why

The inbox is keyboard-only and lives in tmux. A user who works with the mouse next to it has
nothing to click: to see which sessions need them, or to go to one, they go through the
keyboard. One tool should serve both ways of working.

## What Changes

- A new subcommand, `cockpit web`, serves a local web page on the Mac. It is a second front-end
  on the same feed, the same priorities and the same names as the inbox; the inbox stays as it
  is.
- The page shows the live sessions grouped by preset, each with priority, state, title, branch,
  time in state and stats, ordered like the inbox.
- With the mouse: click a row to go to the session, click the priority badge to set P1 to P9,
  click the pencil to rename. With the keyboard, like the inbox: `↑` `↓` `k` `j`, `Enter`, `r`,
  `1` to `9`.
- The page can be embedded in another site on the user's machine (for example a MkDocs page on
  `http://127.0.0.1:8000`): it is one script, one stylesheet and a mount element, and the server
  allows the embedding origins the user names with `--origin`.
- Names: Claude Code's automatic names (`billing-api-1d`) never show. A session shows the name
  the user gave, else Claude's own name when it is not automatic, else its default name: the name
  of its preset, else its repo. Clearing a name (inbox or page) gives back that default, and the
  session's tmux window follows. This changes the inbox as well as the page.
- The inbox and `cockpit web` can both write priorities and names. The two stores re-read their
  file when the other process changed it, so neither overwrites the other.

The server listens on `127.0.0.1:47233` only. It checks the `Host` and `Origin` headers, so
another website in the user's browser cannot read or change anything through it.

Out of scope for this change:

- starting a new session (`n`), editing the presets (`e`) and the preview (`p`): their keys stay
  unbound, so a host page keeps them;
- a change to the presets file format, and `env` lines in the page;
- going to a session that does not run in tmux (a plain Ghostty tab);
- context units and tasks;
- starting the server automatically, `install.sh` and launchd changes: the user runs
  `cockpit web` by hand.

## Capabilities

### New Capabilities

- `web-page`: the page, its server, its security checks and its grouping by preset.

### Modified Capabilities

- `session-priority`: a priority set by another process is picked up, and never overwritten.
- `inbox`: the same for names (the "Name a session" requirement).

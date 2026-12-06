# Design

## Context

See proposal.md for why. What exists (archived change `2026-12-04-add-inbox`): `cockpit inbox`
(a Bubble Tea model with an injectable fetch, priorities and jump), `cockpit window` (selects or
creates a tmux window `inbox` running `cockpit inbox --stay`), and the pane lookup of design D4
(`internal/jump`: tmux pane -> `docker run` -> container). `install.sh` binds `prefix i` to a
popup in cc-cockpit's own tmux file.

## Goals / Non-Goals

**Goals:**
- One home window; every other step starts and ends there.
- Reuse the pane lookup for the preview; no new access to sessions or containers.

**Non-Goals:**
- Sending keys to a session (answering from the inbox).
- Managing window layout.

## Decisions

### H1. `prefix i` runs `cockpit window`
`bind-key i run-shell "<bin> window"`. `cockpit window` selects the window named `inbox` in the
current tmux session or creates it. It no longer requires `$TMUX` itself, since `run-shell` may
not set it; the tmux commands reach the default server either way.
Alternative: a pure tmux binding (`select-window -t inbox || new-window ...`): tmux has no `||`
for key bindings, and creating the window needs the binary's path anyway.

### H2. The inbox no longer quits on a jump
With the popup gone, `cockpit inbox` always stays open after Enter; `--stay` is still accepted
and does nothing. `q` still closes the window; `prefix i` brings it back.

### H3. Preview: tmux's own copy of the pane
`p` toggles. While open, every refresh runs `tmux capture-pane -p -J -t <pane> -S -60` for the
selected session and shows its last 12 non-blank lines. The pane comes from `jump.Find`; the
result is cached per container ID, because a container stays in its pane; a failed capture
drops the cache entry. Work runs as a Bubble Tea command, so a slow `docker inspect` never
blocks the keys.
Alternatives: reading Claude Code's transcript files in the volume (would show whole messages,
but means reading conversation content in the feed, which so far reads only state); a second
tmux pane with `tmux pipe-pane` (changes the user's layout).

### H4. Presets: one plain text file
`~/.config/cc-cockpit/presets`, one preset per line: `name  folder  [claude-docker options...]`,
whitespace-separated, `~` expanded, `#` starts a comment. A line with fewer than two fields is
reported with its line number and skipped. Options are passed as separate words; no shell
quoting inside options.
Alternatives: YAML (a dependency for three fields), Go flags in the tmux config (hard to edit).

### H5. Launch: a shell window, then the command
`tmux new-window -P -F '#{window_id}' -n <name> -c <folder>` opens a window with the user's own
shell, which has their PATH; then `tmux send-keys -t <id> "claude-docker <folder> <options>"
Enter`, with the folder in single quotes. `new-window` shows the new window. When claude-docker
ends, the shell stays (spec: the window outlives the session).
Alternative: `new-window <command>`: runs under tmux's environment, where `claude-docker` may not
be on the PATH, and the window closes when the command ends.

### H6. Installation
The tmux file binds `prefix i` as in H1. `install.sh` writes a presets file with commented
examples only when none exists, and never overwrites one. `uninstall.sh` keeps it, like the
priorities, unless `--purge`.

## Risks / Trade-offs

- [The preview shows whatever is on the pane, including anything sensitive Claude printed] →
  it only shows what is already on the user's own screen in that pane; nothing is stored.
- [Preview refresh runs `docker inspect`, `ps` and `tmux` once a second] → only while open, and
  the pane lookup is cached; the capture itself is one tmux call.
- [`run-shell` without `$TMUX` and a non-default tmux socket (`tmux -L`)] → documented; the
  default socket is the common case.

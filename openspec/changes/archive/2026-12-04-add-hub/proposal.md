# Proposal

## Why

With the inbox as a popup, the user opens and closes it for every session they go to. They
work from one home screen instead: look at what needs them, go to a session, come back, start
the next task. The popup makes that a chore, and starting a new session still means typing a
`claude-docker` command by hand.

## What Changes

- The inbox becomes a **home window**: a tmux window named `inbox` that stays open. `prefix i`
  goes there from any window (and creates it when missing). **BREAKING**: the popup is removed.
- Enter jumps to a session and the home window stays as it is, ready for the way back.
- **Preview**: a key opens, under the list, the last lines of the selected session's pane, so
  the user can read what Claude asks without going there. Closed by default.
- **New task**: `n` opens a list of the user's presets (a name, a folder, claude-docker
  options); choosing one starts that session in a new tmux window and goes there.
- `install.sh` puts an example presets file in place when there is none.

Out of scope: forcing one window per session, a separate start command, typing a free folder
path in the inbox, answering a session from the inbox.

## Capabilities

### New Capabilities

- `session-launch`: starting a new claude-docker session from the inbox from a preset.

### Modified Capabilities

- `inbox`: the popup gives way to a home window; Enter keeps the inbox open; a preview of the
  selected session.

## Impact

- `cockpit`: `window` becomes the inbox entry point; new keys in the inbox; a presets file
  `~/.config/cc-cockpit/presets`.
- `install.sh`: the `prefix i` binding changes; an example presets file.
- Nothing changes in the feed, the sessions or claude-docker.

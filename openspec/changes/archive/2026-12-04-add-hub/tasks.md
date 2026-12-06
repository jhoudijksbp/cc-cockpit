# Tasks

## 1. Home window (inbox)

- [x] 1.1 `cockpit window` without the `$TMUX` check (H1); `cockpit inbox` stays open after a
  jump (H2). Verify: the inbox model test for Enter expects no quit; a test that the window
  command builds `select-window -t inbox`, else `new-window -n inbox`.
- [x] 1.2 `install.sh`: `prefix i` runs `cockpit window` (H1, H6). Verify: the install test
  checks the binding in cc-cockpit's tmux file; the generated file loads in a real tmux.
- [x] 1.3 README: the home window way of working replaces the popup. Verify: no mention of the
  popup is left.

## 2. Preview (inbox)

- [x] 2.1 `p` toggles the preview, closed at start; it follows the selection; last 12 non-blank
  lines of `tmux capture-pane` (H3); "nothing to show" with the reason outside tmux. Verify:
  model tests with a fake capture for open, close, selection change and a session outside tmux.
- [x] 2.2 Pane lookup cached per container, dropped on a failed capture; work off the key path.
  Verify: a test counts lookups over several refreshes.

## 3. Presets and new task (session-launch)

- [x] 3.1 Presets file parser (H4). Verify: tests for a preset with and without options, `~`,
  comments, a bad line reported with its number, a missing file.
- [x] 3.2 `n` in the inbox: the presets list, Enter starts, Escape returns; the message when
  there is no presets file. Verify: model tests for each.
- [x] 3.3 Launch (H5): `new-window -P -F '#{window_id}' -n <name> -c <folder>`, then `send-keys`
  with the folder quoted. Verify: a test of the exact commands, including a folder with a space.
- [x] 3.4 `install.sh` writes an example presets file only when none exists; `uninstall.sh`
  keeps it unless `--purge` (H6). Verify: install test cases for both.
- [x] 3.5 README: the presets file, `n`, `p`. Verify: the example lines parse with 3.1.

## 4. On the Mac

- [x] 4.1 (Mac) Fill `~/.config/cc-cockpit/presets` with your own repositories, run
  `./install.sh`. Verify: `prefix i` goes to the `inbox` window from any window and creates it
  when closed.
- [x] 4.2 (Mac) Start a task with `n`, answer it, go back with `prefix i`, open the preview on a
  waiting session. Verify: each scenario of the inbox and session-launch deltas, checked off.

## Workflow follow-up

- Archive the change after 4.2.

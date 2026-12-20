# Tasks

## 1. Going to a Ghostty tab (inbox, web-page)

- [x] 1.1 `jump.To` falls back to the tty of the `docker run -it` that started the container
  (same time window as the tmux match), validates it as `/dev/ttys[0-9]+`, and focuses the
  Ghostty terminal with `osascript` (tty as an argument). Two candidates are an error. Verify:
  tests with fake runners for each outcome.
- [x] 1.2 In tmux, also bring Ghostty to the front after switching. Verify: tests.
- [x] 1.3 One function for `cockpit jump`, `cockpit open`, the inbox `Enter` and `POST /go`; the
  plain error reasons. Verify: tests.

## 2. Presets (session-launch)

- [x] 2.1 Read: the folder is the first word that starts with `/`, `~` or `.`; the old reading
  when none does; the nameless launch label; quoted `env` targets. `Preset` gets `Line`, `Raw`
  and `Label()`. Verify: table tests, including an old file.
- [x] 2.2 The inbox `n` list shows `Label()`; the window of a nameless preset is named by its
  label. Verify: tests.
- [x] 2.3 Write in place, atomically, creating the file from the Template: add, replace and
  delete a preset line; add, replace and delete an `env` line; `ErrChanged` on a stale line/raw.
  Verify: tests that every other byte is kept, and that a written line reads back as it was.
- [x] 2.4 Validation of names, folders (one word), options and `env` lines as in the spec.
  Verify: table tests.

## 3. Confirmation (web-page)

- [x] 3.1 `Confirm func(line string) (bool, error)` with the `osascript` `display dialog`
  (argv, default Cancel, 120 s). New or changed `env` lines only. Verify: tests with a fake
  `Confirm`, including cancel and error; an unchanged save and a delete ask nothing.

## 4. Starting a session (web-page)

- [x] 4.1 `terminal` in the config: `tmux` (default) or `ghostty`; a Ghostty tab through
  `osascript` in the preset's folder, typing `hub.Command`'s line. Verify: tests with fake runners.
- [x] 4.2 Suggestions from the host's launcher command lines and their working directory,
  de-duplicated, minus those a preset covers. Verify: parser tests.
- [x] 4.3 Pending names by pane or tty, 10 minutes (as the inbox), shared with the inbox's logic. Verify: tests.
- [x] 4.4 Only a preset (line and raw) or a current suggestion starts. Verify: refusal tests.

## 5. API (web-page)

- [x] 5.1 `GET /presets`, `POST /presets/save`, `/presets/delete`, `/env/save`, `/env/delete`,
  `/sessions/new` with the same Host, Origin and JSON rules; 409 with the fresh body on a stale
  guard; 400 with a reason on bad input; `{"ok": false, "reason": "not confirmed on the Mac"}`.
  Verify: handler tests per route and per refusal.

## 6. Page (web-page)

- [x] 6.1 New session dialog: presets, suggestions with "Save as preset", name field, busy state,
  notice on success, reason on failure.
- [x] 6.2 Presets dialog: edit, delete with a confirm click, add, the Environment section, the
  note about the Mac, the 409 reload.
- [x] 6.3 `n` and `e` (and summary-bar buttons) in the capture phase; `p` left alone; the list's
  hotkeys pause while a dialog is open; modal over the mount, focus trap, Esc, light and dark,
  375 px.

## 7. README

- [x] 7.1 Presets (new format with examples), Web page (dialogs, `terminal`, the Mac
  confirmation, Ghostty tabs), jump texts.

## 8. On the Mac

- [x] 8.1 (Mac) Enter and a click on a session in a Ghostty tab focus that tab.
- [x] 8.2 (Mac) A tmux session: Enter and a click switch tmux and bring Ghostty to the front.
- [x] 8.3 (Mac) New session from the page in tmux mode (default) and with `terminal=ghostty`.
- [x] 8.4 (Mac) A preset without a name and one with several words: both list, start and show
  their label or name; an old presets file still works in the inbox.
- [x] 8.5 (Mac) Save a suggestion as a preset: the line appears in the file, and comments and
  other lines are unchanged.
- [x] 8.6 (Mac) Save an `env` line: a dialog shows the exact line on the Mac; Cancel saves
  nothing, Save saves it.
- [x] 8.7 (Mac) Edit the file in an editor while the Presets dialog is open and save on the page:
  the page says the file changed and shows the fresh list.

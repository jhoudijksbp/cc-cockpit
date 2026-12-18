# Proposal

## Why

The first web page (`add-web-page`) shows the sessions and goes to the ones in tmux. A user who
works in Ghostty tabs without tmux, and with the mouse, still cannot go to their sessions, start
a new one, or change how a session starts. One tool should serve both ways of working.

The presets file is already the place that says how to start a session: folder, options,
variables. It should stay the one store for that, edited from the inbox and from the page, not a
second list kept somewhere else.

## What Changes

- **Going to a session** also works for a session that runs in a plain Ghostty tab: the tab is
  found by the terminal (tty) of the `docker run` that started the container, and focused. When
  the session is in tmux, tmux switches as before and Ghostty comes to the front. This is one
  action for `cockpit jump`, the notification click, the inbox `Enter` and the page.
- **Preset format.** The folder is the first word that starts with `/`, `~` or `.`; the words
  before it are the name, which may be several words or none. A preset without a name shows as
  its launch label (`web-shop --yolo --gh`). Old files read as before. An `env` target with
  spaces is written in double quotes.
- **Edits in place.** The page adds, changes and deletes preset and `env` lines. Every other
  line and comment stays as it was, and an edit of a line that changed meanwhile is refused.
- **Confirmation for `env` lines.** A new or changed `env` line is saved only after the user
  confirms the exact line in a native macOS dialog.
- **`cockpit web` gets `New session` (`n`) and `Presets` (`e`)** dialogs. New session starts a
  preset, or a running session's launch that no preset covers (a suggestion), which can also be
  saved as a preset. An optional name goes to the new session once it shows up.
- **Where it opens** is the `terminal` setting in `~/.config/cc-cockpit/config`: `tmux` (the
  default, as the inbox does it) or `ghostty` (a new Ghostty tab).

Depends on `add-web-page`: the `web-page` capability exists only in that open change, so this
change adds its requirements to it as a delta; the two are archived in that order. The one
requirements of `add-web-page` that this change replaces are "Keys that do not clash" (`n` and `e`
are now handled) and "Go to a session".

Out of scope:

- context units and tasks;
- presets per context unit;
- an initial prompt for a new session;
- folders with spaces (refused, with that reason);
- starting `cockpit web` automatically;
- `p` (the preview) on the page: it stays unbound;
- starting any command that is not a preset or a current suggestion.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `session-launch`: the preset line format, `env` targets with spaces, a nameless preset's label.
- `inbox`: going to a session also works for a Ghostty tab and brings Ghostty forward.
- `web-page` (from `add-web-page`): going to a Ghostty tab, New session, Presets, confirmation
  of `env` lines, the `terminal` setting, the keys `n` and `e`.

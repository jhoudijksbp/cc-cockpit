# Design

## Context

`jump.To` finds the tmux pane whose `docker run` started a container. The presets file is read
by the inbox and written only by the user's editor. The web page has the same data as the inbox
and now starts sessions and edits that file.

## Decisions

### L1. tmux first, then Ghostty by tty
A tmux pane is the precise answer when there is one, so it comes first. Without one, the
`docker run -it` process that started the container still has a controlling terminal, and
Ghostty can focus the terminal on that tty. The match uses the container's creation time and the
process's elapsed time, in the same window as the tmux match (`jump.Before`/`After`). Two
terminals in that window are an error, not a guess. The tty is validated as `/dev/ttys[0-9]+`
and passed to `osascript` as an argument, never inside the script text. When the session is in
tmux, Ghostty is also brought forward, so a click in the browser lands in the terminal.

### L2. The folder is the first word that starts with `/`, `~` or `.`
Names with several words, or none, need a way to see where the name ends. A folder is always a
path, so the first path-like word marks it. Old lines (`name folder options`) have a path as
their second word and no path before it, so they read the same as before. A line in which no
word looks like a path is read the old way too (first word name, second word folder), which
keeps an old file working even for a folder written bare.

The edge: a relative folder must start with `./`, or `../`, because `projects/api` does not look
like a path to the rule. A name word must therefore not start with `/`, `~`, `.` or `#`, and a
name may not be `env` as its first word; the writer refuses those, so a saved line always reads
back as it was written.

### L3. Quoted `env` targets
`env <name> NAME=value`: a name with spaces needs delimiters, and the value is the rest of the
line as shell code. Double quotes around the target only: `env "billing fixes" GH_TOKEN=$(...)`.
A preset without a name has no target, so it can only get `env *`.

### L4. In-place edits with a line and raw guard
The file holds the user's comments and their own order. Rewriting it from parsed data would lose
both. Edits therefore change one line and keep every other byte, atomically (temp file and
rename). The page sends the line number and the line as it read it; the server re-reads the file
and refuses when that line is not exactly the same text (`ErrChanged`, 409, with the fresh
list). That covers the editor open in another window, and the two writers (inbox `e`, page).
Line number alone would edit the wrong line after an insert; raw alone could match a duplicate.
Both together are exact, and cheap.

### L5. `env` lines need a native confirmation
An `env` value is shell code, typed before `claude-docker` at every start. Anything that can
call the page's API can therefore put code on the user's machine that runs later, unseen. The
API is guarded by `Host` and `Origin`, but a page embedded in another site (or an XSS on that
site) is an allowed origin by design. So a new or changed `env` line is saved only after a macOS
`display dialog` shows the exact line, with Cancel as the default button and a 120 s timeout.
The dialog is a separate process the page cannot click. The line goes in as an argument, not in
the script text. Deleting a line, or saving it unchanged, adds no code, so it asks nothing.
The confirmation is injected (`Confirm`), so tests run without a Mac.

A preset line holds no shell code, but two preset changes can still do harm unseen, found in a
security review: a preset with `env` lines of its own (a work token) that gets another name or
folder takes the token along, and a folder among the options is mounted in the container
(`~/.ssh`). So saving a preset asks on the Mac in exactly those cases: it has, or by its new name
gets, `env` lines of its own and is new, renamed or moved; or it gets a folder among its options
that it did not have. A flag such as `--gh`, or renaming a preset without `env` lines, asks
nothing, so the dialog stays rare.

Not done, on purpose: skipping the dialog for `env` values that are plain text. A plain value
still changes what runs or where for many names (`PATH`, `DOCKER_HOST`, `HTTPS_PROXY`,
`ANTHROPIC_BASE_URL`, `GIT_CONFIG_*`, `NODE_OPTIONS`, lowercase `path` in zsh, …); a denylist
of names cannot be complete, and the user did not want to keep an allowlist.

### L6. `terminal=tmux|ghostty`, tmux by default
The existing way (a new tmux window, `hub.Launch`) stays the default, so nothing changes for
someone who does not set it. `ghostty` opens a new tab in the preset's folder and types the same
command line `hub.Command` builds, so both ways run the same text. The inbox's `n` stays tmux:
it lives in tmux.

### L7. Only presets and current suggestions can start
The page cannot start a command of its own. A request names a preset by `{line, raw}`, which
must match the file now, or a suggestion by `{folder, options}`, which must equal one of the
current suggestions. Everything else is refused. A suggestion is the launch of a running session
that no preset covers, taken from the host's process list (the claude-docker launcher command
lines and their working directory), de-duplicated, and not equal to a preset's folder and
options. It applies `env *`, like any preset without its own lines. "Save as preset" turns it
into a line.

### L8. Pending names by pane or tty
A name typed at the start belongs to the session that appears afterwards. The new window's pane
(tmux) or the tab's tty (Ghostty) is remembered with the name; the first new session found in
that pane or tty within 10 minutes (the inbox's wait) gets it, as if renamed with `r`. Sessions that were already
there never get it. The inbox does this for tmux; it is generalised, not duplicated.

## Risks

- Focusing a tab by tty needs Ghostty's AppleScript support and the Automation permission; a
  failure says why, and tmux sessions are unaffected.
- A `display dialog` that nobody sees times out after 120 s and saves nothing: the page shows
  "not confirmed on the Mac".
- A suggestion's folder is read from a process list; it is shown, and the user starts it
  knowingly, but it is data from the host, not from the file.

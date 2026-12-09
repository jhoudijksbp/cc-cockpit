# cc-cockpit

One list, in tmux, of the Claude Code sessions you run in
[claude-docker](https://github.com/schubergphilis/claude-docker) containers. The sessions waiting
for you come first, and the most important of those (P1) before the rest. It lives in a tmux window of its own, your
home base: from there you go to a session, come back with `prefix i`, and start the next task with
`n`.

```
cc-cockpit · 2 waiting · 1 your turn · 4 sessions

Needs you
› P1 ● waiting   billing-api-d9             billing-api ⎇ fix-retry                 4m  input needed
  P2 ● waiting   web-shop-0a                web-shop ⎇ add-search                  12m  input needed
  P1 ✓ your turn billing-api-5f             billing-api                            25m

Agents at work
  P3 … busy      infra-61                   infra ⎇ bump-terraform                  1m

enter jump · n new task · e edit presets · r name · p preview · 1-9 priority · ↑↓ move · q close
```

The list has two parts. **Needs you** holds the sessions where you are on; **Agents at work**
the ones busy on their own. A session moves between them as soon as its state changes.

Two kinds of "needs you", in their own colour:

- **waiting** (red): Claude stopped in the middle of its work, for a permission or a question
  with choices.
- **your turn** (yellow): Claude finished its turn and waits for your next message, often with a
  question at the end. A session that stays here long is doing nothing: answer it or close it.

A session whose turn ended while background tasks it started still run (a shell command with
`run_in_background`, an agent launched async) is not your turn yet: Claude goes on by itself when
they finish. It shows under **Agents at work** as `◷ bg tasks`, with how many it waits on, and
does not alert. A background task that never finishes, like a dev server, keeps the session there.

In every tmux window, the status bar counts both: `⚑ ● 2 waiting · ✓ 1 your turn (2 P1)`.

## How it works

- Claude Code writes the state of each session (busy, waiting, idle) to a file in the
  `claude-code-home` volume that all claude-docker containers share.
- A small **feed** container reads that volume read-only and serves the list on
  `127.0.0.1:47231`. It sees the processes of the Docker VM (`--pid=host`), so it can leave out
  sessions that have ended, and it knows each session's container. From each session's transcript
  it takes the stats and which background tasks still run, never message text.
  The transcript also tells when a turn has ended: Claude Code does not always write that to the
  state file, or stops updating it, and a session would stay busy for good. A state file that
  says busy gives way to a transcript that shows the turn ended later. A file that says waiting
  or idle always wins.
- `cockpit` on the Mac shows the list in the `inbox` window, the count in the status bar, and finds
  the tmux pane in which a session's container was started. The preview is tmux's own copy of
  that pane: what is on your screen there, nothing more.
- Your priorities are stored on the Mac in `~/.config/cc-cockpit/priorities.json`, the names you
  give in `~/.config/cc-cockpit/names.json`. Nothing in the sessions or in claude-docker changes.

The design and its reasons: [`openspec/`](openspec/).

## Prerequisites

- macOS with Docker (Docker Desktop, or Colima with `docker-buildx`)
- tmux 3.2 or newer: `brew install tmux`
- claude-docker on your PATH
- Your sessions run in tmux (one `claude-docker` per pane or window)

No Go is needed: `install.sh` builds everything in Docker.

## Install

```bash
git clone <this repository> ~/repos/cc-cockpit
cd ~/repos/cc-cockpit
./install.sh
```

It checks the prerequisites first and changes nothing when one is missing. Then it:

| What | Where |
|---|---|
| the `cockpit` binary | `~/.local/bin/cockpit` |
| key binding and status bar | `~/.config/cc-cockpit/tmux.conf` (its own file) |
| an example presets file, only when you have none | `~/.config/cc-cockpit/presets` |
| one marked line that loads that file | at the end of your tmux config: `~/.config/tmux/tmux.conf` when you have one (so a theme or plugin cannot undo it), else `~/.tmux.conf`; after a dated backup next to it |
| the feed image and container | `cc-cockpit-feed:local`, `cc-cockpit-feed` (restarts with Docker) |

Run it again after a `git pull`; a second run changes nothing else.

## Use

Work from the home window: `prefix i` takes you there from any window, and creates it when it is
not there.

| Key or command | What it does |
|---|---|
| `prefix i` | go to the `inbox` window (replaces tmux's default `prefix i`, window info) |
| `↑` `↓` (or `k` `j`) | move |
| `Enter` | go to that session's pane; the inbox stays as it is for the way back |
| `p` | open or close the preview: the last lines of the selected session's pane, under the list |
| `n` | start a new task: choose a preset and type a name; claude-docker starts in a new window with that name, and the session gets it once it shows up. An empty name keeps Claude's, and the window is named after the preset |
| `e` | open your presets in your editor; when you close it, the new preset is selected: `Enter` starts it |
| `r` | give the selected session a name of your own, or change it; an empty name gives back Claude's |
| `1` … `9` | set the priority to P1 … P9 (P1 matters most; new sessions are P2) |
| `q` | close the inbox window (`prefix i` brings it back) |
| `cockpit window` | the same as `prefix i`, from a shell |
| `cockpit status` | the status bar line |
| `cockpit jump <session-id>` | go to a session from a shell |

The order: waiting first, then your turn (idle), then waiting on background tasks, then busy; within each, P1 first, then the longest
in that state.

### Stats

Each session has a second, subdued line:

```
Add the inbox · ⎇ add-hub · opus-5.5 high · 463k ctx · ≈$8.93
```

| Part | What it is |
|---|---|
| `Add the inbox` | Claude's own short title of the session |
| `⎇ add-hub` | the git branch the session works on |
| `opus-5.5 high` | the model of its last answer, and the effort |
| `463k ctx` | the context in use: the input tokens of its last answer, cached ones included |
| `≈$8.93` | an estimate at list prices; the header adds up the live sessions |

The feed takes these from the session's transcript, reading only these fields; no message text
leaves it. A name you give a session with `/name` is served as `customTitle`, next to Claude's
own title. The cost is a weight indicator, not a bill: on a subscription nothing is charged per
token. The built-in prices (the `claude-api` skill, 2026-11-03) can be overridden or extended in
`~/.config/cc-cockpit/prices`, in dollars per million tokens; cache writes cost 1.25x input
(5 minutes) and 2x input (1 hour):

```
# model             input  output  cache_read
claude-opus-5-5     4      20      0.20
```

A model the table does not know shows `≈$?`, and the header total says it is incomplete.

### Agents

A session that works with subagents or with a team of teammates carries them in the feed, as
`agents`: for a subagent its type, task and whether it runs; for a teammate its name, model and
whether it is active, each with the time of its last record. Subagents show while they run and
for ten minutes after they finish. The feed finds them in the volume it already reads, never
reading message text.

`cockpit feed --teams <dir>` says where Claude Code keeps its teams (default `/h/teams`; empty
turns teammates off). `install.sh` mounts the whole volume at `/h`, so nothing changes there. A
session continued with `--continue` can lead a team that still names the earlier session; the
feed attaches it by working directory only when it is certain: the team is newer than the
session's process, no other session claims it and no other team fits (see `openspec/`).

### P1 notifications

When a P1 session starts waiting or finishes its turn, macOS shows a notification with its
title, state and repository: once per wait, and again only after the session has worked in
between. Sessions that already waited when cc-cockpit started do not notify. With
`terminal-notifier` installed (`brew install terminal-notifier`), a click brings Ghostty to the
front at that session; without it the notification still shows, without the click.

A click runs `cockpit open <session>`, outside tmux, and writes what came of it to
`~/.local/state/cc-cockpit/click.log`. Nothing there after a click means macOS did not run the
click action at all; a line with an error says why the jump failed.

A notification plays the sound Glass. Pick another from `/System/Library/Sounds` with
`sound=Ping` in `~/.config/cc-cockpit/config`, or `sound=none` for silence. If
`terminal-notifier` is missing from System Settings → Notifications, open it once as an app
so macOS asks for permission:
`open "$(brew --prefix terminal-notifier)/terminal-notifier.app" --args -message hallo`.

The check runs with the status bar, every 5 seconds while tmux runs; what it already notified
about is kept in `~/.local/state/cc-cockpit/`.

### Presets

`n` starts what you list in `~/.config/cc-cockpit/presets`, one per line: a name, a folder, and
the claude-docker options you want, separated by spaces. `#` starts a comment. `e`, in the list
or in the presets, opens that file in your editor (`$VISUAL`, else `$EDITOR`, else `vi`, as your
shell sets them), and creates it with an example when it is missing.

```
# name   folder                              claude-docker options
shop     ~/Projects/webshop                  --gh
cockpit  ~/Projects/ai_adoption/cc-cockpit
```

The new window opens your own shell in that folder and types `claude-docker <folder> <options>`
there, so your PATH applies and the window stays when the session ends: read its last output, or
press arrow-up and Enter to start it again.

Optionally, `env` lines set a variable for claude-docker at every start: `env *` for all presets,
`env <name>` for one, which wins over `*` for the same variable. The rest of the line is shell
code, typed as written before the command. Handy for a short-lived token, fetched fresh for each
session: with `--gh`, claude-docker takes `GH_TOKEN` before `gh auth token` and gives it only to
its auth proxy, never to the agent.

```
env *     GH_TOKEN=$(my-token-tool personal)
env shop  GH_TOKEN=$(my-token-tool work)
```

The window of `shop` then shows `GH_TOKEN=$(my-token-tool work) claude-docker … --gh`: you see
which token it started with, not the token itself, and the variable holds for that command only.
The token is read once, at the start; a session that outlives it loses GitHub.

### Clickable links

Claude Code makes its links clickable (OSC 8: also a long URL that wraps) only when it thinks the
terminal can. Two things are needed:

1. tmux must pass them on. `install.sh` adds `terminal-features *:hyperlinks` to cc-cockpit's tmux
   file (tmux 3.4 or newer). It counts for a tmux client attached after that: detach and attach
   again, or open a new Ghostty window.
2. Claude Code must send them. In a container behind tmux it does not know it runs in Ghostty, so
   tell it with `"env": { "FORCE_HYPERLINK": "1" }` in its settings, merged into what is there.
   Which file: when you have `~/.claude/settings.docker.json` on the Mac, that one (claude-docker
   copies it over the container's settings at every start). Without it, the containers share
   `~/.claude/settings.json` in the `claude-code-home` volume: edit it from inside a session, and do
   not create `settings.docker.json` for this, or it replaces all your other settings. It counts
   for sessions started after that.

In Ghostty, open a link with `cmd`-click; when tmux has `mouse on`, `cmd`-`shift`-click.

## Uninstall

```bash
./uninstall.sh            # keeps your priorities
./uninstall.sh --purge    # removes them too
```

It takes the line out of your tmux config (the file is then as it was before), removes the
binary, the feed container and image, and cc-cockpit's tmux file. The backups of your tmux
config stay.

## When something is off

| You see | Check |
|---|---|
| `⚑ ?` in the status bar, or "feed not reachable" | `docker ps --filter name=cc-cockpit-feed`; `docker logs cc-cockpit-feed`; is Docker running? |
| The inbox is empty but sessions run | Were they started with `--ephemeral`? Those do not use the shared volume. |
| "liveness unknown" at the top | The feed cannot see the Docker VM's processes; ended sessions may show. Run `sh scripts/probe.sh` and share the output. |
| "Cannot jump there: this session does not run in a tmux pane" | The session was started outside tmux, or before tmux was started. |
| "Cannot jump there: more than one tmux pane..." | Two sessions started in the same seconds; switch by hand. |
| A click on a P1 notification does nothing | `cat ~/.local/state/cc-cockpit/click.log`: an error is why the jump failed; no line means macOS did not run the click. |
| Links in Claude Code cannot be clicked | See [Clickable links](#clickable-links): both steps, and a fresh tmux client and session. |
| Something else | `sh scripts/probe.sh` checks, read-only, every link the cockpit relies on. |

## Develop

```bash
go test ./...                 # Go tests
bash tests/install_test.sh    # install/uninstall on a temporary HOME, with stand-ins
shellcheck -x install.sh uninstall.sh scripts/*.sh tests/install_test.sh
```

Changes go through OpenSpec: a change in `openspec/changes/` with proposal, specs, design and
tasks, then the code.

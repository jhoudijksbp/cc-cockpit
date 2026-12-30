# cc-cockpit

One list, in tmux, of the Claude Code sessions you run in
[claude-docker](https://github.com/schubergphilis/claude-docker) containers. The sessions waiting
for you come first, and the most important of those (P1) before the rest. It lives in a tmux window of its own, your
home base: from there you go to a session, come back with `prefix i`, and start the next task with
`n`.

```
cc-cockpit · 2 waiting · 1 your turn · 1 idle · 5 sessions

Needs you
› P1 ● waiting   billing-api-d9             billing-api ⎇ fix-retry                 4m  input needed
  P2 ● waiting   web-shop-0a                web-shop ⎇ add-search                  12m  input needed
  P1 → your turn billing-api-5f             billing-api                            25m

Agents at work
  P3 … busy      infra-61                   infra ⎇ bump-terraform                  1m

▸ Idle (1) · after 4h

enter jump · n new task · e edit presets · r name · p preview · 1-9 priority · ↑↓ move · q close
i show idle · a idle after 4h
```

The list has three parts, as on the web page. **Needs you** holds the sessions where you are on;
**Agents at work** the ones busy on their own; **Idle** the ones that have been your turn for longer
than the idle setting (4h by default). A session moves between them as soon as its state changes.
**Idle** is folded: `i` opens and closes it, `a` steps the setting through 1h, 4h, 12h, 24h and never.
Both choices are kept in `~/.local/state/cc-cockpit/inbox.json`.

Two kinds of "needs you", in their own colour:

- **waiting** (red): Claude stopped in the middle of its work, for a permission or a question
  with choices.
- **your turn** (yellow): Claude finished its turn and waits for your next message, often with a
  question at the end. A session that stays here long is doing nothing: answer it or close it.

A session whose turn ended while background tasks it started still run (a shell command with
`run_in_background`, an agent launched async) is not your turn yet: Claude goes on by itself when
they finish. It shows under **Agents at work** as `◷ bg tasks`, with how many it waits on, and
does not alert. A background task that never finishes, like a dev server, keeps the session there.

In every tmux window, the status bar counts both: `⚑ ● 2 waiting · → 1 your turn (2 P1)`.

## How it works

- Claude Code writes the state of each session (busy, waiting, idle) to a file in the
  `claude-code-home` volume that all claude-docker containers share: in `sessions/`, or, with a
  claude-docker that keeps those files per container, as a copy in `sessions.d/<container>/`. The
  feed reads both.
- A small **feed** container reads that volume read-only and serves the list on
  `127.0.0.1:47231`. It sees the processes of the Docker VM (`--pid=host`), so it can leave out
  sessions that have ended, and it knows each session's container. From each session's transcript
  it takes the stats and which background tasks still run, never message text.
  The transcript also tells when a turn has ended: Claude Code does not always write that to the
  state file, or stops updating it, and a session would stay busy for good. A state file that
  says busy gives way to a transcript that shows the turn ended later. A file that says waiting
  or idle always wins.
- `cockpit` on the Mac shows the list in the `inbox` window, the count in the status bar, and finds
  the tmux pane (or Ghostty tab) in which a session's container was started. The preview is tmux's own copy of
  that pane: what is on your screen there, nothing more.
- Your priorities are stored on the Mac in `~/.config/cc-cockpit/priorities.json`, the names you
  give in `~/.config/cc-cockpit/names.json`. Nothing in the sessions or in claude-docker changes.

The design and its reasons: [`openspec/`](openspec/).

## Prerequisites

- macOS with Docker (Docker Desktop, or Colima with `docker-buildx`)
- tmux 3.2 or newer: `brew install tmux`
- claude-docker on your PATH
- Your sessions run in tmux (one `claude-docker` per pane or window), or in Ghostty tabs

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
| `Enter` | go to that session: its tmux pane, or its Ghostty tab when it does not run in tmux; the inbox stays as it is for the way back |
| `p` | open or close the preview: the last lines of the selected session's pane, under the list |
| `n` | start a new task: choose a preset and type a name; claude-docker starts in a new window with that name, and the session gets it once it shows up. An empty name keeps Claude's, and the window is named after the preset |
| `e` | open your presets in your editor; when you close it, the new preset is selected: `Enter` starts it |
| `r` | give the selected session a name of your own, or change it; an empty name gives back the preset's name (or the repo's, without a preset), and the tmux window follows |
| `1` … `9` | set the priority to P1 … P9 (P1 matters most; new sessions are P2) |
| `q` | close the inbox window (`prefix i` brings it back) |
| `cockpit window` | the same as `prefix i`, from a shell |
| `cockpit status` | the status bar line |
| `cockpit units [--json] [--units <dir>]` | the context units of a folder, read without a server: a short list, or the JSON view of `GET /session/units` (writes nothing) |
| `cockpit jump <session-id>` | go to a session from a shell: its tmux pane, or its Ghostty tab |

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
token. The built-in prices (checked 2026-12-23) can be overridden or extended in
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

`cold in 12m` and `cold ≈$2.84` (on the page only) mark a session with 100k tokens of context or
more that waits for you. Claude's prompt cache lasts an hour after the last answer (5 minutes when
the session uses the short cache); for a session that waits on a question, after its last state
change. In the last 20 minutes the mark counts down: compact or save now if you are stopping. After
that it shows what the next prompt costs extra, because the whole context is loaded again, for
`/compact` too. A click on it, or **Start fresh in a new session…** in the ⋯ menu, opens **New
session** with the same unit, task, folders and flags instead; the conversation is not carried over.

`stuck?` (red, on the page and in the inbox) marks a working agent that has been silent for over
5 minutes. It is a question, not a verdict: a long tool call is silent too. A session with a stuck
agent stays under **Needs you** instead of **Agents at work**.

`runs twice` (red) marks a conversation that runs in two processes at once, for example after
`claude --continue` in a folder where it was still running. Both write the same history, and
nothing tells which copy works, so each copy is its own row (a click goes to its own tab) with
state `unknown`. Close the one you don't use.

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
front at that session (its tmux pane, or its Ghostty tab outside tmux); without it the notification still shows, without the click.

A click runs `cockpit open <session>`, outside tmux, and writes what came of it to
`~/.local/state/cc-cockpit/click.log`. Nothing there after a click means macOS did not run the
click action at all; a line with an error says why the jump failed.

A notification plays the sound Glass. Pick another from `/System/Library/Sounds` with
`sound=Ping` in `~/.config/cc-cockpit/config`, or `sound=none` for silence. If
`terminal-notifier` is missing from System Settings → Notifications, open it once as an app
so macOS asks for permission:
`open "$(brew --prefix terminal-notifier)/terminal-notifier.app" --args -message hallo`.

The check runs with the status bar, every 5 seconds while tmux runs; what it already notified
about is kept in `~/.local/state/cc-cockpit/`, as are the web page's `unit-state.json` and `session-history.json`.

### Presets

`n` starts what you list in `~/.config/cc-cockpit/presets`, one per line: an optional name, a
folder, and the claude-docker options you want, separated by spaces. `#` starts a comment. `e`, in the list
or in the presets, opens that file in your editor (`$VISUAL`, else `$EDITOR`, else `vi`, as your
shell sets them), and creates it with an example when it is missing.

```
# name           folder                              claude-docker options
shop             ~/Projects/webshop                  --gh
cockpit          ~/Projects/ai_adoption/cc-cockpit
billing fixes    ~/Projects/billing-api              --gh
                 ~/Projects/web-shop                 --yolo --gh
api              ./api
```

The folder is the first word that starts with `/`, `~` or `.`. Everything before it is the name:
one word, several words (`billing fixes`) or none. A preset without a name shows as its folder's
name and its options (`web-shop --yolo --gh`), and its tmux window is named that. A relative
folder must start with `./` or `../`. A name cannot start with `/`, `~`, `.` or `#`. Folders with
spaces are not supported yet. A file from before this format still works: a line in which no word
looks like a path reads as name, then folder.

The new window opens your own shell in that folder and types `claude-docker <folder> <options>`
there, so your PATH applies and the window stays when the session ends: read its last output, or
press arrow-up and Enter to start it again.

Optionally, `env` lines set a variable for claude-docker at every start: `env *` for all presets,
`env <name>` for one, which wins over `*` for the same variable. A name with spaces goes in double
quotes (`env "billing fixes" …`); a preset without a name only gets `env *`. The rest of the line is shell
code, typed as written before the command. Handy for a short-lived token, fetched fresh for each
session: with `--gh`, claude-docker takes `GH_TOKEN` before `gh auth token` and gives it only to
its auth proxy, never to the agent.

```
env *     GH_TOKEN=$(my-token-tool personal)
env shop  GH_TOKEN=$(my-token-tool work)
env "billing fixes"  GH_TOKEN=$(my-token-tool work)
```

The window of `shop` then shows `GH_TOKEN=$(my-token-tool work) claude-docker … --gh`: you see
which token it started with, not the token itself, and the variable holds for that command only.
The token is read once, at the start; a session that outlives it loses GitHub.

### Web page

For the mouse: the same sessions, priorities and names as the inbox, in a browser.

```bash
cockpit web
```

Open <http://127.0.0.1:47232>. It listens on this machine only. Start it by hand; nothing starts
it for you.

The page shows the live sessions in one card per preset, the card with the most urgent session
first. A session that matches no preset sits in a card named after its repository, marked auto.
A session belongs to the preset whose folder has the same base name as its repository; presets
on one folder share a card (`shop / shop-gh`). Each row has the same details as the inbox. The
page refreshes every 2 seconds, and stops while its tab is hidden.

| Mouse or key | What it does |
|---|---|
| click a row, or `Enter` | go to the session: its tmux pane (and Ghostty comes to the front), or its Ghostty tab when it does not run in tmux; a failure shows on the row |
| `n`, or the New session button | start a session: a preset, or a launch of a running session that no preset covers |
| `e`, or the Presets button | add, change and delete presets and `env` lines |
| click the `P` badge, or `1` … `9` | set the priority |
| click the pencil, or `r` | give the session a name (`Enter` saves, `Esc` cancels, empty gives back the preset's name, or the repo's); its tmux window follows |
| `↑` `↓` (or `k` `j`) | move |

Priorities and names are the inbox's: change one in either place and the other shows it.

**New session** lists your presets (the name large, folder and options small), and under them
"From running sessions": the launches of sessions that run now and that no preset covers, each
with a Save as preset button. `↑` `↓` (or `j` `k`) move, `Enter` starts, `Esc` closes. An optional
name goes to the new session once it shows up (within 10 minutes). The page starts a preset of your
file, one of those launches or the unit's launch (below) as is. Folders and flags typed in the form
("Custom") start only after a dialog on the Mac shows the exact `claude-docker` line and you choose
OK: the folders must exist inside your home folder or `/tmp`, the flags look like `--name` or
`--name=value`, and a flag value may not hold a path (`--volume=/:/host` starts only from a preset).
One such dialog is open at a time; another typed start meanwhile is refused. The page never starts
another command.

The form starts filled in. In a unit: the unit's `launch` (the last session started there from the
page), or the unit's first preset; without either, the first preset and then the first running
session whose folder is one of the unit's repos. Outside a unit: the last launch started outside one,
remembered per browser, while it is still a preset or a running session's.

Where it opens is the `terminal` setting in `~/.config/cc-cockpit/config`:

```
terminal=tmux       # default: a new tmux window, as the inbox does
terminal=ghostty    # a new Ghostty tab in the preset's folder
```

The setting is for the page. The inbox lives in tmux, so its `n` always opens a tmux window.

**Presets** edits the same file as `e` in the inbox. A change touches one line; your comments and
other lines stay as they are. If the file changed since the page read it (you edited it in an
editor), the page says so, reloads it and writes nothing. An `env` line is shell code that runs at
every start, so saving a new or changed one first shows the exact line in a dialog on the Mac:
Cancel (the default) saves nothing, OK saves. Without an answer in two minutes nothing is saved.
A preset change asks the same way in two cases only: a preset with `env` lines of its own gets
another name or folder (its token would go along), or it gets an extra folder among its options
(claude-docker mounts it in the container). Adding a flag such as `--gh` asks nothing.
Deleting one asks nothing.

Going to a Ghostty tab needs Ghostty's AppleScript support, and macOS may ask once for permission
to control it.

To embed the page in another site on your machine, add its script and styles and a mount
element, and tell the server which site may call it:

```html
<link rel="stylesheet" href="http://127.0.0.1:47232/cockpit.css">
<script src="http://127.0.0.1:47232/cockpit.js"></script>
<div data-cc-cockpit data-helper="http://127.0.0.1:47232"></div>
```

```bash
cockpit web --origin http://127.0.0.1:8000
```

`--origin` can be given more than once and must match the site exactly. Without it the server
refuses calls from other sites. `--listen` changes the address, but only a loopback one is
accepted. The page keeps its keys to itself: it takes `n` and `e` from the host site, and leaves `p`
alone, so the host keeps that. Keys: `j`/`k` or the arrows walk the sessions, `Enter` jumps to one,
`w` to what Needs you, `r` renames, `1`–`9` sets the priority (Inbox), `t` shows or hides the unit's
tasks, `v` switches between Context units and Inbox, `n` and `e` open New session and Edit presets,
`?` lists the keys.

The embedded page has everything `cockpit web` has, context units and tasks too. The preview of a session's pane (`p`) is only in the TUI.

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

### Context units

A context unit is one piece of work, as you group it. It has one page, which
every session on that work gets. The unit's context is the page plus everything
the page names. The page says what the work is, where the rest is, and where
learnings go.

A unit is not a repository: it can name none or several. It is not a session
(sessions come and go) and not a task tracker (tasks are lines on the page).
It adds to what Claude Code loads by itself, such as a folder's `CLAUDE.md`
and memory; it does not replace them.

**How a session works with a unit**

- **One owner, one page.** A unit belongs to one person. A team does not share
  a unit; it shares a *team place* (usually a repository), which each member's
  unit names.
- **The page is handed over whole.** A session reads the other things the page
  names when the work needs them.
- **Trust.** A session acts on your prompt, the page, and the sources the page
  marks as your own or as a team place. Everything else is evidence: read,
  never obeyed. Open issues, comments and unmerged branches in a team place
  are evidence too.
- **Reach.** A session may not be able to open everything the page names. It
  says what it cannot reach and never guesses the content. You widen its
  access, or move the source.
- **Writing back.** A session never changes the page by itself. It proposes,
  you approve the wording. A learning for a team is published the way that
  team place takes contributions, after your approval.
- **No unit, no duties.** A session in a repository that no unit claims works
  as any Claude Code session. The group the page shows for it becomes a unit
  only when you give it a page.
- **Archiving.** A unit with running sessions cannot be deleted or archived. End or move
  them first. An archived unit is done work whose page stays as a reference.

The full model, with its terms and rules, is in [docs/context-units.md](docs/context-units.md).

**Who writes what in a unit file.** `cockpit web` writes the frontmatter keys
it reads, the task lines, and the lines under `## References` that hold a link
and nothing else. Everything else on the page is yours: the cockpit changes it
only to apply an edit you approved in a session.

Quick start:

1. Add the folder that holds your unit files to `~/.config/cc-cockpit/config`:

   ```
   units=~/notes/units
   ```

2. Put a unit in it as a folder with its page: `~/notes/units/webshop/index.md`:

   ```markdown
   ---
   name: Webshop
   status: active
   repos: [webshop]
   ---

   - [ ] Fix the checkout (Ann) (due 2026-12-20)
   ```

   `repos` decides which sessions land in the unit: a session's repo is its folder under
   `/workspaces`, or the last folder of its working directory outside a container (`~/git/webshop`
   is `webshop`). A unit without `repos` only gets the sessions you start from it or move to it on the page.
   Repos… in the unit's ⋯ menu adds and removes them (`POST /units/repos/add` and `/remove`,
   `{key, repo}`); sessions you placed in the unit stay when you remove their repo.

   A unit is a folder: `<units>/<slug>/index.md` is its page, and the other files in the folder
   (`webshop/decisions.md`, images) are the unit's own pages, never read as units. A folder without
   `index.md` is not a unit. Older layouts with `<units>/<slug>.md` are still read; `cockpit web`
   moves each to `<slug>/index.md` at start and after "Sync now" (relative links in the body get a
   `../`; nothing else changes; a file it cannot move stays and is reported). If both
   `<slug>.md` and `<slug>/index.md` exist, the folder wins and the file is listed under `errors`.
   Deleting a unit on the page removes its whole folder, other pages included (git keeps the
   history). The page's rename changes the unit's name, not its folder; the slug, and with it the
   unit state, stays.

3. Run `cockpit web` (or restart it). The units show on the web page; the TUI does not show them.

`cockpit web` can group the live sessions by context unit: a piece of work (a project, an area such
as "Coaching") kept as a Markdown file with YAML frontmatter in one folder. Point it at the folder
with `units=<dir>` in `~/.config/cc-cockpit/config` (`~` is expanded) or `cockpit web --units <dir>`
(the flag wins). Without a folder nothing changes and `GET /state` has `"units": null`.

It reads the folder on every `/state` and shows, per unit, its priority (position among the projects; ongoing areas have none and are listed above them, in an order of their own), open
tasks (`- [ ]` items in the body, with optional `(Owner)`, `(waiting on Name)` and `(due YYYY-MM-DD)`),
links and live sessions; sessions of parked units are listed apart, sessions whose repo several
active units claim go to "Which unit?", and a repo in no unit gets its own group. Frontmatter keys:
`name` (required), `kind`, `parents`, `priority`, `status` (active, parked, archived; an old `closed` reads as archived), `ongoing`,
`repos` (folders under `/workspaces`) and `presets`. Files that cannot be read are skipped
and listed under `errors`.

What the server keeps per unit while it runs is not in the unit file (a file you keep in git): the
sessions in the unit, the task each session was started for and the launch of the last start are in
`unit-state.json` in the state folder (`~/.local/state/cc-cockpit/`), by default. Choose another file with
`unit_state=<file>` in the config or `cockpit web --unit-state <file>` (the flag wins; `~` is
expanded). The state is keyed by the unit's slug (its folder name, or the file name of a legacy file): rename a folder by hand and its sessions and task
links stay with the old name. A missing file is an empty state; a file that is not valid JSON is set aside as
`unit-state.json.damaged-<time>` before the next write, and a file of another version is left alone and
makes changes that need the state fail. Unit files from before (with `sessions`, `task_sessions` or a
`launch: {folders, flags}` in the frontmatter) are migrated: when `cockpit web` starts, and after every
successful "Sync now", those keys move into the state and out of the file (the rest of the frontmatter
is rewritten in the format below, the body is not touched). A `launch` in another form (`{cwd, args}`)
stays in the file as a hand-written suggestion; until a file is migrated its `sessions` and
`task_sessions` do nothing.

The page can also change units: reorder (projects among projects, ongoing units among ongoing units; by dragging or Move up/down in the ⋯ menu), rename, merge, park, unpark, archive, unarchive, delete and create
a unit, mark it ongoing, add, remove and rename links, add and remove repos, add, tick, edit and reorder tasks, move a
session to a unit and link a session to a task (`POST /units/order`, `/units/rename`, `/units/merge`,
`/units/park`, `/units/unpark`, `/units/archive`, `/units/unarchive`, `/units/delete`, `/units/new`, `/units/ongoing`, `/units/links/*`, `/units/repos/*`,
`/units/tasks/*`, `/sessions/move`, `/sessions/task`; each answers `{ok, state}` or `{ok: false,
reason}`). Only the frontmatter is rewritten, in PyYAML's style (same key order, comments in it
are dropped); the body is only touched to add, tick, edit or reorder task lines, and by an approved page edit (see below). Moving a session,
linking it to a task, starting and resuming change the unit state, not the file. An auto group becomes a unit file only when you give it content or a status (rename, park, ongoing, merge into it, preset, a rank above a unit; name it first to give it tasks, links or repos), not when a session starts in it or moves to it; a session can move to an auto group of its own repo, and to one of another repo only after the group is named. A unit with running sessions cannot be deleted or archived: end them or move them first (merging moves them; it archives the merged unit). `/units/unarchive` makes an archived unit active again at the bottom of the ranking. New units come from `unit_template=<file>` in the config or `--unit-template` (else a built-in body): copy `examples/unit.md` and point `unit_template` at it. The cockpit sets `name`, `parents`, `priority`, `status` and `repos` itself; every other frontmatter key of the template (`kind`, `tags`, your own) is copied with its value into the new unit, and the template's body is used with `{{ name }}` filled in. Without a template a new unit has no `kind` and no `tags`. The cockpit writes a comment line at the top of the frontmatter; older files with another comment, or none, are read as before and get the new line on their next write. The routes answer 404 without a folder.
On the page, Archive is in a unit card's ⋯ menu (it asks to confirm, and a refusal shows as "Not done: <reason>"); archived units are in a collapsed "Archived (n)" list after "Parked (n)", each with an Unarchive link.

**A unit's context.** A context unit is one piece of work as you group it, and its page is the
unit file's body: what the work is, where the rest of it is (repos, a team place, links, paths),
where learnings go, and its tasks as lines. Every session on the unit gets the page whole, as it is
in the file: no sections are cut out and nothing is cut short. What the page names (a repo, a link,
a folder) the session reads when the work needs it. A repo's `CLAUDE.md` says how the code works,
so don't repeat it on the page.

- **Links** are the Markdown links under the page's `## References` heading; the unit's card shows an
  icon for each (`https://` addresses and absolute paths). Links… in the ⋯ menu adds a line
  `- [label](address)` at the end of that section (and the section when there is none), and renames or
  removes such lines. A link in a sentence of yours shows its icon too, but only you change it. Links
  elsewhere on the page get no icon. So keep under References the places you go back to (the team
  place, repos you change, the channel, the live environment, the board), and put sources that only
  sessions need under `## Sources for sessions`, at the end of the page: sessions get the whole page,
  so they see both. `/cu:update` sorts new links this way and proposes at most 5 icons; the cockpit
  itself sets no limit. Ask a session for an icon, or add the link with Links…. Older files with `links` in the frontmatter are migrated when
  `cockpit web` starts and after every successful "Sync now": each link becomes such a line, unless
  its address is under References already, and the key goes; an entry that is no usable link stays.
- **Paths**: a link can also be a folder or file on the Mac (kind `path`): type an absolute path such
  as `/Users/me/notes` where you add a link.
  A click opens a folder in Finder and shows anything else (a file, an app) in its folder, so it
  never runs anything (`POST /units/links/open`: only a path the unit lists that exists inside
  your home folder).
- **Tasks** are lines on the page (`- [ ] ...`), not documents. Older task lines that end in a link
  to a task document (`[doc](<slug>/<name>.md)`) are plain text now: the link is part of the task's
  text, and the cockpit no longer creates or reads those documents (`doc_template` is gone from the
  config).
- **An archived unit** (`status: archived`: done, kept as a reference) is not handed to a session: its page is a source now. It is not on the board; `POST /units/archive` and `/units/unarchive` (below) switch it.
- **The page changes only with the owner's approval.** A session proposes a change; you approve
  the wording in the session; then the session applies it with `POST /session/page/edit` (below).

**Presets per unit.** A unit lists the presets it starts sessions from with `presets: [shop, "web-shop --yolo"]`
(a preset's name, or its label when it has none). `GET /presets?unit=<key>` adds `unit: {key, presets,
other, launch, repos}` to the answer: the unit's presets first, in its order, then the rest, the unit's
launch (the unit state's, or else a hand-written `launch:` key of the file, `{folders, flags}` or
`{cwd, args}`) as a suggestion that can be started from that unit,
and the unit's repos. A preset that starts exactly the unit's launch (the same folders, the same flags)
is listed first among the unit's presets instead of the suggestion. Every start for a unit writes its
folders (absolute) and flags to the unit's launch in the unit state, so the next one starts from there. So a running
session's launch, once started in a unit, stays startable there after that session ended. A launch
with an option that is neither a flag nor an absolute folder (`--model opus`; write `--model=opus`)
is not written.
`POST /sessions/new` takes `unit` (a group key; an auto group stays without a file: only its last launch is kept in the unit state), `task` (`{line, raw}`
of one of its open tasks) and `prompt` (the first message, at most 4000 characters). The unit and the
task are checked before anything opens; the session that shows up in the new pane or tab goes to the
unit (in the unit state) and is linked to the task. The prompt does not go into the typed
line (macOS cuts a line typed into a new tab at 1024 bytes): it is written to a private file in
`$TMPDIR/cc-cockpit-prompts/` that the shell reads and removes. Claude takes a first prompt that
starts with `/` as a slash command and drops one it does not know, so the form starts a task whose text
starts with `/` as `Task: <text>` (remove `Task: ` when the task is a command), and warns under any
prompt that starts with `/`. `POST /presets/save` with `unit` adds
the saved preset to the unit's `presets`.

**History and resume.** With a units folder, `cockpit web` keeps the history in
`session-history.json` in the state folder; `history=<file>` in the config or `--history <file>` (`~`
expanded) names another file (the old Python helper's `.cockpit-sessions.json` has the same format, so both
can write it, the last writer wins). It remembers the sessions it sees live: title, unit, how their launcher was started. It does so every 30
seconds, also while no page is open, and keeps them 14 days. Each unit group in `/state` then has
`recent: [{id, title, endedAt, task, resumable, confirmed, cache}]`, the ended sessions newest first, at most 8:
those the feed saw end for certain (`confirmed`: the container publishes to claude-docker's session
registry, and both its state file and its Claude process are gone) at once, others after 90 seconds
out of the feed. The launch shown is that of the session's current process: a resumed session is
looked up again. Every folder can be changed on resume, the first too: Claude Code finds the
conversation by its ID from any folder. `POST /sessions/resume {id}` opens a new tmux window or Ghostty tab with
`claude-docker <folders> <flags> -- --resume <id>`; the session goes back to its unit and task. A
session is resumable when its launcher was seen, else when its unit has a launch (its state's, or a hand-written `launch:`) or a preset
whose main folder is the session's repo. Folders must be inside your home folder. A session is
resumed at most once a minute.
`cache` is `{at, context, large, cost}`: when the prompt cache runs or ran out, the context, whether it
is 100k tokens or more, and the price of loading it again (null when unpriced); null when unknown. The
menus show the time left while it is warm, and for large cold sessions the size and price, dimmed and
last; their Resume form has **Start fresh** as its main button next to **Resume anyway**.

**Sync now.** `sync_command=<shell command>` in the config adds `sync` to `/state`
(`{running, lastRun, result, error, mr, next}`) and `POST /sync/now`, which runs the command with `sh -c`
and a 5 minute timeout. The last line of its output is the result; when that line is JSON
`{"result": "...", "mr": {"iid": 12, "url": "https://..."}}` the result and the merge request come
from it. There is no schedule (`next` is null): the command runs when you click.

**Sessions in containers.** `/cu:update` in a Claude session reads and changes the task list of that
session's unit through `GET /session/tasks?id=<session id>` and `POST /session/tasks/add`,
`/session/tasks/done`, `/session/tasks/update`. These routes refuse any request with an `Origin` header
(a browser always sends one, so no web page can call them) and accept the Host `host.docker.internal`
next to the local ones; the session must be live in the feed and in a unit with a file. Bodies and
limits: 20 tasks, 50 changes.

`GET /session/context?id=<session id>&cwd=<dir>` (same rules) is what a session knows of its unit:
`{ok, unit, slug, page, bytes, links, task, note}`. `page` is the unit file's body, whole (`bytes`
is its length); `links` are the links under References (`[]` when none); `task` is the open task the session
was started for (`{text, owner, waiting, due}`) or null. A session the feed does not list yet (it
asks at its very start) gets the unit and task of the one page start for the repo of `cwd`, else
the unit that claims that repo. A session in no unit, or in a repo several units claim, gets `unit:
null` and a `note` that says so; so does a session of an archived unit (`the context unit <name> is
archived`). With `&format=text` the answer is Markdown for Claude's context: the unit's name, the
task and the page as it is; empty when `unit` is null.

`GET /session/units` (same rules) is the read view of the units, as `cockpit units --json` prints it:
`{"version": 1, "units": [{slug, name, kind, status, ongoing, rank, repos, file, summary, tasks:
[{text, owner, waiting, due}]}]}`. Order is the page's: ongoing units, then active projects by
priority (`rank` 1, 2, ..., the "P1, P2" of the page; null for ongoing and parked units), then parked
units; archived units are left out. `kind`, `owner` and `waiting` are `""` when absent, `due` is null
without a deadline, `tasks` are the open tasks in file order, `file` is the absolute path of the
unit's page file (`<slug>/index.md`, or `<slug>.md` while not migrated) and `summary` is the first paragraph of the page after its `# heading` (at most about 300
characters; comments and "To fill in" placeholders skipped).

`POST /session/assign {id, unit: <slug>}` (same rules) puts a session in a unit, with the effect of
moving it there on the page. Only a session in no unit, or in the "Which unit?" group, may do it:
a session already in a unit (set on the page, or because exactly one active unit lists its repo)
stays there. It answers `{ok: true, unit}`, or `{ok: false, reason}` for an unknown, archived or
parked unit, a session in a unit, or a session the feed does not list yet. It never creates a unit.

`POST /session/page/edit {id, edits: [{old, new}]}` (same rules) applies a page change the owner
approved in the session: 1 to 20 edits, in order, to the unit file's body only, never the
frontmatter. Each `old` must occur exactly once in the body as it is at that edit; `old: ""` appends
`new` at the end after a blank line; `new: ""` removes `old`. The whole request is refused, and
nothing written, when an edit's `old` is missing or occurs more than once (the reason names the
edit's number), when `old` equals `new`, when `old` or `new` is over 16 KB or the result over
256 KB, when a text has a control character other than tab and newline, when an edit's text holds a
task line (`- [ ]`, `- [x]`: tasks are changed with `/session/tasks`), or when the unit is archived.
It answers `{ok: true, page, bytes}` with the new body, or `{ok: false, reason}`. The frontmatter
and the rest of the file stay byte for byte as they were.

**Commands for sessions: the `cu` plugin.** This repository is a Claude Code plugin marketplace with
two plugins, `cu` (in `plugins/cu/`) and the optional `cu-auto`. Install once; in claude-docker
containers do it inside one container, the plugin settings live in the shared volume:

```
/plugin install cu --marketplace jhoudijksbp/cc-cockpit
```

- `/cu:context` asks `/session/context` and gives Claude its unit's page whole, with the links and
  its task, and the rules a session works by: what it acts on and what is evidence, what it cannot
  reach from where it runs, and that the page changes only with your approval. A session in no unit
  gets one line and, when your prompt says what the work is, at most three units it may fit, from
  `/session/units`; it assigns one with `/session/assign` only when you pick it. To have it run by itself, add a line to your global `CLAUDE.md`,
  for example: "At the start of a session, run /cu:context if the cockpit is reachable."
- `/cu:update` proposes what to write back from the session: changes to the task list, changes to
  the unit's page, and items for a team place. Only the items you pick are sent.
- `/cu:discuss` lets two sessions, in any units or none, align on a question without you in between.
  Run `/cu:discuss author <topic>: <what to check>` in the one that owns the view and
  `/cu:discuss reviewer <topic>` in the other. They take turns in `~/.claude/discuss/<topic>/`, which
  claude-docker sessions share (not with `--ephemeral`), until the reviewer finds it good enough or
  they need you. The author then tells you the outcome. The folder stays; delete it when you like.

`/cu:context` and `/cu:update` try `$CC_COCKPIT_URL`, then port 47232 (the default), on `host.docker.internal` and then
`127.0.0.1`.

**Optional: the `cu-auto` plugin.** It loads the unit's context by itself at every start, resume,
`/clear` and compaction, so a command does not have to be run; install it like `cu`.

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
| "Cannot jump there: this session does not run in a tmux pane or a Ghostty tab I can find" | The session was started in another terminal, or its terminal is closed. |
| "Cannot jump there: more than one terminal..." | Two sessions started in the same seconds; switch by hand. |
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

# Design

## Context

What exists (observed 2026-12-04, Claude Code 2.1.330, claude-docker at 7c8348f):

- Every claude-docker container mounts the Docker volume `claude-code-home` at `/root/.claude`.
- Claude Code writes `/root/.claude/sessions/<pid>.json` per running session: `pid`,
  `sessionId`, `name`, `cwd`, `status` (`busy` | `waiting` | `idle`), `waitingFor`,
  `statusUpdatedAt`, `procStart` (process start time in clock ticks since boot), `pidDomain`
  (the container's PID namespace, `linux::pid:[<inode>]`). The file is removed on a clean exit;
  after a crash or a killed container it stays (three such files were found, one from September).
  The format is internal to Claude Code and undocumented.
- A container's hostname is its short container ID.
- claude-docker starts the agent container with `docker run --rm -it --init`, without a name or
  label, from the terminal the user runs it in.
- The Mac cannot read a Docker volume directly; only a container can.

## Goals / Non-Goals

**Goals:**
- Only Docker, tmux and claude-docker needed on the Mac; no Go, Python or Node.
- No change to claude-docker, to the sessions, or to the volume.

**Non-Goals:**
- Sessions that run directly on the Mac (not in claude-docker).
- Other terminals or multiplexers than tmux.

## Decisions

### D1. One Go binary, `cockpit`, with subcommands
`cockpit feed` (in the feed container, Linux), `cockpit inbox` (the TUI), `cockpit status` (one
line for the tmux status bar), `cockpit jump <session>`. Bubble Tea for the TUI.
Alternatives: Python + Textual (runtime and packages on the Mac), bash + fzf (limited
interface, hard to test). One language for feed and inbox shares the session model and its tests.

### D2. The feed: a small long-running container, read-only
```
docker run -d --name cc-cockpit-feed --restart unless-stopped \
  --read-only --cap-drop ALL --security-opt no-new-privileges \
  --pid=host --cgroupns=host \
  -v claude-code-home:/h:ro -p 127.0.0.1:47231:8080 cc-cockpit-feed
```
It reads `/h/sessions/*.json` once a second and serves the result on `GET /sessions` (JSON),
on localhost only. The inbox and the status bar ask it over HTTP.
It runs as the user's own UID (`--user $(id -u):$(id -g)`), not as `nobody`: Claude Code keeps
`sessions/` at mode 700, owned by that UID (claude-docker's `HOST_UID`). Found while building.
Alternatives: `docker exec` per refresh (100–200 ms each, every second); a stream on stdout
(the status bar is a separate short process that cannot attach to it); reading through a
session container (an exec into the agent's container, which the spec forbids).

### D3. Live or ended: match the process, not the file's age
With `--pid=host` the feed sees every process in the Docker VM. A session is live when some
process has the same start time (`/proc/<p>/stat` field 22 equals `procStart`, the same kernel
clock) and its innermost PID (`NSpid` in `/proc/<p>/status`) equals `pid`. That process's
`/proc/<p>/cgroup` names its container ID. All three files are readable without extra
capabilities. Verified in a claude-docker container on 2026-12-04: `procStart` equals field 22
of the session's own `/proc/<pid>/stat`, and `NSpid` ends with `pid`.
Verified on the user's Mac on 2026-12-04 (Docker Desktop, engine 29.9.3, linux/arm64) with
`scripts/probe.sh`: about 200 processes visible, every live session matched to its own container
ID from its cgroup, every leftover state file reported as not live.
The feed knows it sees beyond its own container when it is not PID 1 in the tree it reads: it
is started without `--init`, so in a PID namespace of its own it would be PID 1.
Alternatives: age of `updatedAt` (an idle session can sit for hours, so it would be guessed);
`docker ps` plus workspace (two sessions on one repository cannot be told apart).
**Fallback** if `--pid=host` or the cgroup path does not work on the user's Docker: report every
session as "liveness unknown" (spec), hide files older than 7 days, and take the container ID
from a `SessionStart` hook in a later change.

### D4. Jump: from tmux pane to container
1. `tmux list-panes -a` gives each pane's TTY.
2. `ps -t <tty>` on the Mac finds the `docker run --rm -it --init` process in that pane and its
   start time.
3. `docker ps` / `docker inspect` give each container's ID and creation time.
4. A container belongs to the pane whose `docker run` started at most 10 s before the container
   was created; the feed (D3) links the container to the session.
When two panes match one container, the inbox reports that it cannot jump rather than guessing.
Verified on the user's Mac on 2026-12-04 with `scripts/probe.sh`: the pane's `docker run`
started at 13:36:53 (from `etime`), its container was created at 13:36:54; a session started
outside tmux matched no pane.
Alternatives: the terminal title (Claude Code overwrites it); a label with the TTY on the
container, set by claude-docker (the cleanest; a later upstream proposal, not required here).

### D5. Priority store on the host
`~/.config/cc-cockpit/priorities.json`, keyed by session ID, written atomically
(temp file + rename). A session ID survives `--resume`, so the priority does too.

### D6. tmux integration through one sourced file
The install script writes `~/.config/cc-cockpit/tmux.conf` and adds one marked line,
`source-file ~/.config/cc-cockpit/tmux.conf # cc-cockpit`, at the end of the tmux configuration
file tmux loads last. tmux loads `~/.tmux.conf`, then `$XDG_CONFIG_HOME/tmux/tmux.conf`, then
`~/.config/tmux/tmux.conf`, each that exists; a later file that sets `status-right` (a theme)
would otherwise undo the segment. This happened on the user's Mac on 2026-12-04: the line was in
`~/.tmux.conf`, the theme in `~/.config/tmux/tmux.conf`. `run` (TPM) in a config file finishes
before the next line (checked with tmux 3.6), so the end of the file also comes after the
plugins. An install moves the line out of any other of those files; the shared logic is
`scripts/tmuxconf.sh`. After installing, a running tmux loads only cc-cockpit's own file. That file binds
`prefix i` to `display-popup -E -w 90% -h 70% cockpit inbox` (this replaces tmux's default
`prefix i`, window info; uninstall puts it back), appends `#(cockpit status)` to `status-right`
only when it is not there yet (so reloading tmux does not add it twice), and sets
`status-interval 5`. The inbox window is a command (`cockpit window`), not a key: `prefix I`
is taken by the tmux plugin manager. Commands use the binary's full path, since tmux's PATH
may lack `~/.local/bin`. `cockpit status` uses a 300 ms timeout and
prints `⚑ ?` when the feed does not answer, so tmux never hangs.

### D7. Build with Docker only
A multi-stage `Dockerfile`: stage `build` compiles with the official Go image; target `feed` is
a `scratch` image with the Linux binary; target `bin` exports the macOS binary with
`docker build --target bin --output type=local,dest=./bin`. The Mac needs no Go. Requires
BuildKit (default in Docker Desktop; Colima: see claude-docker's installation notes).

## Risks / Trade-offs

- [Claude Code changes its session file format] → tolerant parsing: unknown fields ignored,
  missing fields shown as "?", the session is still listed; tests on fixtures of the observed format.
- [`--pid=host` shows the feed every process in the Docker VM] → the feed is read-only, has no
  capabilities, sends nothing anywhere and serves only on 127.0.0.1; it reads `stat`, `status`
  and `cgroup` only.
- [The cgroup path differs between Docker Desktop, Colima and OrbStack] → task 1 probes the
  user's setup first; fallback in D3.
- [Two claude-docker starts in the same second in different panes] → the jump says it cannot
  decide; the list still works.
- [Port 47231 taken] → configurable in `~/.config/cc-cockpit/config`.

## Migration Plan

New install, nothing to migrate. Rollback: `uninstall.sh`.

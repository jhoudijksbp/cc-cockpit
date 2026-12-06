# cc-cockpit — plan

Date: 2026-12-04. Goal: drive more Claude Code sessions in
parallel with less context switching. claude-docker stays the way sessions run.

## Decisions (2026-12-04)

- Terminal: Ghostty + tmux on the Mac host. Every session is a tmux window.
- Inbox: a fixed tmux pane that is always visible, plus a macOS notification when a P1 session waits.
- Priority: set in the inbox with a key (1/2/3), stored by the inbox per sessionId. Nothing
  changes inside the containers.
- Code: a new private repo `cc-cockpit`. Generic parts may go upstream to claude-docker later.

## What already exists (found 2026-12-04)

- All claude-docker containers share the Docker volume `claude-code-home` (`/root/.claude`).
- Claude Code 2.1.330 keeps one file per session in `/root/.claude/sessions/<pid>.json`, with
  `sessionId`, `name`, `cwd`, `status` (`busy` | `waiting` | `idle`), `waitingFor`
  (e.g. "input needed"), `statusUpdatedAt`, `pidDomain`.
- Files of ended sessions can linger: detect stale ones (pidDomain/procStart, age).
- claude-docker copies `~/.claude/settings.docker.json` into each container, so hooks
  defined there run inside every container and can write to the shared volume.
- Each container has its own `/tmp`, so Claude's peer messaging (`/tmp/cc-socks`) does not
  reach across containers.

## Layers

1. **Feed**: read the session files (and the hook files of layer 3) from the volume, from the
   host. Idea: one long-running container with `-v claude-code-home:/h:ro` that prints JSON
   lines to stdout when something changes; the inbox reads that stream. No polling via
   `docker exec`.
2. **Inbox (TUI)**: sort by priority, then by how long the session has waited. Colours: waiting
   on me / done / busy. Enter = `tmux select-window` on the window of that session. Keys
   1/2/3 = priority. P1 waiting -> macOS notification (osascript or terminal-notifier).
3. **Hooks** in `settings.docker.json` (`Notification`, `Stop`, maybe `UserPromptSubmit`): write
   one line of context per session (what it asks, the last task) to
   `/root/.claude/cockpit/<sessionId>.json`. The repo holds the hooks; an install script
   run by hand on the Mac merges them into `~/.claude/settings.docker.json`.
4. **Launcher**: `cc <preset>` (for example `cc shop` = webshop with `--gh`) opens a tmux
   window named after the preset and starts claude-docker in it, with a plain shell pane next to
   it for the AWS CLI. Mapping tmux window <-> session: by window name and the workspace (`cwd`).

## Later

- A director session: share `/tmp/cc-socks` between containers (claude-docker change) so one
  session can message the others. Experiment first.
- Sessions that need no watching: `/steward` for PRs, `/loop`.
- A limit on work in progress: for example at most 2 P1 sessions.

## Open for the build session

- Language of the inbox: zero-dependency (bash + jq + fzf), Python (Textual) or Go (one binary).
- Which hooks give the best one-line context.
- Matching a session to its tmux window when two windows share a workspace.

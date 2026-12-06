# Tasks

## 1. Probe the Mac first (decides D3 and D4)

- [x] 1.1 Write `scripts/probe.sh`: read-only; shows Docker runtime and version, whether a
  `--pid=host --cgroupns=host` container with the volume read-only can match each session file to
  a live process and container (D3), and per tmux pane its TTY, the `docker run` start time and
  the matching container (D4). Prints no environment, tokens or file contents beyond the
  session fields of D3. Verify: `shellcheck scripts/probe.sh` passes and a dry run here shows
  the D3 part working on fixtures.
- [x] 1.2 (Mac) Run `sh scripts/probe.sh` with at least two claude-docker sessions in tmux
  panes and paste the output. Verify: each live session shows its container and pane; record in
  design.md whether D3/D4 hold or the fallback applies.

## 2. Repository skeleton

- [x] 2.1 Add `go.mod`, `cmd/cockpit/main.go` with the subcommands of D1 (stubs), `.gitignore`,
  and the multi-stage `Dockerfile` of D7. Verify: `go build ./...` and `go vet ./...` pass here.

## 3. Feed (session-feed)

- [x] 3.1 Parse session files tolerantly into a session model. Verify: unit tests on fixtures
  of the observed format, including missing and unknown fields.
- [x] 3.2 Liveness and container ID from a procfs root (D3), with the root injectable for tests.
  Verify: tests with a fake `/proc` cover live, killed container, PID reuse with another start
  time, and "liveness unknown".
- [x] 3.3 `cockpit feed`: poll every second, serve `GET /sessions`, never write. Verify: test
  that a state change is served within 2 s; the volume is opened read-only.

## 4. Priority and order (session-priority, inbox)

- [x] 4.1 Priority store (D5), default P2, atomic writes. Verify: tests for default, set,
  restart and a resumed session ID.
- [x] 4.2 Ordering: state group, then priority, then time in state. Verify: table tests with
  the scenarios of the inbox spec.

## 5. Inbox TUI and status line (inbox)

- [x] 5.1 `cockpit inbox`: rows as specified, live refresh, cursor stays on its session, keys
  `1/2/3`, `q`/Escape. Verify: model tests drive key presses and state changes.
- [x] 5.2 `cockpit status`: one line with count and P1 count, empty when nothing waits, `⚑ ?`
  after a 300 ms timeout. Verify: tests with a fake feed for each case.

- [x] 5.3 Added after the first try on the Mac (2026-12-04): an idle session is "your turn"
  (bold yellow) and counts in the status bar next to "waiting" (red), as two separate counts;
  the cursor is a `›` marker. The list has two sections, "Needs you" (waiting, your turn) and
  "Agents at work" (busy). Verify: tests for the spec scenarios "Idle session", "Waiting and
  idle sessions", "A session starts working" and "Nothing needs the user", and a cursor test.

## 6. Jump (inbox)

- [x] 6.1 Pane-to-container mapping (D4) behind small adapters for tmux, `ps` and docker.
  Verify: tests with recorded outputs cover a match, no match and two candidates.
- [x] 6.2 `cockpit jump` and Enter in the inbox: switch window and pane, close the popup;
  message when it cannot. Verify: test that the right tmux command is built.

## 7. Install, uninstall and README (installation)

- [x] 7.1 `install.sh`: prerequisite checks with install hints, build via Docker (D7), binary to
  `~/.local/bin`, feed container started, tmux file and one marked line with backup, idempotent.
  Verify: `shellcheck` passes; tests on a temporary HOME show the marked line once after two runs
  and a backup of an existing `~/.tmux.conf`.
- [x] 7.2 `uninstall.sh`: removes what install added, keeps priorities unless `--purge`.
  Verify: test on a temporary HOME leaves `~/.tmux.conf` byte-identical to before install.
- [x] 7.3 README: prerequisites, install, keys, uninstall, troubleshooting ("inbox empty").
  Verify: every command in it is one the scripts or binary provide.
- [x] 7.4 (Mac) Run `./install.sh`, reload tmux, and check the installation scenarios. Verify:
  status bar and `prefix i` work; a second `./install.sh` changes nothing.

## 8. End to end (Mac)

- [x] 8.1 (Mac) With three sessions in tmux: one waiting, one busy, one idle. Check every
  scenario of the inbox and session-priority specs, then kill one container and see it leave the
  list within 2 s. Verify: a checklist with the result per scenario.
- [x] 8.2 (Mac) Run `./uninstall.sh`. Verify: the uninstall scenario holds.

## Workflow follow-up

- Archive the change once 8.1 and 8.2 pass.
- Next changes: hooks with context per session, notifications, the `cc` launcher.

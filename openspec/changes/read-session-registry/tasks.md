# Tasks

## 1. Registry (session-feed)

- [x] 1.1 `session.ReadRegistry`: state files per container, heartbeat at most 10 s old, a missing
  registry is no error, `.heartbeat.json` is no state file. Verify: session test with a fresh, a
  stale, a missing heartbeat, and a container without sessions.
- [x] 1.2 The feed reads both directories; registry files match only processes of their own
  container, and registry containers' processes no file in `sessions/`. Verify: feed test with two
  containers whose Claude has PID 42, each with its own state, and an old file in `sessions/`
  (fails without the per-container match).
- [x] 1.3 No `sessions/` but a registry: no error. Verify: feed test.
- [x] 1.4 `-registry` flag; `--print-owner` prefers the registry's owner.
- [x] 1.5 Forged heartbeats (as claude-docker merged #313): a `ts` that is no plain integer or lies
  over 5 s in the future counts as none. Only regular files are read, opened without blocking, so
  a FIFO cannot stop the feed. Verify: session test with a future, a fractional and a string
  `ts`, one within the skew, and a FIFO as heartbeat and as state file.
- [x] 1.6 Registry directories are read only when named as a 12-hex container hostname, and matched
  to a container by exact ID prefix, not `HasPrefix` on any name. Verify: session test with planted
  names (`a`, `dev`, upper case, 13 characters); feed test with a planted `a/` holding a forged copy
  of a real record (fails with the prefix match).

## 2. On the Mac

- [ ] 2.1 (Mac) With claude-docker from #313 and a rebuilt image, run `./install.sh`, start two
  sessions from the same preset, and check that the inbox shows both with their own state.
- [ ] 2.2 (Mac) With claude-docker before #313, check that the inbox works as before.

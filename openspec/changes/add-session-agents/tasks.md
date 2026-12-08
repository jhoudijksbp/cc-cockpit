# Tasks

## 1. Agents of a session (session-agents)

- [x] 1.1 `internal/agents`: subagents from `subagents/*.meta.json` (running, or finished in the
  last ten minutes; silent for 24 hours is hidden) and teammates from `teams/*/config.json`,
  cached by mtime. Verify: tests per status and age, bad and missing files, and that no message
  text ends up in the result.
- [x] 1.2 Team fallback by working directory with the rules of A2, including the process start.
  Verify: table tests for one team, two teams, an old config, another cwd, shared cwd, a team led
  by another live session, a stale team of an earlier session, a continued session that started
  before its team, and no known start.
- [x] 1.3 Teammate transcripts: an empty identity is read again when the file changes. Verify:
  test where the name appears after the first read.
- [x] 1.4 Age checks use the injected time. Verify: test that `End` forgets by the given `now`.

## 2. Feed (session-agents)

- [x] 2.1 `--teams` flag, `Session.Agents`, `Reader.Path` and attaching agents after the stats
  are applied. Verify: feed test with a lead, a subagent and a teammate, no `agents` key for a
  session without any, and no teammates without a teams folder.

## 3. Install and README

- [x] 3.1 `install.sh`: no change, the volume is mounted whole at `/h`. Verify: `/h/teams` is
  inside that mount.
- [x] 3.2 README: a short section on agents and `--teams`. Verify: the flag and default match
  `cockpit feed -h`.

# Tasks

Depends on `read-session-registry` (branch `feed-sessions-registry`) for tasks 1 and 3.

## 1. Current launch per process

- [ ] 1.1 Key the launch lookup on session ID plus PID/`procStart`. A new process of a known
  session is looked up again, and its launch replaces the one in the history. Clear
  `s.ext.launch` entries of processes that are gone. Verify: web test where a session is seen with
  launch A, ends, comes back with the same ID in a new process with launch B, and the Restart
  data shows B (fails today).

## 2. Drop the first-folder lock

- [ ] 2.1 `resume`: remove the check that the first folder equals the known one. Verify: a resume
  with a different first folder opens with those folders.
- [ ] 2.2 `cockpit.js`: drop `d.resume.locked` and the "where the conversation lives" row, so every
  folder is editable. Verify headless (Chromium + CDP).
- [ ] 2.3 Before merging, check once with an interactive (not `-p`) `claude-docker <other folder> --
  --resume <id>` that the conversation resumes and keeps its transcript file.

## 3. Resume right after closing

- [ ] 3.1 The feed/history tells "ended (confirmed)" from "not listed". Confirmed means the
  container publishes to the registry, the state file is gone or its `procStart` differs, and no
  Claude process for the session is left.
- [ ] 3.2 `EndedIn` and `StartResume` skip `EndedAfter` for confirmed endings and keep it otherwise.
  Verify: history test where a confirmed ending is listed and resumable at once, an unconfirmed
  one still waits 90 s, and `ResumeGuard` still applies.

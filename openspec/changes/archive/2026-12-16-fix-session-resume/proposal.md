# Proposal

## Why

Restarting "Shared brain knowledge bases" (session `97401a87-7450-4588-b9be-7784a466f400`, unit
Shared Brains concept development) from the cockpit on 2026-12-15 went wrong in three ways:

1. **The Restart dialog offers an old launch.** It proposed `~/git-work/GMT/geldmaat-gatekeeper
   ~/git-work/ai-wingman --yolo --glab`. The session was actually running with
   ta-application-assessment as its first folder and without ai-wingman (`sessions/383.json`:
   `cwd /workspaces/ta-application-assessment`, derived name `ta-application-assessment-d8`).
   Cause: `lookupLaunches` (`internal/web/sessions_units.go`) records a launch once per session
   ID. A launch already in the history blocks a new lookup, and the in-memory `s.ext.launch`
   cache is never cleared. A resume keeps the session ID, so every later process of the
   conversation shows the launch of the first process the cockpit saw.
2. **The first-folder lock is based on a wrong assumption.** The dialog and `resume` treat the
   first folder as "where the conversation lives" and refuse to change it. Claude Code 2.1.322
   finds the conversation by its ID in any project folder of the shared `~/.claude`. Evidence:
   this conversation lives in `projects/-workspaces-geldmaat-gatekeeper/` and was resumed from
   ta-application-assessment (Nov 30, Dec 11, Dec 15) and ai-wingman (Dec 11). Every resume
   appended to that same file. A `claude -p` test showed the same: a session started in folder A
   was resumed from folder B, kept its history and ID, and its transcript stayed in A. The lock
   only blocks valid restarts, and it locks the wrong folder when the recorded launch is stale.
3. **A closed session can't be resumed right away.** Recent sessions hides it for `EndedAfter`
   (90 s, `internal/history/history.go`), and `StartResume` refuses it during that time. The wait
   exists because the feed used to drop live sessions briefly. Resuming a session that is still
   running would put two processes on one conversation. The registry (change
   `read-session-registry`) now shows when a session has really ended.

## What Changes

- The launch is looked up again for each new process of a session (keyed by session ID plus the
  state file's PID and `procStart`), and it replaces the one recorded in the history. The Restart
  dialog and Recent sessions show what the session runs with now.
- The first-folder lock goes: no `locked` row in the dialog
  (`internal/web/static/cockpit.js`, "where the conversation lives"), and no first-folder check in
  `resume`. The dialog prefills the current launch, and every folder can be changed.
- A session whose end is confirmed through the registry skips the `EndedAfter` wait. That means
  its container still publishes, its state file is gone or its `procStart` no longer matches, and
  no Claude process for it is left. It shows in Recent sessions and can be resumed at once. The
  90 s wait stays for sessions the cockpit can't confirm that way. `ResumeGuard` stays.

Out of scope: where Claude Code stores transcripts; claude-docker's own resume guard (#313).

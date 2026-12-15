# Proposal

## Why

claude-docker PR #313 (schubergphilis/claude-docker) gives each container its own
`~/.claude/sessions` (a tmpfs), because PIDs collide across containers in the shared directory.
It publishes copies of the live state files to `~/.claude/sessions.d/<container-id>/` instead,
with a `.heartbeat.json`. Once it merges and the image is rebuilt, the feed, which reads only
`sessions/`, sees no new session there and the inbox empties. This change lands first so that
nothing breaks when it does.

## What Changes

- The feed also reads `sessions.d/*/*.json` (flag `-registry`, default `/h/sessions.d`; `install.sh`
  already mounts the whole volume at `/h`). A directory whose heartbeat is missing or more than
  10 seconds old is skipped, as claude-docker's docs ask of readers; so is one whose `ts` is not a
  plain integer or lies in the future, since any session can write it. Only regular files are
  read, without blocking: a FIFO planted in the volume cannot stop the feed.
- A state file from the registry is matched only to the Claude processes of its own container:
  the directory name must be a 12-hex container hostname and equal the first 12 characters of
  the container's ID, so a directory another session plants (`sessions.d/a/`) is not read.
  The processes of a container that publishes to the registry are never matched to a file in
  `sessions/`: one left there is from before the registry. Two containers whose Claude has the
  same PID are then two sessions with their own state files, not one shared file.
- A missing `sessions/` is no error when `sessions.d/` exists.
- `cockpit feed --print-owner` gives the owner of `sessions.d/` when it exists (created by the
  session user; `sessions/` may then be only the tmpfs mount point, created as root).

Out of scope: anything in claude-docker; containers started with a custom hostname (their registry
directory is not the 12-hex ID prefix, so the feed does not read it; claude-docker never sets one); the resume guard of #313; containers on an older image
under the new `run.sh` (they publish nothing, and the feed shows them only from their process and
transcript, as for any session without a state file).

## Capabilities

### Modified Capabilities

- `session-feed`: sessions are read from the registry too, per container.

## Impact

- `internal/session`: `ReadRegistry`, `File.Container`; `ReadDir` skips dot files.
- `internal/feed`: `Feed.RegistryDir`; `Shared` matches per container.
- `cmd/cockpit`: `-registry`, and `--print-owner` prefers it.
- With claude-docker before #313 there is no `sessions.d/`, and the feed works as before.

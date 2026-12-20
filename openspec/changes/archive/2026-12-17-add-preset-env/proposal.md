# Proposal

## Why

A session started with `--gh` gets GitHub only when the user's shell has a token. When that
token is short-lived and comes from a helper (`GH_TOKEN=$(some-tool token org)`), the user has to
export it by hand before every start, and different repositories need tokens for different
organisations. Forgetting it means a session without GitHub, and the only fix is to leave Claude
Code, export the token and start again.

## What Changes

- The presets file takes optional `env` lines: `env * NAME=value` for all presets,
  `env <preset> NAME=value` for one, which replaces a `*` variable of the same name.
- The value is shell code, typed as written before `claude-docker` in the new window, so a
  `$(...)` runs fresh at every start and the window shows which command produced the token,
  never the token itself. The assignment holds for that command only.
- An `env` line for a preset that is not in the file is reported like any other bad line.
- No `env` lines: everything works as before. Nothing is required.

claude-docker needs no change: with `--gh` it takes `GH_TOKEN` from its environment before
`gh auth token`, and hands it only to its auth-proxy sidecar.

Out of scope: refreshing a token during a session. claude-docker writes the token into the
sidecar's configuration at the start; a session that outlives its token loses GitHub. That
needs an upstream change in claude-docker.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `session-launch`: presets can set variables for claude-docker.

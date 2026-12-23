# Proposal

## Why

Sometimes the work in one session needs the view of another, often on another unit. Today the owner
mounts the same folder in both and types the same instructions into each: discuss here, watch for
the answer, continue until good enough.

## What Changes

- New command `/cu:discuss author|reviewer <topic>` in the `cu` plugin (0.4.0). Two sessions take
  turns in `~/.claude/discuss/<topic>/`, which claude-docker sessions share already, until the
  reviewer finds the author's view good enough or they need the owner.

Not changed: the cockpit. The owner still starts the command in both sessions.

## Capabilities

### Modified Capabilities

- `unit-context`: the commands for sessions.

## Impact

`plugins/cu`, the marketplace description, the README.

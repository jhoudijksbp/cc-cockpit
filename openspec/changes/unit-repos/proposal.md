# Proposal

## Why

A unit's `repos` decide which sessions land in it. They could only be changed by naming or merging a
repo's group, which needs a running session there, or by editing the frontmatter by hand.

## What Changes

- "Repos…" in the ⋯ menu of a unit lists its repos, to add and remove. Known repos (from running
  sessions, presets and suggestions) are offered; any folder name can be typed.
- A repo may be in more than one unit; the dialog says so and what it means for its sessions.
- New routes `POST /units/repos/add` and `/units/repos/remove` (`{key, repo}`); `/state` has `repos` per unit.

## Capabilities

### Modified Capabilities

- `units-view`: managing the repos of a unit.

## Impact

`internal/units`, `internal/web`, the README.

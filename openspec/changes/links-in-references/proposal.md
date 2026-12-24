# Proposal

## Why

A unit's sources were in two lists: `links` in the frontmatter, which the cockpit shows as icons and
changes, and the References section of the page, which sessions read and write. A source added in one
was missing from the other.

## What Changes

- The Markdown links under `## References` are the unit's links. The frontmatter `links` is gone;
  existing ones move to that section at start and after a sync.
- Links… writes there: it adds, renames and removes list items that hold a link and nothing else. A
  link in a sentence is shown, not changed.
- **BREAKING**: a link can no longer be added to an automatic group; name the group first, as for
  tasks and repos. A `kind` set by hand is gone: the address decides.
- `/cu:update` (cu 0.4.1) proposes a new source as such a line.

## Capabilities

### Modified Capabilities

- `units-view`: where links are, and what the cockpit writes.
- `unit-context`: the links a session gets.

## Impact

`internal/units`, `internal/web`, the `cu` plugin, the README. Anything else that reads the
frontmatter `links` of unit files has to read the page instead.

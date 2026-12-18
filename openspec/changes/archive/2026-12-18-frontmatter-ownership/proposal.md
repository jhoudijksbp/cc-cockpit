# Proposal

## Why

The cockpit is a reusable tool, but a new unit got `kind: task` and `tags: [context-unit]` written
in by the code, and the template default pointed at one person's knowledge base layout. Those are
the owner's conventions. The header comment and a few page texts also still called the server "the
helper", which is retired.

## What Changes

- A new unit gets `name`, `parents`, `priority`, `status` and `repos` from the cockpit. Every other
  frontmatter key of the template (`kind`, `tags`, own keys) is copied with its value. Without a
  template, a new unit has no `kind` and no `tags`.
- The template is `unit_template` or `--unit-template`, else the built-in body. The
  `templates/unit.md` fallback two folders above the units folder is removed.
- `examples/unit.md`: a generic template to copy.
- The frontmatter comment reads `# Written by cockpit web; ...`. Files with the old comment or none
  are still read; each gets the new comment on its next write.
- Page texts and README say "the cockpit" for the current server.

## Out of scope

Reading `kind` and showing it on the page stays as it is.

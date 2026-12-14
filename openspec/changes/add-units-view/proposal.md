# Proposal

## Why

Some users group their work in context units: Markdown files that say which repositories and
sessions belong to a piece of work, its priority by position, and its open tasks. The web page
should show sessions that way for them, without anyone who doesn't use units ever seeing or
configuring it.

## What Changes

- `units=<dir>` in `~/.config/cc-cockpit/config` (or `cockpit web --units <dir>`) points at a
  folder of unit files. Without it nothing changes.
- With it, `/state` carries a `units` view: unit groups by position, their sessions, open tasks
  and links; "Which unit?" for a repository in several units; automatic groups for repositories
  in none; parked units apart; Needs you ordered by unit position.
- The page gets a toggle between "Context units" and "Presets", remembered per browser. It is a
  display choice: sessions keep belonging to their unit either way.
- Read-only: nothing writes unit files in this change (writes come later).

## Capabilities

### New Capabilities

- `units-view`: reading context units and showing sessions by unit on the page.

### Modified Capabilities

None.

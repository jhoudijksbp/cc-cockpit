# Proposal

## Why

A running session keeps the page of its old unit when it is moved to another one. Nothing on the
page said so: most moves showed no notice at all.

## What Changes

- Every move of a session to a unit (Move to…, a parked unit, a new unit, linking it to a task of
  another unit) shows a notice that names the unit and says to run `/cu:context` in the session.
  A move to an automatic group, which has no page, only names the group.

## Capabilities

### Modified Capabilities

- `units-view`: the notice after a move.

## Impact

`internal/web/static/cockpit.js`.

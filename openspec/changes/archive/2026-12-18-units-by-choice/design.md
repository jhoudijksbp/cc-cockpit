# Design

## D1. The call sites of `materialise`

`(*Edit).materialise(key, name)` is the one place an automatic group becomes a file. Each call site
decides whether the owner made a choice.

| Site | Before | After | Why |
|---|---|---|---|
| `opOrder` | a file for every group in the list | a file only for an automatic group above the last unit | ranking one is a choice; a drag of a unit says nothing about the automatic groups below, which list after all units anyway |
| `opRename` | file | file | a name is content |
| `opMerge` (target) | file | file | content joins it (`repos`) |
| `opMerge` (automatic source) | repo moves; state entry stays | repo moves; the group's state entry is dropped | the repo is the unit's now; the key would never be read again |
| `opPark` | file | file | a status |
| `opOngoing` | file | file | a status |
| `opLinkAdd` | file | file | content |
| `opStart` (`session_ops.go`) | file, `Rekey`, `Slug` set | no file, no `Rekey`, `Slug` empty; launch kept in the state under `repo:<name>` | a start is no choice |
| `opAddPreset` | file, `Rekey` | file, `Rekey` | a preset is content |
| `opMove` to an automatic group | file, session pinned | no file; the pin and task link of the session are dropped; refused for a session of another repo | a move is no choice |
| `opMove` with `toNew` | `create` | `create` | the name is the choice |
| `opMove` to a unit | file exists | unchanged (a parked unit is unparked) | — |
| `opClaim` | never created a file (needs one: "unknown unit") | unchanged | the web only claims when `PrepareStart` returned a slug, now only for units |
| `opLinkSession`, `taskUnit` (tasks) | refuse a group without a file | unchanged | tasks need a file |
| `opDelete` | unit with a file only | also refused with running sessions | see D3 |

## D2. A session in an automatic group without a pin

`Compute` puts a session in the automatic group `repo:<r>` when no unit lists it in `sessions` and
no active unit claims its repo `r`. So:

- **Start**: the new session needs no pin when its folder is in the repo `r` of the group. A start
  in a group from a folder of another repo now shows in that repo's group (before, the pin kept it
  in the started group). It is not refused: the dialog lets the owner pick any folder.
- **Move to the group of the session's own repo**: unpin and unlink the session in the state
  (`unassignSession`), then the grouping shows it there. A group exists only while it has a
  session, and no active unit claims its repo, otherwise it would not be listed.
- **Move to the group of another repo**: needs a pin, which only a unit has. Options were a silent
  file (the bug), moving to the session's own group (surprising) or a refusal. Refused: "give the
  group a name first to make it a context unit".
- The group of sessions outside `/workspaces` (`repo:`) cannot be targeted, as before.

`opCtx` gets `repos` (session ID → repo, from the feed) for this.

## D3. Delete

`opDelete` counts the live sessions of the unit in `opCtx.res` (the groups and the parked groups,
the grouping the write started from, as `opPark` uses it) and refuses when there is one. Merge stays the way to retire a unit with sessions: it moves them.

## D4. The state of an automatic group

The launch of a start in an automatic group is kept in `unit-state.json` under `repo:<name>`.
`State.clean` and reading keep the entry (they never filter by key). `materialise` moves the entry
to the new slug when the group gets a file, as `Rekey` moves the session history. The page's launch
suggestion (`unitPresets`, `unitLaunchIs`) reads it through `Store.LaunchOf(key)`.

## Risks

- A start from an automatic group with a folder in another repo no longer stays in that group.
- A reorder that only moves automatic groups among themselves persists nothing; they list
  alphabetically anyway.

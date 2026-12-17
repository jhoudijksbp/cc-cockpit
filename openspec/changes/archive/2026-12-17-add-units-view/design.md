# Design

## U1. The rules are the existing helper's
The grouping, ranks and task syntax are a port of the Python helper that serves the same view
today, so both agree while they run side by side: a session belongs to the unit that lists its
ID, else to the one active unit that lists its repository, else to an automatic group of its
repository; a repository in more than one active unit goes to "Which unit?". Ongoing units and
"Which unit?" have no rank; P1, P2… count the other groups in order.

## U2. YAML through gopkg.in/yaml.v3
Unit frontmatter is real YAML (flow and block lists, comments, maps for `task_sessions` and
`links`). A hand-written subset parser would drift; yaml.v3 is the standard choice and the
module's first non-UI dependency.

## U3. Read on every /state
A units folder holds tens of small files; reading them per request (every 2 s per open page)
costs little and needs no cache invalidation.

## U4. Links to unit pages are the host's business
The page links a unit's name only when the mount says where unit pages live
(`data-units-base`). Standalone, names are plain text.

## U5. Hiding kinds is generic
A host can hide units of some kinds (for example for screen sharing) with `data-hide-kinds` on
the mount; the page re-renders when it changes. The page knows nothing of the host's reasons.

## U6. Not in this change
Ended sessions to resume (the helper's session history) and every write (tasks, order, rename,
merge, park, presets per unit).

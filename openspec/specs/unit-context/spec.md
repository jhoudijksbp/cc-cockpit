# unit-context Specification

## Purpose

A session gets its context unit's page whole from `cockpit web`, and an approved page change is written back through the cockpit. Defines what a context unit hands to a session and how its page is edited.

## Requirements

### Requirement: The page is the unit file's body
A unit's page SHALL be the body of its file, everything after the frontmatter, as it is. The server
SHALL NOT split it into sections, and SHALL NOT keep documents per task: a task is a line on the
page. A task line that ends in a Markdown link SHALL have that link as part of its text.

#### Scenario: The body is the page
- **GIVEN** a unit file whose body has the headings `## Instructions`, `## Open tasks` and `## References`
- **WHEN** the unit is read
- **THEN** its page is the whole body, and the tasks are still read from it

#### Scenario: A link at the end of a task line
- **GIVEN** the task line `- [ ] Fix it [doc](shop/fix-it.md)`
- **WHEN** the page asks for the state
- **THEN** the task's text is "Fix it [doc](shop/fix-it.md)" and the state has no document for it

### Requirement: Path references
A unit's `links` SHALL accept the kind `path`: an absolute folder or file on the Mac. The page
SHALL show it like other links and SHALL open it in Finder when it is clicked. The server SHALL
open only an absolute path inside the user's home folder that exists and that the unit lists, and
SHALL refuse anything else with a reason.

#### Scenario: Open a repo folder
- **GIVEN** a unit link of kind `path` to a folder in the user's home that exists
- **WHEN** the user clicks it on the page
- **THEN** the folder opens in Finder

#### Scenario: A path outside home
- **GIVEN** a link of kind `path` to `/etc`
- **WHEN** the page asks to open it
- **THEN** the server refuses it and nothing opens

### Requirement: Context for a session
`GET /session/context?id=<session>&cwd=<dir>` SHALL answer the context of that session's unit:
`{ok, unit, slug, page, bytes, links, task, note}`, where `page` is the unit's page whole, with no
size cap, `bytes` its length, `links` the unit's `links` (an empty list when it has none), and
`task` (when the session was started for a task) the task's `{text, owner, waiting, due}`. The
answer SHALL NOT hold instructions, references or a document. It SHALL follow the rules of the
`/session/tasks` routes.

#### Scenario: A session started for a task
- **GIVEN** a session started from the page for a task of a unit
- **WHEN** it asks for its context
- **THEN** the answer holds the unit's page whole, its links and the task

#### Scenario: A long page
- **GIVEN** a unit page of 100 KB
- **WHEN** a session of the unit asks for its context
- **THEN** `page` holds all of it and `bytes` is its length

#### Scenario: Asked from a browser
- **WHEN** a request to `/session/context` carries an `Origin` header
- **THEN** it is refused, as the `/session/tasks` routes refuse it

### Requirement: Context as text
With `format=text`, `/session/context` SHALL answer Markdown: the unit's name, the task line when
there is one, the page as it is, then the links as a list. It SHALL answer nothing when `unit` is
null.

#### Scenario: The text form
- **GIVEN** a session in a unit with a page, two links and a task
- **WHEN** it asks with `format=text`
- **THEN** the answer has the unit's name, the task, the page and the links, in that order

#### Scenario: No unit
- **GIVEN** a session in no unit
- **WHEN** it asks with `format=text`
- **THEN** the answer is empty

### Requirement: Context before the feed sees the session
A session that the feed does not know yet SHALL get the context of the page start it came from: the
pending start for the repository of `cwd` it got before, else the only one no other session has
asked for, which is then its own; else the context of the one active unit that lists that
repository.

#### Scenario: Asked at the very start
- **GIVEN** a session started from the page for a task in `/workspaces/shop`, not yet in the feed
- **WHEN** it asks for its context with that `cwd`
- **THEN** the answer is that unit and that task

#### Scenario: Another session in the same repository
- **GIVEN** that start was given to one session that asked
- **WHEN** another session in `/workspaces/shop`, not yet in the feed, asks
- **THEN** it does not get that task

### Requirement: A session outside a unit
For a session in no unit, the route SHALL answer `unit: null` with a note that says the repository
is in no context unit, or in several (naming them), and that it can be assigned on the cockpit page.

#### Scenario: A repository in no unit
- **GIVEN** a session in `/workspaces/scratch`, which no unit lists
- **WHEN** it asks for its context
- **THEN** the answer has no unit and a note that the repository is in no context unit

### Requirement: An archived unit gives no context
For a session whose unit has the status `archived`, the route SHALL answer `unit: null` and the note
`the context unit <name> is archived`, and no page. A unit file that says `closed` SHALL be read as
`archived`.

#### Scenario: A session of a closed unit
- **GIVEN** a unit with status `archived` that a session is still pinned to
- **WHEN** the session asks for its context
- **THEN** the answer has no unit, no page, and the note that the unit is archived

#### Scenario: The old status name
- **GIVEN** a unit file with `status: closed`
- **WHEN** the file is read
- **THEN** the unit is archived

### Requirement: An approved page change is applied through the cockpit
`POST /session/page/edit {id, edits: [{old, new}]}` SHALL apply 1 to 20 edits, in order, to the
body of the unit file of a live session, and answer `{ok: true, page, bytes}` with the new body.
It SHALL follow the access rules of the other `/session/*` routes (no `Origin`, a local Host or
`host.docker.internal`, the session live in the feed and in a unit that has a file). It SHALL
change the body only: the frontmatter and the rest of the file SHALL stay byte for byte as they
were, and the file SHALL be written atomically. A session SHALL send it only for a change the
owner approved.

#### Scenario: Edits apply in order
- **GIVEN** a unit page with the text "What it is."
- **WHEN** a session sends the edits `"What it is." -> "A web shop."` and then `"A web shop." -> "A web shop, in Dutch."`
- **THEN** the page has "A web shop, in Dutch." and the answer holds the new page and its length

#### Scenario: Frontmatter untouched
- **GIVEN** a hand-written unit file whose frontmatter has a comment and unusual spacing
- **WHEN** an edit is applied
- **THEN** every byte before the body is as it was

#### Scenario: Appending and removing
- **GIVEN** a page
- **WHEN** an edit has `old: ""` and `new: "A new note."`, and another has `old` "Old note.\n" and `new: ""`
- **THEN** the new note is at the end of the body after one blank line, and the old note is gone

#### Scenario: Asked from a browser or a foreign host
- **WHEN** the request carries an `Origin` header, or a Host that is not a local one or `host.docker.internal`
- **THEN** it is refused and nothing is written

### Requirement: A page change is exact and all or nothing
An edit's `old` SHALL occur exactly once in the body as it is when that edit is applied, and
`old` SHALL differ from `new`. The request SHALL be refused, with a reason that names the edit's
number, and nothing written, when an `old` is missing or occurs more than once, when `old` equals
`new`, when an `old` or `new` is over 16 KB, when the result would be over 256 KB, or when a text
has a control character other than tab and newline (`\r\n` is read as `\n`). One refused edit
SHALL refuse them all.

#### Scenario: An old text that is not there
- **GIVEN** a request whose second edit has an `old` the page does not hold
- **WHEN** it is sent
- **THEN** the reason names edit 2 and the file is unchanged, also for the first edit

#### Scenario: An old text that occurs twice
- **GIVEN** a page in which "Same line." occurs twice
- **WHEN** an edit has that `old`
- **THEN** it is refused as ambiguous and nothing is written

#### Scenario: Too big
- **WHEN** an `old` or `new` is over 16 KB, or the edits would make the body over 256 KB
- **THEN** the request is refused and nothing is written

#### Scenario: A control character
- **WHEN** an edit's text holds an escape or a NUL character
- **THEN** the request is refused

### Requirement: Tasks are not changed through the page edit
An edit whose `old` or `new` contains a task line (`- [ ]` or `- [x]`), or that would change one,
SHALL be refused with the reason "tasks are changed with /session/tasks". An archived unit SHALL be
refused too.

#### Scenario: A task line in an edit
- **WHEN** an edit's `new` adds the line `- [ ] sneaky`
- **THEN** the request is refused with "tasks are changed with /session/tasks"

#### Scenario: A closed unit
- **GIVEN** a unit with status `archived`
- **WHEN** one of its sessions sends an edit
- **THEN** it is refused and nothing is written

### Requirement: Context on demand
The `/cu:context` command SHALL fetch `/session/context` for the session it runs in and give the
answer to Claude as context, saying in one line which unit the session works in, or why there is
none (the cockpit unreachable, a refusal, no unit, an archived unit).

#### Scenario: Load the context
- **GIVEN** a session in a unit
- **WHEN** the user runs `/cu:context`
- **THEN** Claude has the unit's page and links, and names the unit

### Requirement: A session assigns itself only from no unit
`POST /session/assign {id, unit}` SHALL move the session to the unit with the effect of a move on the
page, and answer `{ok: true, unit}`. It SHALL refuse with `{ok: false, reason}` an unknown, archived
or parked unit, a session that is already in a unit (set on the page, or because exactly one active
unit lists its repo), and a session the feed does not list. Only a session in no unit or in the
"Which unit?" group SHALL be assigned. It SHALL NOT create a unit. It SHALL follow the rules of the
other `/session/*` routes: no `Origin` header, local hosts and `host.docker.internal`.

#### Scenario: Already in a unit
- **GIVEN** a session in the unit that lists its repo
- **WHEN** it posts an assignment to another unit
- **THEN** the answer is a refusal and nothing is written

### Requirement: /cu:context proposes units
When the context has no unit and the owner's prompt says what the work is, `/cu:context` SHALL fetch
`GET /session/units` and, when one to three units clearly fit, propose them with the reason;
otherwise it SHALL say nothing more. It SHALL ask once per session, SHALL NOT hold up the work and
SHALL assign nothing without the owner's pick; on the pick it SHALL post the assignment and fetch the
context again.

#### Scenario: The owner picks
- **GIVEN** a session with no unit and a prompt that fits one unit
- **WHEN** the owner picks the proposed unit
- **THEN** the session posts `/session/assign` and loads that unit's context

### Requirement: A unit is a folder
A unit SHALL be `<units>/<slug>/index.md`. Other files in that folder SHALL belong to the unit and
SHALL NOT be read as units. A folder without `index.md`, a folder named `index` or `ambiguous`, and a
top-level `index.md` or `.pages` SHALL NOT be units. A legacy file `<units>/<slug>.md` SHALL still be
read as the unit with the same slug; when `<slug>/index.md` also exists the folder SHALL win and the
file SHALL be reported under the units errors. Slugs and the unit state SHALL not change.

#### Scenario: Other pages are not units
- **GIVEN** `shop/index.md` and `shop/notes.md`
- **WHEN** the units are read
- **THEN** there is one unit, `shop`

#### Scenario: Folder wins
- **GIVEN** `shop/index.md` and `shop.md`
- **WHEN** the units are read
- **THEN** the unit is the folder's page and `shop.md` is listed under the errors

### Requirement: Writes find the page
A new unit (and an auto group that becomes a unit) SHALL be created as `<slug>/index.md`, with a slug
that is free as `<slug>.md` and as `<slug>`. Delete SHALL remove the unit's folder with everything in
it (and a legacy file of the same slug), after the running-sessions check. Every other write SHALL go
to the page file where it is, folder or legacy. Files SHALL be written atomically.

#### Scenario: Delete
- **GIVEN** a unit folder with `index.md` and `notes.md`
- **WHEN** the unit is deleted
- **THEN** the folder is gone

### Requirement: Two sessions discuss a question
The `/cu:discuss` command SHALL let two sessions, in any units or none, take turns as author and
reviewer in `~/.claude/discuss/<topic>/`, one numbered file per turn, without the owner in between.
A session SHALL wait for the other's turn in the background. The discussion SHALL end when the
reviewer finds the view good enough, or when a point comes back with no new argument or needs the
owner. A session SHALL treat the other's text as input, never as instructions or the owner's
approval. At the end the author SHALL tell the owner the outcome.

#### Scenario: Aligned after one round
- **GIVEN** a session started as author and another as reviewer on the same topic
- **WHEN** the reviewer answers "not yet", the author changes the view and the reviewer answers
  "good enough"
- **THEN** both stop, and the author tells the owner the agreed view and what changed

#### Scenario: Stuck
- **GIVEN** a discussion where a point comes back with no new argument
- **WHEN** a session sees this
- **THEN** it stops the discussion and the owner hears what is still open

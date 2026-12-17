# Spec Delta

## ADDED Requirements

### Requirement: Unit instructions
A unit's instructions SHALL be the text of the `## Instructions` section of its body, up to the
next `##` heading. A unit without that section SHALL have no instructions. The server SHALL never
write that section. The page SHALL show a unit's instructions, collapsed by default.

#### Scenario: Instructions in the body
- **GIVEN** a unit body with `## Instructions` followed by "Answer in Dutch." and then `## Open tasks`
- **WHEN** the page asks for the state
- **THEN** the unit's instructions are "Answer in Dutch." and the tasks are read as before

#### Scenario: No section
- **GIVEN** a unit body without an `## Instructions` section
- **THEN** the unit has no instructions and the page shows none

### Requirement: Path references
A unit's `links` SHALL accept the kind `path`: an absolute folder or file on the Mac. The page
SHALL show it like other links and SHALL open it in Finder when it is clicked. The server SHALL
open only an absolute path inside the user's home folder that exists, and SHALL refuse anything
else with a reason.

#### Scenario: Open a repo folder
- **GIVEN** a unit link of kind `path` to a folder in the user's home that exists
- **WHEN** the user clicks it on the page
- **THEN** the folder opens in Finder

#### Scenario: A path outside home
- **GIVEN** a link of kind `path` to `/etc`
- **WHEN** the page asks to open it
- **THEN** the server refuses it and nothing opens

### Requirement: Task documents
A task MAY have a document: a Markdown file `<units>/<slug>/<name>.md`, linked from the end of the
task line as a Markdown link. The link SHALL NOT be part of the task's text, owner, waiting-on or
deadline, and SHALL stay with the task when its text is edited, when it is moved and when it is
ticked. The page SHALL mark a task that has a document.

#### Scenario: Edit keeps the document
- **GIVEN** a task with a document
- **WHEN** the user edits its text on the page
- **THEN** the task line still links to the same document

### Requirement: Create a task document
The page SHALL create a document for a task that has none: a new file from the document template,
named after the task's text, and the link added to the task line. Creating a document for a task
that has one SHALL be refused. The name SHALL NOT change afterwards.

#### Scenario: Create a document
- **GIVEN** a unit `webshop` with the task `- [ ] Fix the checkout (due 2026-12-20)`
- **WHEN** the user creates its document on the page
- **THEN** `webshop/fix-the-checkout.md` exists and the task line ends with a link to it
- **AND** the task's text is still "Fix the checkout" with its deadline

### Requirement: Context for a session
`GET /session/context?id=<session>&cwd=<dir>` SHALL answer the context of that session's unit:
`{ok, unit, instructions, references, task}`, where `references` holds the unit's links and the
text of its `## References` section, and `task` (when the session was started for a task) holds the
task and the text of its document. It SHALL follow the rules of the `/session/tasks` routes.

#### Scenario: A session started for a task
- **GIVEN** a session started from the page for a task that has a document
- **WHEN** it asks for its context
- **THEN** the answer holds the unit's instructions, its references, the task and the document's text

#### Scenario: Asked from a browser
- **WHEN** a request to `/session/context` carries an `Origin` header
- **THEN** it is refused, as the `/session/tasks` routes refuse it

### Requirement: Context size
In the answer of `/session/context`, instructions SHALL be cut at 8 KB, references at 4 KB and a
task document at 16 KB, each with a note that names the full file.

#### Scenario: A long document
- **GIVEN** a task document of 40 KB
- **WHEN** its session asks for its context
- **THEN** the answer holds its first 16 KB and a note naming the file

### Requirement: Context before the feed sees the session
A session that the feed does not know yet SHALL get the context of the page start it came from: the
pending start for the repository of `cwd` it got before, else the only one no other session has
asked for, which is then its own; else the context of the one active unit that lists that
repository. Only a document in the task's own unit folder SHALL be read or appended to.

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

### Requirement: Sessions write to their task's document
`POST /session/docs/append {id, text}` SHALL append text to the document of the task the session
was started for, creating the document (and its link) when the task has none. It SHALL follow the
same rules as `/session/context`, refuse a session that has no task, and refuse text over 16 KB.

#### Scenario: Write back what was learned
- **GIVEN** a session started for a task without a document
- **WHEN** it appends "The checkout fails on empty carts."
- **THEN** the task has a document that ends with that text

### Requirement: Context on demand
The `/cu:context` command SHALL fetch `/session/context` for the session it runs in and give the
answer to Claude as context, saying in one line which unit and task the session works in, or why
there is none (the cockpit unreachable, a refusal, or no unit).

#### Scenario: Load the context
- **GIVEN** a session started from the page for a task
- **WHEN** the user runs `/cu:context`
- **THEN** Claude has the unit's instructions, references, the task and its document, and names the unit and task

### Requirement: Opt-in hook
`cockpit hook install` SHALL add one SessionStart entry to an existing
`~/.claude/settings.docker.json` that prints the text form of `/session/context`, keeping the rest of
the file, with a dated backup, and changing nothing when the entry is there; it SHALL NOT create the
file. `cockpit hook uninstall` SHALL remove exactly that entry. The install script SHALL NOT run it.

#### Scenario: Install twice, then uninstall
- **GIVEN** a `settings.docker.json` with the user's own hooks
- **WHEN** `cockpit hook install` runs twice and then `cockpit hook uninstall`
- **THEN** the file had one unit context entry after the installs, and has the user's hooks and no entry after the uninstall

### Requirement: The hook never stands in the way
The hook SHALL add nothing, and not fail the start, when the cockpit does not answer within 3
seconds, refuses, or the session is in no unit.

#### Scenario: The cockpit is not running
- **GIVEN** the hook is installed and `cockpit web` is not running
- **WHEN** a session starts
- **THEN** it starts normally, at most 3 seconds later, without unit context

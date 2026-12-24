# Spec Delta

## MODIFIED Requirements

### Requirement: Path references
A link of a unit MAY be an absolute path: a folder or file on the Mac (kind `path`). The page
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
size cap, `bytes` its length, `links` the links under References (an empty list when there are none), and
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
there is one, and the page as it is; a link that is not on the page yet is listed after it. It SHALL answer nothing when `unit` is
null.

#### Scenario: The text form
- **GIVEN** a session in a unit with a page that has two links under References, and a task
- **WHEN** it asks with `format=text`
- **THEN** the answer has the unit's name, the task and the page, in that order, and no second list of links

#### Scenario: No unit
- **GIVEN** a session in no unit
- **WHEN** it asks with `format=text`
- **THEN** the answer is empty

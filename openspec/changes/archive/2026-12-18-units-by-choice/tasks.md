## 1. An automatic group becomes a unit by choice

- [x] 1.1 Go through every `materialise` call site and decide per site (design D1)
- [x] 1.2 `opStart`: no file, no `Rekey`, empty `Slug` for an automatic group; the launch goes to the state under the group's key
- [x] 1.3 `materialise` moves the state of the group's key to the new slug; `Store.LaunchOf` and the launch suggestion of the page read the state of an automatic group
- [x] 1.4 `opMove` to an automatic group: `unassignSession`; refused for a session of another repo
- [x] 1.5 `opOrder`: no file for automatic groups after the last unit; `opMerge` drops the state of an automatic source
- [x] 1.6 Tests: each site (file or not, state, the session's group, the launch after the group becomes a unit); changed tests: start, move and order used to assert a file

## 2. Delete

- [x] 2.1 `opDelete` refuses a unit with running sessions (parked units too)
- [x] 2.2 Tests in `internal/units` and over HTTP (`TestUnitWritesFullFlow`)

## 3. Docs

- [x] 3.1 README: the sentences on start and move, and the delete rule
- [x] 3.2 `openspec validate units-by-choice`

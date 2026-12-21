# Design

- One function, `units.BuildView(dir, units)`, serves the CLI and the route. Order and ranks are
  those of `units.Compute` without sessions: ongoing first, active projects by priority (rank counts
  active non-ongoing units), then parked units. Archived units are dropped.
- The CLI reads with `units.Load(dir, nil)`: no unit state, no write.
- `summary` is the first paragraph after the `# heading`, skipping HTML comments, blank lines and the
  template's placeholder lines; it stops at the first `## ` heading and is cut at a word at 300 characters.
- Assign reuses the `/sessions/move` operation through `Store.Apply`, after checking the session's
  current group with `units.Compute`: only the "Which unit?" group and automatic groups (no unit)
  may assign, so the page and the repo claim always win.
- Refusals are `{ok: false, reason}` with HTTP 200, as the other `/session/*` routes answer. A
  parked target is refused: a move into a parked unit would unpark it, which only the owner does.
- The routes use `sessionAPI` (no `Origin`, local hosts) and the `host.docker.internal` host.

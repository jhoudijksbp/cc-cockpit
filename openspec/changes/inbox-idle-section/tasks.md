# Tasks

- [x] 1. `internal/inbox/prefs.go`: the idle setting (default 4h, choices 1h/4h/12h/24h/never),
      the open state and the `inbox.json` file in the state folder.
- [x] 2. The inbox splits the rows into Needs you, Agents at work and Idle; the cursor skips a folded
      Idle; `i` and `a` change and keep the settings; the header counts idle.
- [x] 3. `cockpit inbox` loads and saves the settings.
- [x] 4. Tests; README; spec delta for `inbox`.

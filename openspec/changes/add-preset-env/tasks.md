# Tasks

## 1. Presets (session-launch)

- [x] 1.1 Parse `env <target> NAME=value` lines into `Preset.Env`: `*` first, a preset's own
  line replaces a `*` variable of the same name, the value kept as written, `#` after a space
  is a comment, an unknown target is an error. Verify: presets tests, also with no env lines.
- [x] 1.2 `hub.Command` types the assignments, unquoted, before `claude-docker`. Verify: hub test.
- [x] 1.3 The template (Go and `install.sh`) shows a commented example that parses once
  uncommented. Verify: presets test.

## 2. README

- [x] 2.1 Describe `env` lines under Presets, with the `--gh` token example and its limit.

## 3. On the Mac

- [ ] 3.1 (Mac) Add `env` lines for two presets, start each with `n`, and check that the window
  shows the command and that `gh auth status` in the session works.

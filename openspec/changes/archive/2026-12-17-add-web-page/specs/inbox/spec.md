# Spec Delta

## MODIFIED Requirements

### Requirement: Name a session
In the inbox, a key SHALL let the user type a name for the selected session, starting from the
name it has. The name SHALL be kept on the host per session ID, SHALL show in the list and in P1
notifications instead of Claude Code's own name, and SHALL become the name of the session's tmux
window when that window holds only that session's pane. A name Claude Code or the feed gives a
session without anyone choosing it (`<folder>-<2 hex>`, or `<repo>-<first 4 of the session ID>`)
SHALL never show: a session shows the user's name, else Claude's name when it is not automatic,
else its default name, which is the name of the first preset (file order) whose folder's base
name is the session's repo, else the repo's name. An empty name SHALL bring back that
(non-automatic Claude name or default) and SHALL give the session's tmux window the name the row
then shows, under the same one-pane rule; Escape SHALL change nothing. When another cc-cockpit process (`cockpit web`) changed
the stored names, a read or a write SHALL see that change, and a write SHALL never overwrite it
with an older state.

#### Scenario: Two sessions on one preset
- **GIVEN** two sessions started from preset `billing`, named by Claude `billing-api-5d` and `billing-api-8f`
- **WHEN** the user selects the second, presses `r`, types `review` and presses Enter
- **THEN** the row shows `review`, and its tmux window is called `review`

#### Scenario: Back to the preset name
- **GIVEN** a session started from preset `billing`, which the user named `review`
- **WHEN** the user presses `r`, clears the name and presses Enter
- **THEN** the row shows `billing`, and its tmux window is called `billing` again

#### Scenario: An automatic name never shows
- **GIVEN** a session in `billing-api` that Claude Code calls `billing-api-1d`, with no name from the user, and preset `billing` for that folder
- **WHEN** the inbox shows it
- **THEN** the row and the preview header say `billing`, not `billing-api-1d`; without that preset they say `billing-api`

#### Scenario: Back to Claude's name
- **GIVEN** a session the user named `review` in the inbox, and `fix login` with `/name` in Claude Code
- **WHEN** the user presses `r`, clears the name and presses Enter
- **THEN** the row shows `fix login` (a name Claude Code was given is not automatic), and its tmux window is called `fix login` too

#### Scenario: Named on the web page
- **GIVEN** the inbox is open
- **WHEN** the user names a session `review` on the web page
- **THEN** the inbox shows `review` for it within a few seconds

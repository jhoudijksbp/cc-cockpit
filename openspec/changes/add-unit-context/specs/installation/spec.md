# Spec Delta

## ADDED Requirements

### Requirement: The unit context hook
The install script SHALL put the unit context hook in cc-cockpit's directory in the Claude volume
and add one SessionStart entry for it to `~/.claude/settings.docker.json`, keeping the rest of that
file and a backup of it, and adding nothing when the entry is already there. The hook SHALL reach
`cockpit web` on `host.docker.internal` at the port of the config's `listen` key (47233 when unset).
The uninstall script SHALL remove exactly that entry and the hook.

#### Scenario: Install twice
- **GIVEN** a `settings.docker.json` with the user's own hooks
- **WHEN** the install script runs twice
- **THEN** the file has the user's hooks and one unit context entry

#### Scenario: Uninstall
- **WHEN** the uninstall script runs
- **THEN** the unit context entry is gone and the user's own hooks are still there

### Requirement: No settings file created
When `settings.docker.json` does not exist, the install script SHALL NOT create it and SHALL print
the entry to add instead.

#### Scenario: No settings.docker.json
- **GIVEN** no `~/.claude/settings.docker.json`
- **WHEN** the install script runs
- **THEN** the file still does not exist and the script shows the entry to add

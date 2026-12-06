# installation Specification

## Purpose
Puts cc-cockpit on the user's Mac and takes it off again with one command each, without losing
any of the user's own configuration.

## Requirements

### Requirement: Prerequisites checked first
The install script SHALL check for macOS, tmux, Docker (running) and claude-docker before it
changes anything, and SHALL name each missing one with the command that installs it.

#### Scenario: tmux missing
- **WHEN** the user runs the install script without tmux installed
- **THEN** it stops, changes nothing, and says to run `brew install tmux`

### Requirement: Install in one command
The install script SHALL put the cc-cockpit binary on the user's PATH, add the tmux key binding
and status bar, and build or pull what the feed needs.

#### Scenario: Fresh install
- **WHEN** the user runs the install script on a Mac that meets the prerequisites
- **THEN** after reloading tmux the status bar count and the inbox key binding work

### Requirement: Existing configuration kept
The install script MUST NOT overwrite the user's configuration: it SHALL add one marked
`source-file` line at the end of the tmux configuration file tmux loads last
(`~/.config/tmux/tmux.conf` when it exists, else `~/.tmux.conf`), and back up every file it
changes first.

#### Scenario: User has a tmux.conf
- **GIVEN** an existing `~/.tmux.conf` and no `~/.config/tmux/tmux.conf`
- **WHEN** the install script runs
- **THEN** the file keeps its content, gains one marked line, and a dated backup exists

#### Scenario: Theme in ~/.config/tmux/tmux.conf
- **GIVEN** a `~/.config/tmux/tmux.conf` that sets the status bar and loads plugins
- **WHEN** the install script runs
- **THEN** the marked line is the last line of that file, so the status bar count survives the theme and the plugins

### Requirement: Repeatable
Running the install script again SHALL leave the same result as running it once.

#### Scenario: Second run
- **WHEN** the user runs the install script twice
- **THEN** `~/.tmux.conf` contains the marked line once

### Requirement: Clean removal
The uninstall script SHALL remove everything the install script added, keep the user's
priorities unless asked to remove them, and leave the rest of the configuration as it was.

#### Scenario: Uninstall
- **WHEN** the user runs the uninstall script
- **THEN** the marked line, the binary and the feed image are gone, and `~/.tmux.conf` is otherwise unchanged

### Requirement: Instructions
The README SHALL describe the prerequisites, install, use (keys), uninstall and what to do when
the inbox shows nothing.

#### Scenario: New user
- **WHEN** someone follows only the README on a Mac with claude-docker
- **THEN** they end with a working inbox

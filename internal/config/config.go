// Package config finds cc-cockpit's own files on the host and its settings.
package config

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
)

// DefaultFeedURL is where install.sh publishes the feed (design D2).
const DefaultFeedURL = "http://127.0.0.1:47231"

// Dir is cc-cockpit's configuration directory: $XDG_CONFIG_HOME/cc-cockpit or
// ~/.config/cc-cockpit.
func Dir() string {
	if x := os.Getenv("XDG_CONFIG_HOME"); x != "" {
		return filepath.Join(x, "cc-cockpit")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ".cc-cockpit"
	}
	return filepath.Join(home, ".config", "cc-cockpit")
}

// StateDir holds what cc-cockpit keeps between runs (the alerts sent):
// $XDG_STATE_HOME/cc-cockpit or ~/.local/state/cc-cockpit.
func StateDir() string {
	if x := os.Getenv("XDG_STATE_HOME"); x != "" {
		return filepath.Join(x, "cc-cockpit")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ".cc-cockpit-state"
	}
	return filepath.Join(home, ".local", "state", "cc-cockpit")
}

// FeedURL is $COCKPIT_FEED_URL, else feed_url in <Dir>/config, else the default.
func FeedURL() string {
	if u := os.Getenv("COCKPIT_FEED_URL"); u != "" {
		return u
	}
	if u := read(filepath.Join(Dir(), "config"))["feed_url"]; u != "" {
		return u
	}
	return DefaultFeedURL
}

// DefaultSound plays with a P1 notification.
const DefaultSound = "Glass"

// Sound is sound in <Dir>/config: a name from /System/Library/Sounds, or
// "none" for silent notifications. Unset is DefaultSound.
func Sound() string {
	v, ok := read(filepath.Join(Dir(), "config"))["sound"]
	switch {
	case !ok || v == "":
		return DefaultSound
	case strings.EqualFold(v, "none"), strings.EqualFold(v, "off"):
		return ""
	}
	return v
}

// Terminal is terminal in <Dir>/config: where the web page opens a new
// session, "tmux" (default) or "ghostty". note says what was wrong when the
// value is something else (it then is "tmux"), for a startup log line.
func Terminal() (terminal, note string) {
	v := strings.ToLower(read(filepath.Join(Dir(), "config"))["terminal"])
	switch v {
	case "", "tmux":
		return "tmux", ""
	case "ghostty":
		return "ghostty", ""
	}
	return "tmux", "terminal=" + v + " in the config is not tmux or ghostty; using tmux"
}

// Units is units in <Dir>/config: the folder of context unit files, with a
// leading "~" expanded. "" when unset.
func Units() string {
	v := read(filepath.Join(Dir(), "config"))["units"]
	if v == "~" || strings.HasPrefix(v, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, v[1:])
		}
	}
	return v
}

// History is history in <Dir>/config: the file the web page keeps the
// sessions it has seen in, so ended ones can be resumed (a leading "~"
// expanded). Unset: <StateDir>/session-history.json when there is a units
// folder, else "" (no history).
func History(unitsDir string) string {
	return fileSetting("history", unitsDir, "session-history.json")
}

// UnitState is unit_state in <Dir>/config: the file that holds the sessions,
// task links and launch of the units (a leading "~" expanded). Unset:
// <StateDir>/unit-state.json when there is a units folder, else "".
func UnitState(unitsDir string) string {
	return fileSetting("unit_state", unitsDir, "unit-state.json")
}

// fileSetting is a file named in the config, else a default file in the state
// folder for a units folder.
func fileSetting(key, unitsDir, def string) string {
	v := read(filepath.Join(Dir(), "config"))[key]
	if v == "~" || strings.HasPrefix(v, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, v[1:])
		}
	}
	if v == "" && unitsDir != "" {
		return filepath.Join(StateDir(), def)
	}
	return v
}

// SyncCommand is sync_command in <Dir>/config: the shell command that "Sync
// now" on the web page runs. "" when unset: no sync.
func SyncCommand() string {
	return read(filepath.Join(Dir(), "config"))["sync_command"]
}

// DocTemplate is doc_template in <Dir>/config: the file new task documents
// are made from (a leading "~" expanded). "" when unset: task.md beside the
// unit template, else the built-in body.
func DocTemplate() string {
	v := read(filepath.Join(Dir(), "config"))["doc_template"]
	if v == "~" || strings.HasPrefix(v, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, v[1:])
		}
	}
	return v
}

// UnitTemplate is the file new units are made from: unit_template in
// <Dir>/config (a leading "~" expanded), else templates/unit.md two folders
// above the units folder when that file exists (the layout of the knowledge
// base the units live in). "" means the built-in body.
func UnitTemplate(unitsDir string) string {
	v := read(filepath.Join(Dir(), "config"))["unit_template"]
	if v == "~" || strings.HasPrefix(v, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, v[1:])
		}
	}
	if v != "" {
		return v
	}
	if unitsDir == "" {
		return ""
	}
	def := filepath.Join(unitsDir, "..", "..", "templates", "unit.md")
	if fi, err := os.Stat(def); err == nil && !fi.IsDir() {
		return filepath.Clean(def)
	}
	return ""
}

// read parses key=value lines; # starts a comment.
func read(path string) map[string]string {
	out := map[string]string{}
	f, err := os.Open(path)
	if err != nil {
		return out
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if k, v, ok := strings.Cut(line, "="); ok {
			out[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	return out
}

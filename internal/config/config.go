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

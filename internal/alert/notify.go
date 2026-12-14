package alert

import (
	"strings"

	"cc-cockpit/internal/ghostty"
	"cc-cockpit/internal/jump"
	"cc-cockpit/internal/session"
)

// Title of every notification.
const Title = "cc-cockpit · P1"

// GhosttyBundle is the app a click brings to the front.
const GhosttyBundle = ghostty.Bundle

// Notifier sends one notification per session (design S6).
type Notifier struct {
	R jump.Runner
	// TerminalNotifier is its path, "" when not installed.
	TerminalNotifier string
	// Self is the cockpit binary, for the click action.
	Self string
	// Sound is a name from /System/Library/Sounds (e.g. Glass), "" for none.
	Sound string
}

// FindTerminalNotifier looks on the PATH and in Homebrew's folders: tmux,
// which runs the status command, can have a short PATH.
func FindTerminalNotifier() string {
	return jump.Look("terminal-notifier")
}

// Texts of the notification: subtitle (what) and message (state · where).
// The subtitle is the name the user gave, else Claude's title, else its name.
func Texts(s session.Session) (subtitle, message string) {
	subtitle = s.Name
	if !s.Named && s.Stats != nil && s.Stats.Title != "" {
		subtitle = s.Stats.Title
	}
	if subtitle == "" {
		subtitle = "a session"
	}
	repo, wt := session.Place(s.Cwd)
	where := repo
	if wt != "" {
		where += " ⎇ " + wt
	}
	state := "your turn"
	if s.Status == session.Waiting {
		state = "waiting"
		if s.WaitingFor != "" {
			state += ": " + s.WaitingFor
		}
	}
	return subtitle, state + " · " + where
}

// Send shows the notification for a session.
func (n Notifier) Send(s session.Session) error {
	sub, msg := Texts(s)
	if n.TerminalNotifier != "" {
		args := []string{"-title", Title, "-subtitle", sub, "-message", msg,
			"-group", "cc-cockpit-" + s.ID,
			"-activate", GhosttyBundle,
			"-execute", shellQuote(n.Self) + " open " + shellQuote(s.ID)}
		if n.Sound != "" {
			args = append(args, "-sound", n.Sound)
		}
		_, err := n.R.Run(n.TerminalNotifier, args...)
		return err
	}
	script := "display notification " + appleQuote(msg) + " with title " + appleQuote(Title) +
		" subtitle " + appleQuote(sub)
	if n.Sound != "" {
		script += " sound name " + appleQuote(n.Sound)
	}
	_, err := n.R.Run("osascript", "-e", script)
	return err
}

func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

func appleQuote(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	return `"` + strings.ReplaceAll(s, `"`, `\"`) + `"`
}

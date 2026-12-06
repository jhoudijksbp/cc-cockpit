// Package status renders the one line for the tmux status bar.
package status

import (
	"fmt"
	"strings"

	"cc-cockpit/internal/session"
)

// Line is the status bar text, in tmux #[...] styles:
//
//	⚑ ● 1 waiting · ✓ 2 your turn (1 P1)
//
// Waiting (Claude stopped mid-task) and idle (Claude finished its turn) are
// counted apart. Empty when every session is busy; "⚑ ?" when the feed did
// not answer.
func Line(snap session.Snapshot, err error, prio func(id string) int) string {
	if err != nil {
		return "#[fg=yellow]⚑ ?#[default]"
	}
	waiting, idle, p1 := 0, 0, 0
	for _, s := range snap.Sessions {
		switch s.Status {
		case session.Waiting:
			waiting++
		case session.Idle:
			idle++
		default:
			continue
		}
		if prio(s.ID) == 1 {
			p1++
		}
	}
	if waiting+idle == 0 {
		return ""
	}
	var parts []string
	if waiting > 0 {
		parts = append(parts, fmt.Sprintf("#[fg=red,bold]● %d waiting#[default]", waiting))
	}
	if idle > 0 {
		parts = append(parts, fmt.Sprintf("#[fg=yellow,bold]✓ %d your turn#[default]", idle))
	}
	line := "⚑ " + strings.Join(parts, " · ")
	if p1 > 0 {
		line += fmt.Sprintf(" #[bold](%d P1)#[default]", p1)
	}
	return line
}

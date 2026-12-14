// Package hub holds the tmux side of the home window (design H1, H3, H5):
// going to the inbox window, the preview of a session's pane, and starting a
// new session from a preset, and the window name of a session.
package hub

import (
	"errors"
	"strings"
	"sync"
	"time"

	"cc-cockpit/internal/jump"
	"cc-cockpit/internal/presets"
)

// WindowName is the name of the home window.
const WindowName = "inbox"

// Window shows the home window, creating it with `<self> inbox` when missing.
func Window(r jump.Runner, self string) error {
	if _, err := r.Run("tmux", "select-window", "-t", WindowName); err == nil {
		return nil
	}
	_, err := r.Run("tmux", "new-window", "-n", WindowName, quote(self)+" inbox")
	return err
}

// Launch opens a tmux window in the preset's folder, with the user's own
// shell, and types the claude-docker command there (H5). The window is named
// name, or after the preset when name is empty. It shows at once and keeps
// its shell when the session ends. Launch returns the window's pane, by which
// the inbox finds the session that starts there.
func Launch(r jump.Runner, p presets.Preset, name string) (pane string, err error) {
	return LaunchTail(r, p, name, "")
}

// LaunchTail is Launch with tail typed after the command (for example
// `-- --resume <id>`); tail is shell code the caller has checked.
func LaunchTail(r jump.Runner, p presets.Preset, name, tail string) (pane string, err error) {
	window := p.Label()
	if name != "" {
		window = name
	}
	out, err := r.Run("tmux", "new-window", "-P", "-F", "#{pane_id}", "-n", window, "-c", p.Folder)
	if err != nil {
		return "", err
	}
	pane = strings.TrimSpace(out)
	if pane == "" {
		return "", errors.New("tmux did not say which window it opened")
	}
	if _, err = r.Run("tmux", "send-keys", "-t", pane, CommandTail(p, tail), "Enter"); err != nil {
		return "", err
	}
	return pane, nil
}

// RenameWindow gives the tmux window that runs the container the name the
// user gave the session, so the status bar tells two sessions of one preset
// apart. A window with more panes keeps its name: it holds more than this
// session. No pane (the session runs outside tmux) is not an error.
func RenameWindow(r jump.Runner, containerID, name string, now time.Time) error {
	if name == "" {
		return nil
	}
	p, err := jump.Find(r, containerID, now)
	if errors.Is(err, jump.ErrNoPane) || errors.Is(err, jump.ErrNoID) {
		return nil
	}
	if err != nil {
		return err
	}
	out, err := r.Run("tmux", "display-message", "-p", "-t", p.ID, "#{window_panes}")
	if err != nil {
		return err
	}
	if strings.TrimSpace(out) != "1" {
		return nil
	}
	_, err = r.Run("tmux", "rename-window", "-t", p.ID, "--", name)
	return err
}

// Command is the line typed in the new window. The preset's env assignments
// go first, unquoted: they are the user's own shell code, and typing them
// there shows in the window what ran, while a `$(...)` value is only
// expanded by the shell. They hold for claude-docker alone.
func Command(p presets.Preset) string {
	words := append([]string{}, p.Env...)
	words = append(words, "claude-docker", quote(p.Folder))
	for _, o := range p.Options {
		words = append(words, quote(o))
	}
	return strings.Join(words, " ")
}

// CommandTail is Command followed by tail (shell code, checked by the caller).
func CommandTail(p presets.Preset, tail string) string {
	if tail == "" {
		return Command(p)
	}
	return Command(p) + " " + tail
}

// quote makes a word safe for a POSIX shell; plain words stay as they are.
// A word that starts with "=" is quoted too: zsh expands `=cmd` to the
// command's path.
func quote(s string) string {
	if s != "" && s[0] != '=' && strings.Trim(s, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_./=:@,+%") == "" {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// PreviewLines is how many lines the preview shows.
const PreviewLines = 12

// ErrNoPane says why a session has no preview.
var ErrNoPane = jump.ErrNoPane

// Previewer captures the last lines of a session's pane (H3). The pane of a
// container is looked up once and kept; a failed capture forgets it.
type Previewer struct {
	R   jump.Runner
	Now func() time.Time

	mu    sync.Mutex
	panes map[string]string
}

// Lines returns the last non-blank lines of the pane that runs the container.
func (p *Previewer) Lines(containerID string) ([]string, error) {
	pane, err := p.pane(containerID)
	if err != nil {
		return nil, err
	}
	out, err := p.R.Run("tmux", "capture-pane", "-p", "-J", "-t", pane, "-S", "-60")
	if err != nil {
		p.mu.Lock()
		delete(p.panes, containerID)
		p.mu.Unlock()
		return nil, err
	}
	var lines []string
	for _, l := range strings.Split(out, "\n") {
		if strings.TrimSpace(l) != "" {
			lines = append(lines, strings.TrimRight(l, " "))
		}
	}
	if len(lines) > PreviewLines {
		lines = lines[len(lines)-PreviewLines:]
	}
	return lines, nil
}

func (p *Previewer) pane(containerID string) (string, error) {
	p.mu.Lock()
	if id, ok := p.panes[containerID]; ok {
		p.mu.Unlock()
		return id, nil
	}
	p.mu.Unlock()
	now := time.Now
	if p.Now != nil {
		now = p.Now
	}
	found, err := jump.Find(p.R, containerID, now())
	if err != nil {
		return "", err
	}
	p.mu.Lock()
	if p.panes == nil {
		p.panes = map[string]string{}
	}
	p.panes[containerID] = found.ID
	p.mu.Unlock()
	return found.ID, nil
}

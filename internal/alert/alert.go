// Package alert notifies the user, on macOS, when a P1 session needs them
// (design S5, S6). It runs from `cockpit status`, which tmux calls every few
// seconds per client.
package alert

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"cc-cockpit/internal/session"
)

// Entry is what was alerted for: the time the session's state last changed.
type Entry struct {
	Since time.Time `json:"since"`
}

// State maps session IDs to their last alert.
type State map[string]Entry

// Decide returns the sessions to alert for, and the state to keep. A P1
// session that needs the user is alerted once per state change; one that is
// busy or gone is forgotten, so its next wait alerts again. On the first run
// (no state yet) nothing is alerted: those waits are from before.
func Decide(prev State, first bool, sessions []session.Session, prio func(id string) int) ([]session.Session, State) {
	next := State{}
	var alerts []session.Session
	for _, s := range sessions {
		if !session.NeedsYou(s.Status) || prio(s.ID) != 1 {
			continue
		}
		next[s.ID] = Entry{Since: s.Since}
		if first {
			continue
		}
		if e, ok := prev[s.ID]; ok && e.Since.Equal(s.Since) {
			continue
		}
		alerts = append(alerts, s)
	}
	return alerts, next
}

const (
	stateFile = "alerted.json"
	lockFile  = "alert.lock"
	// A lock older than this is left over from a crash.
	staleLock = 30 * time.Second
)

// Run decides and sends the alerts, keeping state in dir. When another
// client holds the lock, it does nothing: that client alerts.
func Run(dir string, sessions []session.Session, prio func(string) int, send func(session.Session) error) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	release, ok := lock(filepath.Join(dir, lockFile))
	if !ok {
		return nil
	}
	defer release()

	prev, first, err := load(filepath.Join(dir, stateFile))
	if err != nil {
		return err
	}
	alerts, next := Decide(prev, first, sessions, prio)
	var sendErr error
	for _, s := range alerts {
		if err := send(s); err != nil && sendErr == nil {
			sendErr = err
		}
	}
	if err := save(filepath.Join(dir, stateFile), next); err != nil {
		return err
	}
	return sendErr
}

func lock(path string) (release func(), ok bool) {
	for attempt := 0; attempt < 2; attempt++ {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			f.Close()
			return func() { os.Remove(path) }, true
		}
		st, serr := os.Stat(path)
		if serr != nil || time.Since(st.ModTime()) < staleLock {
			return nil, false
		}
		os.Remove(path) // left over from a crash
	}
	return nil, false
}

func load(path string) (State, bool, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return State{}, true, nil
	}
	if err != nil {
		return nil, false, err
	}
	s := State{}
	if len(b) > 0 && json.Unmarshal(b, &s) != nil {
		return State{}, true, nil // unreadable: start over, without alerts
	}
	return s, false, nil
}

func save(path string, s State) error {
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

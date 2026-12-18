package units

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// stateVersion is the only version of the state file this code reads and writes.
const stateVersion = 1

// State is the runtime state of the units: what the server keeps per unit
// (by slug) that does not belong in the unit file, which is the user's.
type State struct {
	Version int                   `json:"version"`
	Units   map[string]*UnitState `json:"units"`
}

// UnitState is the runtime state of one unit.
type UnitState struct {
	// Sessions are the IDs of the sessions pinned to the unit.
	Sessions []string `json:"sessions,omitempty"`
	// TaskSessions maps a session ID to the text of the task it was started for.
	TaskSessions map[string]string `json:"task_sessions,omitempty"`
	// Launch is the last start from the page in this unit.
	Launch *Launch `json:"launch,omitempty"`
}

// StateStatus says what reading the state file found.
type StateStatus int

const (
	// StateOK: the file was read.
	StateOK StateStatus = iota
	// StateMissing: there is no file (an empty state).
	StateMissing
	// StateDamaged: the file is not valid JSON of the state's shape.
	StateDamaged
	// StateUnusable: the file cannot be read, or has another version.
	StateUnusable
)

// stateFile is the result of reading the state file. State is always usable
// (empty for anything but StateOK); Raw is what the file held (nil when it
// was missing), to tell later whether a write changes anything.
type stateFile struct {
	State  *State
	Status StateStatus
	Err    error
	Raw    []byte
}

func newState() *State { return &State{Version: stateVersion, Units: map[string]*UnitState{}} }

// readState reads the state file at path ("" is a missing file).
func readState(path string) stateFile {
	if path == "" {
		return stateFile{State: newState(), Status: StateMissing}
	}
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return stateFile{State: newState(), Status: StateMissing}
	}
	if err != nil {
		return stateFile{State: newState(), Status: StateUnusable, Err: err}
	}
	var head struct {
		Version int `json:"version"`
	}
	if err := json.Unmarshal(raw, &head); err != nil {
		return stateFile{State: newState(), Status: StateDamaged, Err: err, Raw: raw}
	}
	if head.Version != stateVersion {
		return stateFile{State: newState(), Status: StateUnusable, Raw: raw,
			Err: fmt.Errorf("version %d, this cockpit reads version %d", head.Version, stateVersion)}
	}
	st := newState()
	if err := json.Unmarshal(raw, st); err != nil {
		return stateFile{State: newState(), Status: StateDamaged, Err: err, Raw: raw}
	}
	st.clean()
	return stateFile{State: st, Status: StateOK, Raw: raw}
}

// clean drops what the server never writes: temporary IDs, empty values,
// duplicates, a launch without folders, and units left with nothing.
func (st *State) clean() {
	st.Version = stateVersion
	if st.Units == nil {
		st.Units = map[string]*UnitState{}
	}
	for slug, u := range st.Units {
		if u == nil {
			delete(st.Units, slug)
			continue
		}
		seen := map[string]bool{}
		var ids []string
		for _, id := range u.Sessions {
			if id != "" && !synthetic(id) && !seen[id] {
				seen[id] = true
				ids = append(ids, id)
			}
		}
		u.Sessions = ids
		for id, t := range u.TaskSessions {
			if t == "" || synthetic(id) || id == "" {
				delete(u.TaskSessions, id)
			}
		}
		if len(u.TaskSessions) == 0 {
			u.TaskSessions = nil
		}
		if u.Launch != nil && len(u.Launch.Folders) == 0 {
			u.Launch = nil
		}
		if u.Launch != nil && u.Launch.Flags == nil {
			u.Launch.Flags = []string{}
		}
		if len(u.Sessions) == 0 && u.TaskSessions == nil && u.Launch == nil {
			delete(st.Units, slug)
		}
	}
}

// marshal is the file's text: indented, keys sorted, a final newline.
func (st *State) marshal() []byte {
	st.clean()
	b, _ := json.MarshalIndent(st, "", "  ")
	return append(b, '\n')
}

// entry is the state of a unit, created when it has none.
func (st *State) entry(slug string) *UnitState {
	u := st.Units[slug]
	if u == nil {
		u = &UnitState{}
		st.Units[slug] = u
	}
	return u
}

func (st *State) clone() *State {
	out := newState()
	for k, u := range st.Units {
		c := &UnitState{Sessions: append([]string(nil), u.Sessions...)}
		if u.TaskSessions != nil {
			c.TaskSessions = map[string]string{}
			for id, t := range u.TaskSessions {
				c.TaskSessions[id] = t
			}
		}
		if u.Launch != nil {
			c.Launch = &Launch{Folders: append([]string(nil), u.Launch.Folders...), Flags: append([]string{}, u.Launch.Flags...)}
		}
		out.Units[k] = c
	}
	return out
}

func (u *UnitState) hasSession(sid string) bool {
	for _, id := range u.Sessions {
		if id == sid {
			return true
		}
	}
	return false
}

func (u *UnitState) dropSession(sid string) {
	for i, id := range u.Sessions {
		if id == sid {
			u.Sessions = append(u.Sessions[:i:i], u.Sessions[i+1:]...)
			return
		}
	}
}

// applyState puts the runtime state on a unit read from its file. The
// `launch` of the file stays when the state has none.
func (u *Unit) applyState(us *UnitState) {
	if us == nil {
		return
	}
	for _, id := range us.Sessions {
		if !synthetic(id) {
			u.Sessions = append(u.Sessions, id)
		}
	}
	for id, t := range us.TaskSessions {
		if t != "" && !synthetic(id) {
			u.TaskSessions[id] = t
		}
	}
	if us.Launch != nil && len(us.Launch.Folders) > 0 {
		u.Launch = &Launch{Folders: append([]string(nil), us.Launch.Folders...), Flags: append([]string{}, us.Launch.Flags...)}
	}
}

// writeFileAtomic writes next to the target, syncs, renames and syncs the
// folder, so after a crash the file is the old one or the new one.
func writeFileAtomic(path string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, err = f.Write(data)
	if err == nil {
		err = f.Chmod(mode)
	}
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		os.Remove(tmp)
		return err
	}
	if d, derr := os.Open(dir); derr == nil {
		_ = d.Sync()
		d.Close()
	}
	return nil
}

// quarantine renames a damaged state file aside, so it is never overwritten.
func quarantine(path string, now time.Time) error {
	return os.Rename(path, path+".damaged-"+now.UTC().Format("20060102T150405Z"))
}

// stateChanged says whether writing st would change the file that held raw
// (nil: no file; an empty state is then not worth a file).
func stateChanged(st *State, raw []byte) bool {
	st.clean()
	if raw == nil {
		return len(st.Units) > 0
	}
	return !bytes.Equal(st.marshal(), raw)
}

// stateProblem is the text of a log line for a state file that is not fine.
func stateProblem(path string, sf stateFile) string {
	switch sf.Status {
	case StateDamaged:
		return fmt.Sprintf("the unit state %s is not valid (%v); it is read as empty and set aside at the next write", path, sf.Err)
	case StateUnusable:
		return fmt.Sprintf("the unit state %s cannot be used (%v); it is read as empty and left as it is", path, sf.Err)
	}
	return ""
}

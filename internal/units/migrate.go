package units

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Migrate moves the runtime keys of the unit files (`sessions`,
// `task_sessions` and a `launch` of the form {folders, flags}) into the unit
// state and removes them from the files. It merges into what the state holds
// (the state wins), writes the state first and changes a unit file only after
// that, so a crash between the two loses nothing. It is idempotent. It returns
// the number of unit files it changed.
func (s *Store) Migrate() (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Dir == "" {
		return 0, nil
	}
	if s.StatePath == "" {
		return 0, fmt.Errorf("no unit state file is configured")
	}
	sf := s.readState()
	if sf.Status == StateUnusable {
		return 0, fmt.Errorf("the unit state %s cannot be used: %v", s.StatePath, sf.Err)
	}
	entries, err := os.ReadDir(s.Dir)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, nil
		}
		return 0, err
	}

	type found struct {
		slug string
		raw  []byte
		doc  *doc
		keys []string // the keys to remove
	}
	var files []found
	st := sf.State
	orig := st.clone()
	for _, en := range entries {
		name := en.Name()
		if en.IsDir() || !strings.HasSuffix(name, ".md") {
			continue
		}
		slug := strings.TrimSuffix(name, ".md")
		if !slugRe.MatchString(slug) || reservedSlug(slug) {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(s.Dir, name))
		if err != nil {
			continue
		}
		d, err := parseDoc(slug, string(raw))
		if err != nil {
			continue
		}
		f := found{slug: slug, raw: raw, doc: d}
		if l, ok := d.Meta.Val("sessions").(*List); ok {
			f.keys = append(f.keys, "sessions")
			for _, it := range l.Items {
				id, ok := it.(string)
				if !ok || id == "" || synthetic(id) {
					continue
				}
				if o := ownerOf(orig, id); o != "" && o != slug {
					continue // the state put it in another unit: the newer decision
				}
				if u := st.entry(slug); !u.hasSession(id) {
					u.Sessions = append(u.Sessions, id)
				}
			}
		}
		if m, ok := d.Meta.Val("task_sessions").(*Map); ok {
			f.keys = append(f.keys, "task_sessions")
			for i, k := range m.Keys {
				id, ok1 := k.(string)
				text, ok2 := m.Vals[i].(string)
				if !ok1 || !ok2 || id == "" || text == "" || synthetic(id) || linkedAnywhere(orig, id) {
					continue
				}
				u := st.entry(slug)
				if u.TaskSessions == nil {
					u.TaskSessions = map[string]string{}
				}
				u.TaskSessions[id] = text
			}
		}
		if l := machineLaunch(d.Meta.Val("launch")); l != nil {
			f.keys = append(f.keys, "launch")
			if o := orig.Units[slug]; o == nil || o.Launch == nil {
				st.entry(slug).Launch = l
			}
		}
		if len(f.keys) > 0 {
			files = append(files, f)
		}
	}
	if len(files) == 0 {
		return 0, nil
	}

	changed := stateChanged(st, sf.Raw)
	if sf.Status == StateDamaged {
		changed = len(st.Units) > 0
	}
	if changed {
		if sf.Status == StateDamaged {
			if err := quarantine(s.StatePath, time.Now()); err != nil {
				return 0, fmt.Errorf("could not set the damaged unit state aside: %w", err)
			}
		}
		if err := writeFileAtomic(s.StatePath, st.marshal(), 0o600); err != nil {
			return 0, fmt.Errorf("could not write the unit state: %w", err)
		}
	}

	// The state is safe: now the files.
	if s.afterMigrateState != nil {
		s.afterMigrateState()
	}
	n := 0
	var firstErr error
	for _, f := range files {
		cur, err := os.ReadFile(filepath.Join(s.Dir, f.slug+".md"))
		if err != nil || !bytes.Equal(cur, f.raw) {
			continue // edited meanwhile: the next run takes it
		}
		for _, k := range f.keys {
			f.doc.Meta.Delete(k)
		}
		e := newEdit(s.Dir, "", []*doc{f.doc}, stateFile{State: newState()}, "")
		e.dirty[f.slug] = true
		if err := e.write(); err != nil {
			if firstErr == nil {
				firstErr = fmt.Errorf("%s.md: %w", f.slug, err)
			}
			continue
		}
		n++
	}
	return n, firstErr
}

// ownerOf is the unit whose state lists the session ("" for none).
func ownerOf(st *State, sid string) string {
	for _, slug := range sortedStateSlugs(st) {
		if st.Units[slug].hasSession(sid) {
			return slug
		}
	}
	return ""
}

func linkedAnywhere(st *State, sid string) bool {
	for _, u := range st.Units {
		if _, ok := u.TaskSessions[sid]; ok {
			return true
		}
	}
	return false
}

func sortedStateSlugs(st *State) []string {
	out := make([]string, 0, len(st.Units))
	for k := range st.Units {
		out = append(out, k)
	}
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j] < out[j-1]; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

// machineLaunch is a `launch` value in the form the server wrote:
// {folders, flags} and nothing else, as readLaunch accepts it; nil otherwise.
func machineLaunch(v any) *Launch {
	m, ok := toGo(v).(map[string]any)
	if !ok || len(m) != 2 {
		return nil
	}
	if _, ok := m["flags"].([]any); !ok {
		return nil
	}
	if _, ok := m["folders"].([]any); !ok {
		return nil
	}
	return readLaunch(m)
}

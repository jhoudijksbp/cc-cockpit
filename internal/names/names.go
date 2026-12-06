// Package names keeps the names the user gives sessions in the inbox, per
// session ID, on the host. Like a priority, a name follows a resumed session
// (Claude Code keeps the session ID on --resume). A name given here goes
// before the one Claude Code derives (e.g. aws-notulai-5d).
package names

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"cc-cockpit/internal/session"
)

// FileName is the store in cc-cockpit's configuration directory.
const FileName = "names.json"

// Max is the longest name kept, in characters.
const Max = 60

// Store is a JSON file mapping session ID to the user's name for it.
type Store struct {
	Path string

	mu sync.Mutex
	m  map[string]string
}

// Open loads the store at path; a missing file is an empty store.
func Open(path string) (*Store, error) {
	s := &Store{Path: path, m: map[string]string{}}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if len(b) > 0 {
		if err := json.Unmarshal(b, &s.m); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
	}
	return s, nil
}

// Get returns the user's name for the session, "" when none.
func (s *Store) Get(id string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.m[id]
}

// Clean trims a name to one line of at most Max characters.
func Clean(name string) string {
	name = strings.Join(strings.Fields(name), " ")
	if r := []rune(name); len(r) > Max {
		name = strings.TrimSpace(string(r[:Max]))
	}
	return name
}

// Set stores the session's name and writes the file atomically; an empty
// name removes it, so Claude Code's own name shows again.
func (s *Store) Set(id, name string) error {
	if id == "" {
		return errors.New("session has no ID")
	}
	name = Clean(name)
	s.mu.Lock()
	defer s.mu.Unlock()
	if name == "" {
		delete(s.m, id)
	} else {
		s.m[id] = name
	}
	b, err := json.MarshalIndent(s.m, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.Path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.Path), ".names-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(append(b, '\n')); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), s.Path)
}

// Apply puts the user's names on the sessions, in place, and marks them.
func Apply(ss []session.Session, get func(id string) string) {
	for i := range ss {
		if n := get(ss[i].ID); n != "" {
			ss[i].Name, ss[i].Named = n, true
		}
	}
}

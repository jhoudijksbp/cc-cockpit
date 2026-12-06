// Package priority keeps the user's priority per session ID on the host
// (design D5). Claude Code keeps the session ID on --resume, so a priority
// follows a resumed session into its new container.
package priority

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// Default is the priority of a session the user has not set.
const Default = 2

// Highest and Lowest bound the priorities: 1 (P1) matters most.
const (
	Highest = 1
	Lowest  = 9
)

// Store is a JSON file mapping session ID to 1 to 9.
type Store struct {
	Path string

	mu sync.Mutex
	m  map[string]int
}

// Open loads the store at path; a missing file is an empty store.
func Open(path string) (*Store, error) {
	s := &Store{Path: path, m: map[string]int{}}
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

// Get returns the session's priority, Default when not set.
func (s *Store) Get(id string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p, ok := s.m[id]; ok && p >= Highest && p <= Lowest {
		return p
	}
	return Default
}

// Set stores the session's priority and writes the file atomically.
func (s *Store) Set(id string, p int) error {
	if p < Highest || p > Lowest {
		return fmt.Errorf("priority %d: want %d to %d", p, Highest, Lowest)
	}
	if id == "" {
		return errors.New("session has no ID")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.m[id] = p
	b, err := json.MarshalIndent(s.m, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.Path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.Path), ".priorities-*")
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

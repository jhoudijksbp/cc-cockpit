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
	"time"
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

	mu  sync.Mutex
	m   map[string]int
	sig fileSig
}

// Open loads the store at path; a missing file is an empty store.
func Open(path string) (*Store, error) {
	s := &Store{Path: path, m: map[string]int{}}
	if err := s.load(); err != nil {
		return nil, err
	}
	return s, nil
}

// fileSig is what a Store remembers of the file it last read: the TUI inbox
// and `cockpit web` are two processes on one file.
type fileSig struct {
	mod    time.Time
	size   int64
	exists bool
}

func sigOf(path string) fileSig {
	st, err := os.Stat(path)
	if err != nil {
		return fileSig{}
	}
	return fileSig{mod: st.ModTime(), size: st.Size(), exists: true}
}

// load reads the file into the map and remembers its signature. A missing
// file is an empty store. On a read or parse error the map stays as it was.
func (s *Store) load() error {
	sig := sigOf(s.Path)
	m := map[string]int{}
	if sig.exists {
		b, err := os.ReadFile(s.Path)
		if err != nil {
			return err
		}
		if len(b) > 0 {
			if err := json.Unmarshal(b, &m); err != nil {
				return fmt.Errorf("%s: %w", s.Path, err)
			}
		}
	}
	s.m, s.sig = m, sig
	return nil
}

// refresh re-reads the file when another process changed it (mtime or size).
// A file that cannot be read right now keeps the cached map: a half-written
// file must not empty the list. Call with s.mu held.
func (s *Store) refresh() {
	if sigOf(s.Path) != s.sig {
		_ = s.load()
	}
}

// Get returns the session's priority, Default when not set.
func (s *Store) Get(id string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refresh()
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
	s.refresh() // never overwrite another process's change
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
	if err := os.Rename(tmp.Name(), s.Path); err != nil {
		return err
	}
	s.sig = sigOf(s.Path)
	return nil
}

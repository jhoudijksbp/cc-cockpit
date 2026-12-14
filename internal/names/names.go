// Package names keeps the names the user gives sessions in the inbox, per
// session ID, on the host. Like a priority, a name follows a resumed session
// (Claude Code keeps the session ID on --resume). A name given here goes
// before the one Claude Code derives (e.g. billing-api-5d), which only
// shows when it is not automatic (see Automatic).
package names

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"cc-cockpit/internal/presets"
	"cc-cockpit/internal/session"
)

// FileName is the store in cc-cockpit's configuration directory.
const FileName = "names.json"

// Max is the longest name kept, in characters.
const Max = 60

// Store is a JSON file mapping session ID to the user's name for it.
type Store struct {
	Path string

	mu  sync.Mutex
	m   map[string]string
	sig fileSig
}

// Open loads the store at path; a missing file is an empty store.
func Open(path string) (*Store, error) {
	s := &Store{Path: path, m: map[string]string{}}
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
	m := map[string]string{}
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

// Get returns the user's name for the session, "" when none.
func (s *Store) Get(id string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refresh()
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
// name removes it, so the default name shows again.
func (s *Store) Set(id, name string) error {
	if id == "" {
		return errors.New("session has no ID")
	}
	name = Clean(name)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refresh() // never overwrite another process's change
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
	if err := os.Rename(tmp.Name(), s.Path); err != nil {
		return err
	}
	s.sig = sigOf(s.Path)
	return nil
}

// Automatic reports whether name is one a session gets without anyone
// choosing it, so it says nothing the repo does not: Claude Code's own
// `<folder>-<2 hex>` (until /name), or the feed's `<repo>-<first 4 of the ID>`
// for a session without a name. The folder is the base of cwd or the repo from
// session.Place, `_` written as `-`. An empty name is automatic too. A name the
// user chose that happens to look like this (`billing-api-ab` in a billing-api
// folder) counts as automatic: it cannot be told apart.
func Automatic(name, cwd, id string) bool {
	if name == "" {
		return true
	}
	repo, _ := session.Place(cwd)
	for _, f := range []string{filepath.Base(cwd), repo} {
		f = strings.ReplaceAll(f, "_", "-")
		rest, ok := strings.CutPrefix(name, f+"-")
		if !ok || f == "" {
			continue
		}
		if len(rest) == 2 && isHex(rest) {
			return true
		}
		if id != "" && rest == id[:min(4, len(id))] {
			return true
		}
	}
	return false
}

func isHex(s string) bool {
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

// Default is the name a session has when nobody named it: the first preset
// (file order) for its repo, named by its name or, without one, its label,
// else the repo's name.
func Default(ps []presets.Preset, cwd string) string {
	repo, _ := session.Place(cwd)
	if p, ok := presets.ForRepo(ps, repo); ok {
		return p.Label()
	}
	return repo
}

// Apply sets the name each session shows, in place: the user's (marked
// Named), else Claude's when it is not automatic, else the default name from
// the presets (nil presets: the repo's name).
func Apply(ss []session.Session, get func(id string) string, ps []presets.Preset) {
	for i := range ss {
		s := &ss[i]
		switch n := get(s.ID); {
		case n != "":
			s.Name, s.Named = n, true
		case Automatic(s.Name, s.Cwd, s.ID):
			s.Name = Default(ps, s.Cwd)
		}
	}
}

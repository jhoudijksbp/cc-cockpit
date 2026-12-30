// Package history remembers the Claude sessions the cockpit has seen live:
// their title, the unit they were in and how their launcher was started, so
// that an ended session can be resumed from the page (`claude --resume`).
//
// The file is the one the Python helper writes too (`.cockpit-sessions.json`:
// {"sessions": {<id>: {title, unit, repo, worktree, launch, lastSeen}}}), so
// both can run against it; the last writer wins.
package history

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	// Days is how long an ended session can be resumed after it was last seen.
	Days = 14
	// Max is the most sessions kept.
	Max = 300
	// MaxRecent is how many ended sessions are listed per unit.
	MaxRecent = 8
	// Flush is how often last-seen times reach the file at least.
	Flush = 5 * time.Minute
	// ObserveEvery is how often the observer looks at the feed.
	ObserveEvery = 30 * time.Second
	// EndedAfter is how long the feed must not list a session before it counts
	// as ended, unless the feed confirmed its end (Confirm).
	EndedAfter = 90 * time.Second
	// ResumeGuard is the window in which one session is resumed once.
	ResumeGuard = 60 * time.Second
)

const stampFormat = "2006-01-02T15:04:05Z"

// SessionIDRe is what a Claude session ID looks like; it is typed into a shell.
var SessionIDRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{7,99}$`)

// Launch is how a session's launcher was started.
type Launch struct {
	Flags   []string `json:"flags"`
	Folders []string `json:"folders"`
}

// Cache is what the prompt cache of a session depends on. The price of loading
// it again is not kept: it is computed when shown, with the prices of then.
type Cache struct {
	Context    int64     `json:"context"`
	LastAnswer time.Time `json:"lastAnswer"`
	Model      string    `json:"model"`
	OneHour    bool      `json:"oneHour"`
}

// Expires is when the cache runs out: an hour after the last answer, or five
// minutes when the model wrote nothing to the 1-hour cache.
func (c Cache) Expires() time.Time {
	ttl := 5 * time.Minute
	if c.OneHour {
		ttl = time.Hour
	}
	return c.LastAnswer.Add(ttl)
}

// Entry is one remembered session.
// The fields are in the key order the helper writes (sorted).
type Entry struct {
	Cache    *Cache  `json:"cache,omitempty"`
	Launch   *Launch `json:"launch"`
	LastSeen string  `json:"lastSeen"`
	Repo     string  `json:"repo"`
	Title    string  `json:"title"`
	Unit     string  `json:"unit"`
	Worktree string  `json:"worktree"`
}

// Seen is a live session as the observer reports it.
type Seen struct {
	ID, Title, Unit, Repo, Worktree string
	// Launch is how its launcher was started; nil keeps what was known.
	Launch *Launch
	// Cache is nil without stats, which keeps what was known.
	Cache *Cache
}

// Store is the history, in memory and in its file (when it has a path).
type Store struct {
	path string
	now  func() time.Time

	mu      sync.Mutex
	entries map[string]Entry
	live    map[string]bool
	saved   time.Time
	resumed map[string]time.Time
	// confirmed are sessions whose end the feed saw for certain (in memory only).
	confirmed map[string]bool
}

// Open reads the history file; a missing or unreadable file is an empty
// history, and entries that do not look right are skipped. path "" keeps the
// history in memory only. now defaults to time.Now.
func Open(path string, now func() time.Time) *Store {
	if now == nil {
		now = time.Now
	}
	s := &Store{path: path, now: now, entries: map[string]Entry{}, live: map[string]bool{}, resumed: map[string]time.Time{}, confirmed: map[string]bool{}}
	s.load()
	return s
}

func okStrs(v []string) bool { return v != nil }

func (s *Store) load() {
	if s.path == "" {
		return
	}
	b, err := os.ReadFile(s.path)
	if err != nil {
		return
	}
	var raw struct {
		Sessions map[string]json.RawMessage `json:"sessions"`
	}
	if json.Unmarshal(b, &raw) != nil {
		return
	}
	for id, r := range raw.Sessions {
		var e struct {
			Title    *string `json:"title"`
			Unit     *string `json:"unit"`
			Repo     *string `json:"repo"`
			Worktree *string `json:"worktree"`
			Launch   *struct {
				Folders []string `json:"folders"`
				Flags   []string `json:"flags"`
			} `json:"launch"`
			LastSeen *string `json:"lastSeen"`
			// Raw: a bad cache must not drop the entry.
			Cache json.RawMessage `json:"cache"`
		}
		if !SessionIDRe.MatchString(id) || json.Unmarshal(r, &e) != nil || e.Unit == nil || e.LastSeen == nil {
			continue
		}
		if _, ok := ParseStamp(*e.LastSeen); !ok {
			continue
		}
		ent := Entry{Unit: *e.Unit, LastSeen: *e.LastSeen}
		if e.Title != nil {
			ent.Title = *e.Title
		}
		if e.Repo != nil {
			ent.Repo = *e.Repo
		}
		if e.Worktree != nil {
			ent.Worktree = *e.Worktree
		}
		if e.Launch != nil && len(e.Launch.Folders) > 0 && okStrs(e.Launch.Folders) && okStrs(e.Launch.Flags) {
			ent.Launch = &Launch{Folders: e.Launch.Folders, Flags: e.Launch.Flags}
		}
		var c Cache
		if json.Unmarshal(e.Cache, &c) == nil && c.Context > 0 && !c.LastAnswer.IsZero() {
			ent.Cache = &c
		}
		s.entries[id] = ent
	}
}

// ParseStamp reads a timestamp of the file (RFC 3339, with or without a zone).
func ParseStamp(v string) (time.Time, bool) {
	if v == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05", "2006-01-02T15:04:05.999999999"} {
		if t, err := time.ParseInLocation(layout, v, time.UTC); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

func sameLaunch(a, b *Launch) bool {
	if a == nil || b == nil {
		return a == b
	}
	return strings.Join(a.Folders, "\x00") == strings.Join(b.Folders, "\x00") &&
		strings.Join(a.Flags, "\x00") == strings.Join(b.Flags, "\x00")
}

// Observe remembers every live session. Call it only with a working feed (a
// session the feed fails to list would look ended) and without the sessions of
// the "Which unit?" group. It writes the file when something changed, a
// session ended, or Flush has passed.
func (s *Store) Observe(seen []Seen) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	stamp := now.UTC().Format(stampFormat)
	changed := false
	live := map[string]bool{}
	for _, v := range seen {
		if !SessionIDRe.MatchString(v.ID) || strings.HasPrefix(v.ID, "pid:") || strings.HasPrefix(v.ID, "tty:") {
			continue
		}
		live[v.ID] = true
		delete(s.confirmed, v.ID) // runs (again)
		old, had := s.entries[v.ID]
		e := Entry{Title: v.Title, Unit: v.Unit, Repo: v.Repo, Worktree: v.Worktree, Launch: v.Launch, Cache: v.Cache, LastSeen: stamp}
		if e.Launch == nil {
			e.Launch = old.Launch
		}
		if e.Cache == nil {
			e.Cache = old.Cache
		}
		// A new cache alone does not count: it changes with every answer.
		if !had || old.Title != e.Title || old.Unit != e.Unit || old.Repo != e.Repo || old.Worktree != e.Worktree ||
			!sameLaunch(old.Launch, e.Launch) {
			changed = true
		}
		s.entries[v.ID] = e
	}
	for id := range s.live {
		if !live[id] {
			changed = true // a session ended: its end time counts
		}
	}
	s.live = live
	cutoff := now.Add(-Days * 24 * time.Hour)
	type kv struct {
		id string
		e  Entry
		at time.Time
	}
	var keep []kv
	for id, e := range s.entries {
		at, _ := ParseStamp(e.LastSeen)
		if at.After(cutoff) {
			keep = append(keep, kv{id, e, at})
		}
	}
	sort.Slice(keep, func(i, j int) bool {
		if !keep[i].at.Equal(keep[j].at) {
			return keep[i].at.After(keep[j].at)
		}
		return keep[i].id < keep[j].id
	})
	if len(keep) > Max {
		keep = keep[:Max]
	}
	if len(keep) != len(s.entries) {
		s.entries = map[string]Entry{}
		for _, k := range keep {
			s.entries[k.id] = k.e
		}
		changed = true
	}
	if s.path != "" && (changed || s.saved.IsZero() || now.Sub(s.saved) >= Flush) {
		if s.save() == nil {
			s.saved = now
		} // else: try again on the next pass
	}
}

// save writes the file atomically: sorted keys and one-space indent, like the helper.
func (s *Store) save() error {
	b, err := json.MarshalIndent(map[string]any{"sessions": s.entries}, "", " ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	tmp := filepath.Join(filepath.Dir(s.path), "."+filepath.Base(s.path)+".tmp")
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, s.path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// Rekey moves ended sessions with their unit when an auto group became a unit
// file or a unit was merged (from -> to); the file is written on the next pass.
func (s *Store) Rekey(moves map[string]string) {
	if len(moves) == 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, e := range s.entries {
		if to, ok := moves[e.Unit]; ok {
			e.Unit = to
			s.entries[id] = e
		}
	}
	s.saved = time.Time{}
}

// Confirm notes sessions whose end the feed confirmed (session.Snapshot.Ended):
// they count as ended at once, without the EndedAfter wait. Pass the feed's
// whole list each time: it replaces the last one. A session seen live again
// is no longer confirmed.
func (s *Store) Confirm(ids []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.confirmed = map[string]bool{}
	for _, id := range ids {
		if _, ok := s.entries[id]; ok {
			s.confirmed[id] = true
		}
	}
}

// Confirmed says whether the feed confirmed the session's end.
func (s *Store) Confirmed(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.confirmed[id]
}

// Get is the entry of a session.
func (s *Store) Get(id string) (Entry, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.entries[id]
	return e, ok
}

// Ended is one ended session of a unit.
type Ended struct {
	ID    string
	Entry Entry
	At    time.Time
}

// EndedIn lists the sessions last seen in the unit group that no longer run,
// newest first (at most MaxRecent). Sessions that were seen less than
// EndedAfter ago (unless their end is confirmed), or longer than Days ago,
// are left out.
func (s *Store) EndedIn(key string, live map[string]bool) []Ended {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	cutoff := now.Add(-Days * 24 * time.Hour)
	var out []Ended
	for id, e := range s.entries {
		at, ok := ParseStamp(e.LastSeen)
		if e.Unit != key || live[id] || !ok || at.Before(cutoff) || (now.Sub(at) < EndedAfter && !s.confirmed[id]) {
			continue
		}
		out = append(out, Ended{id, e, at})
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].At.Equal(out[j].At) {
			return out[i].At.After(out[j].At)
		}
		return out[i].ID < out[j].ID
	})
	if len(out) > MaxRecent {
		out = out[:MaxRecent]
	}
	return out
}

// StartResume checks that the session may be resumed now: it is known, was last
// seen longer than EndedAfter ago and is not being resumed already. The reason
// is "" when it may; MarkResumed then starts the guard window. A confirmed end
// (Confirm) and a restart (the user quit the session on purpose, and the caller
// has just checked the feed no longer lists it) skip the EndedAfter wait; the
// guard window always applies.
func (s *Store) StartResume(id string, restart bool) (Entry, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.entries[id]
	if !ok || !SessionIDRe.MatchString(id) {
		return Entry{}, "the cockpit has no record of this session"
	}
	now := s.now()
	if at, ok := ParseStamp(e.LastSeen); ok && !restart && !s.confirmed[id] && now.Sub(at) < EndedAfter {
		return Entry{}, "this session was running moments ago; if it really ended, try again in a minute"
	}
	if t, ok := s.resumed[id]; ok && now.Sub(t) < ResumeGuard {
		return Entry{}, "this session is already being resumed; its tab should appear shortly"
	}
	return e, ""
}

// MarkResumed starts the guard window of a resume that was opened, and
// remembers the launch it was opened with (nil keeps what was known): the
// next Restart form starts from it even when the launcher of the new process
// cannot be found by its terminal.
func (s *Store) MarkResumed(id string, l *Launch) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	if e, ok := s.entries[id]; ok && l != nil && len(l.Folders) > 0 && !sameLaunch(e.Launch, l) {
		e.Launch = &Launch{Folders: append([]string{}, l.Folders...), Flags: append([]string{}, l.Flags...)}
		s.entries[id] = e
		s.saved = time.Time{} // written on the next pass
	}
	for k, t := range s.resumed {
		if now.Sub(t) >= ResumeGuard {
			delete(s.resumed, k)
		}
	}
	s.resumed[id] = now
}

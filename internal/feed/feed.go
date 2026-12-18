// Package feed builds the snapshot of live Claude Code sessions and serves it
// over HTTP (design D2, D3). It only reads: the sessions directory,
// claude-docker's session registry and /proc.
package feed

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"cc-cockpit/internal/agents"
	"cc-cockpit/internal/procfs"
	"cc-cockpit/internal/session"
	"cc-cockpit/internal/transcript"
)

// staleAfter hides state files this old when liveness cannot be determined
// (fallback of design D3).
const staleAfter = 7 * 24 * time.Hour

// Feed holds the latest snapshot.
type Feed struct {
	SessionsDir string
	// RegistryDir is claude-docker's session registry (sessions.d): a
	// directory per container that keeps its sessions apart from the others;
	// empty means none.
	RegistryDir string
	ProcRoot    string
	// ProjectsDir holds the transcripts (design S1); empty means no stats.
	ProjectsDir string
	// TeamsDir holds Claude Code's agent teams; empty means no teammates.
	TeamsDir string
	Now      func() time.Time

	mu     sync.RWMutex
	snap   session.Snapshot
	err    error
	reader transcript.Reader    // used by Refresh only, from one goroutine
	agents agents.Reader        // likewise
	seen   map[string]Ref       // likewise: the sessions Ends may confirm next
	ended  map[string]time.Time // likewise: confirmed ends, kept EndedKeep
}

// EndedKeep is how long a confirmed end stays in the snapshot: long enough
// for the cockpit, which looks every 30 seconds, to see it.
const EndedKeep = 10 * time.Minute

// Build reads the state files and /proc once and returns a snapshot.
func Build(files []session.File, tab procfs.Table, tabErr error, now time.Time) session.Snapshot {
	snap := session.Snapshot{GeneratedAt: now, Liveness: session.Live, Sessions: []session.Session{}}
	known := tabErr == nil && tab.HostView
	if !known {
		snap.Liveness = session.Unknown
	}
	for _, f := range files {
		s := session.Session{
			ID: f.SessionID, PID: f.PID, Name: f.Name, Cwd: f.Cwd,
			Status: f.Status, WaitingFor: f.WaitingFor, Since: f.StatusUpdatedAt,
			Started: f.StartedAt,
		}
		if known {
			id, ok := tab.Procs[procfs.Key{StartTime: f.ProcStart, NSPID: f.PID}]
			if !ok || f.ProcStart == "" || (f.Container != "" && session.RegistryName(id) != f.Container) {
				continue // the session's process no longer runs
			}
			s.ContainerID, s.ProcStart = id, f.ProcStart
			s.Liveness = session.Live
		} else {
			if !f.ModTime.IsZero() && now.Sub(f.ModTime) > staleAfter {
				continue
			}
			s.Liveness = session.Unknown
		}
		if s.Status == session.Shell {
			s.Status = session.Background // Claude goes on when the shell ends
		}
		if s.Status != session.Waiting {
			s.WaitingFor = ""
		}
		snap.Sessions = append(snap.Sessions, s)
	}
	sort.Slice(snap.Sessions, func(i, j int) bool { return snap.Sessions[i].ID < snap.Sessions[j].ID })
	return snap
}

// attachAgents adds each session's subagents and teammates.
func (f *Feed) attachAgents(snap *session.Snapshot, now time.Time) {
	cwds, live := map[string]int{}, map[string]bool{}
	for _, s := range snap.Sessions {
		cwds[s.Cwd]++
		live[s.ID] = true
	}
	f.agents.Begin(f.TeamsDir)
	for i := range snap.Sessions {
		s := &snap.Sessions[i]
		s.Agents = f.agents.For(now, agents.Session{ID: s.ID, Cwd: s.Cwd, Transcript: f.reader.Path(s.ID),
			Started: s.Started, SameCwd: cwds[s.Cwd], LiveIDs: live})
	}
	f.agents.End(now)
}

// Refresh rebuilds the snapshot.
func (f *Feed) Refresh() {
	now := time.Now
	if f.Now != nil {
		now = f.Now
	}
	files, registry, err := f.read(now())
	tab, tabErr := procfs.Scan(f.ProcRoot)
	files, tab = WithoutWorkers(files, tab)
	snap := Build(files, tab, tabErr, now())
	// Sessions whose state file is shared take their state from the
	// transcript; those that lost their file are added.
	fromTranscript := map[string]bool{}
	if tabErr == nil && tab.HostView {
		shared, unfiled := Shared(files, tab, registry)
		for _, p := range unfiled {
			// No file at all, for instance after the session that wrote
			// it ended: shown only when the process tells its session.
			id := f.sessionOf(p)
			switch {
			case id == "":
			case !has(snap.Sessions, id):
				snap.Sessions = append(snap.Sessions, session.Session{
					ID: id, PID: p.Key.NSPID, ProcStart: p.Key.StartTime, ContainerID: p.Container, Liveness: session.Live, Since: snap.GeneratedAt,
				})
				fromTranscript[id] = true
			default:
				// Another process (with a file) already runs this session:
				// a copy. Kept, never dropped: it may be the one that works.
				snap.Sessions = append(snap.Sessions, copyRow(id, p.Container, p.Key.NSPID, snap.GeneratedAt))
			}
		}
		for _, g := range shared {
			snap.Sessions = f.sharedSessions(snap, g, fromTranscript)
		}
		sort.Slice(snap.Sessions, func(i, j int) bool { return snap.Sessions[i].ID < snap.Sessions[j].ID })
	}
	if f.ProjectsDir != "" {
		live := map[string]bool{}
		for i, s := range snap.Sessions {
			live[s.ID] = true
			if st, ok := f.reader.Stats(f.ProjectsDir, s.ID); ok {
				snap.Sessions[i].Stats = &st
			}
		}
		f.reader.Keep(live)
	}
	for i := range snap.Sessions {
		s := &snap.Sessions[i]
		if fromTranscript[s.ID] {
			fromStats(s)
		} else {
			preferNewerTranscript(s)
		}
	}
	markCopies(&snap)
	// After fromStats: a session without a state file only gets its cwd from
	// the transcript there, and the team fallback matches on that cwd.
	if f.ProjectsDir != "" {
		f.attachAgents(&snap, now())
	}
	for i := range snap.Sessions {
		inBackground(&snap.Sessions[i])
	}
	f.noteEnds(&snap, files, tab, registry, err == nil && tabErr == nil && tab.HostView, now())
	f.mu.Lock()
	f.snap, f.err = snap, err
	f.mu.Unlock()
}

// read reads the state files of the shared sessions directory and of the
// registry, and the containers that publish to the registry. A sessions
// directory that does not exist is no error when the registry does: a volume
// that only ever saw containers with a registry may have none.
func (f *Feed) read(now time.Time) ([]session.File, []string, error) {
	files, err := session.ReadDir(f.SessionsDir)
	if f.RegistryDir == "" {
		return files, nil, err
	}
	reg, live, regErr := session.ReadRegistry(f.RegistryDir, now)
	if regErr != nil {
		return append(files, reg...), live, regErr
	}
	if errors.Is(err, fs.ErrNotExist) {
		if _, statErr := os.Stat(f.RegistryDir); statErr == nil {
			err = nil
		}
	}
	return append(files, reg...), live, err
}

// WithoutWorkers leaves out the background jobs and spare processes Claude
// Code runs (session.File.Worker): their state files, and their processes
// among the Claude ones, so a worker is neither served as a session nor
// taken for one whose file it shares a PID with.
func WithoutWorkers(files []session.File, tab procfs.Table) ([]session.File, procfs.Table) {
	workers := map[procfs.Key]bool{}
	kept := files[:0:0]
	for _, f := range files {
		if f.Worker() {
			workers[procfs.Key{StartTime: f.ProcStart, NSPID: f.PID}] = true
			continue
		}
		kept = append(kept, f)
	}
	if len(workers) == 0 {
		return files, tab
	}
	claude := tab.Claude[:0:0]
	for _, p := range tab.Claude {
		if !workers[p.Key] {
			claude = append(claude, p)
		}
	}
	tab.Claude = claude
	return kept, tab
}

// Group is a state file that more than one Claude process writes, with all
// the processes of its PID.
type Group struct {
	File  session.File
	Procs []procfs.Proc
}

// Shared finds the state files more than one Claude process writes. Claude
// Code names the file after its PID inside the container, and two containers
// started the same way (one preset, twice) give Claude the same PID. A new
// session writes the whole file, the other only updates its state in it, and
// /clear only its session ID. So the file tells neither session's state, and
// its session ID may be either one's, whatever procStart says. unfiled are the
// processes for whose PID there is no file.
//
// registry are the containers that publish their state files to claude-docker's
// registry (session.File.Container). Such a container has a directory of its
// own, so its files are matched only to its own processes, and its processes
// never to a file in the shared directory: one left there is an old one.
func Shared(files []session.File, tab procfs.Table, registry []string) (shared []Group, unfiled []procfs.Proc) {
	type slot struct {
		container string // registry container, "" for the shared directory
		pid       int
	}
	publishes := map[string]bool{}
	for _, c := range registry {
		publishes[c] = true
	}
	source := func(p procfs.Proc) string {
		if c := session.RegistryName(p.Container); c != "" && publishes[c] {
			return c
		}
		return ""
	}
	byPID := map[slot][]procfs.Proc{}
	for _, p := range tab.Claude {
		k := slot{source(p), p.Key.NSPID}
		byPID[k] = append(byPID[k], p)
	}
	filed := map[slot]bool{}
	for _, f := range files {
		filed[slot{f.Container, f.PID}] = true
	}
	for _, p := range tab.Claude {
		if !filed[slot{source(p), p.Key.NSPID}] {
			unfiled = append(unfiled, p)
		}
	}
	for _, f := range files {
		key := procfs.Key{StartTime: f.ProcStart, NSPID: f.PID}
		procs := byPID[slot{f.Container, f.PID}]
		for _, p := range procs {
			if p.Key != key {
				shared = append(shared, Group{File: f, Procs: procs})
				break
			}
		}
	}
	return shared, unfiled
}

// sessionOf tells the session a process runs now, "" when it cannot be told:
// the one its open files name, followed through /clear.
func (f *Feed) sessionOf(p procfs.Proc) string {
	id := procfs.SessionID(f.ProcRoot, p.HostPID)
	if id != "" && f.ProjectsDir != "" {
		id = f.reader.Current(f.ProjectsDir, id)
	}
	return id
}

// sharedSessions replaces the session of a shared state file by one per
// process, each with the state of its transcript. A process that tells no
// session is taken to run the file's one when it is the process procStart
// names and no other process runs it; otherwise it is served as unknown.
func (f *Feed) sharedSessions(snap session.Snapshot, g Group, fromTranscript map[string]bool) []session.Session {
	key := procfs.Key{StartTime: g.File.ProcStart, NSPID: g.File.PID}
	var fileSession *session.Session
	out := snap.Sessions[:0:0]
	for _, s := range snap.Sessions {
		if s.ID == g.File.SessionID && s.PID == g.File.PID && fileSession == nil {
			fileSession = &s
			continue
		}
		out = append(out, s)
	}
	ids := make([]string, len(g.Procs))
	claimed := map[string]bool{}
	for i, p := range g.Procs {
		ids[i] = f.sessionOf(p)
		claimed[ids[i]] = true
	}
	for i, p := range g.Procs {
		s := session.Session{
			ID: ids[i], PID: p.Key.NSPID, ProcStart: p.Key.StartTime, ContainerID: p.Container, Liveness: session.Live, Since: snap.GeneratedAt,
		}
		switch {
		case s.ID == g.File.SessionID && fileSession != nil:
			s = *fileSession
			s.ContainerID, s.ProcStart = p.Container, p.Key.StartTime
			if p.Key != key {
				s.Started = time.Time{} // the file's start is another process's
			}
		case s.ID == "" && p.Key == key && fileSession != nil && !claimed[g.File.SessionID]:
			s = *fileSession
		}
		if s.ID != "" && has(out, s.ID) {
			s = copyRow(s.ID, p.Container, p.Key.NSPID, snap.GeneratedAt) // a second process on this session
		} else if s.ID == "" {
			// Running, but which session it is cannot be told.
			s = session.Session{
				ID: fmt.Sprintf("pid:%.12s:%d", p.Container, p.Key.NSPID), PID: p.Key.NSPID,
				ContainerID: p.Container, Liveness: session.Live, Since: snap.GeneratedAt, Status: "unknown",
			}
		} else {
			fromTranscript[s.ID] = true
		}
		out = append(out, s)
	}
	return out
}

// applyTurn sets a session's state and its time from the turn of its transcript.
func applyTurn(s *session.Session, st *transcript.Stats) {
	switch st.Turn {
	case transcript.TurnWaiting:
		s.Status, s.WaitingFor = session.Waiting, "a question"
	case transcript.TurnBusy:
		s.Status, s.WaitingFor = session.Busy, ""
	default: // ended, or no turn yet: waits for a prompt
		s.Status, s.WaitingFor = session.Idle, ""
	}
	if !st.TurnSince.IsZero() {
		s.Since = st.TurnSince
	}
}

// preferNewerTranscript lets the transcript overrule a state file that says
// busy while the transcript's last change of turn is newer. Claude Code leaves
// a state file behind when its process stops writing it (seen 2026-12-08: busy
// for a week after the turn had ended). A waiting or idle file always wins:
// a permission prompt and an open question are not in the transcript (Claude
// Code writes a question only once it is answered), and an idle file is the
// process's own word that its turn is over.
func preferNewerTranscript(s *session.Session) {
	st := s.Stats
	if s.Status != session.Busy || st == nil || st.TurnSince.IsZero() || !st.TurnSince.After(s.Since) {
		return
	}
	switch st.Turn {
	case transcript.TurnWaiting, transcript.TurnIdle:
		applyTurn(s, st)
	}
}

// fromStats sets a session's state, and what the state file would have told,
// from its transcript. Without a transcript its state is unknown.
func fromStats(s *session.Session) {
	st := s.Stats
	if st == nil {
		s.Status, s.WaitingFor = "unknown", ""
		return
	}
	applyTurn(s, st)
	if s.Cwd == "" {
		s.Cwd = st.Cwd
	}
	if s.Name == "" {
		repo, _ := session.Place(s.Cwd)
		s.Name = strings.ReplaceAll(filepath.Base(repo), "_", "-") + "-" + s.ID[:min(4, len(s.ID))]
	}
}

// copyRow is a second process on session id, under its own ID so that it is
// a row of its own (with its own container, so its own tab).
func copyRow(id, container string, pid int, at time.Time) session.Session {
	return session.Session{
		ID: fmt.Sprintf("pid:%.12s:%d", container, pid), CopyOf: id, PID: pid,
		ContainerID: container, Liveness: session.Live, Since: at, Status: "unknown",
	}
}

// markCopies handles sessions that run in more than one process. Two state
// files can name the same session (each becomes a row with that ID), and a
// process without a file can run a session another file claims (copyRow).
// Every copy gets Copies and status unknown (the shared transcript cannot say
// which copy works, and a state file may be stale or missing); those beyond
// the first get their own pid: ID. They are never merged or dropped: the user
// closes the one they don't want.
func markCopies(snap *session.Snapshot) {
	byID := map[string][]int{}
	for i, s := range snap.Sessions {
		id := s.ID
		if s.CopyOf != "" {
			id = s.CopyOf
		}
		byID[id] = append(byID[id], i)
	}
	changed := false
	for id, idx := range byID {
		if len(idx) < 2 {
			continue
		}
		changed = true
		first := -1
		for _, i := range idx {
			if snap.Sessions[i].CopyOf == "" && first < 0 {
				first = i
			}
		}
		for _, i := range idx {
			s := &snap.Sessions[i]
			if i != first && s.CopyOf == "" {
				s.CopyOf, s.ID = id, fmt.Sprintf("pid:%.12s:%d", s.ContainerID, s.PID)
			}
			if first >= 0 && i != first {
				f := snap.Sessions[first]
				if s.Cwd == "" {
					s.Cwd = f.Cwd
				}
				if s.Name == "" {
					s.Name = f.Name
				}
				if s.Stats == nil {
					s.Stats = f.Stats
				}
			}
			s.Copies, s.Status, s.WaitingFor, s.Tasks = len(idx), "unknown", "", 0
		}
	}
	if changed {
		sort.Slice(snap.Sessions, func(i, j int) bool { return snap.Sessions[i].ID < snap.Sessions[j].ID })
	}
}

// inBackground marks a session whose turn ended while background tasks it
// started, or its agents, still work: Claude goes on by itself when they
// finish, so it is not the user's turn yet. Tasks from before the process
// started died with the previous one (a resumed session) and do not count. A
// stuck agent keeps it the user's turn. A session whose state file already
// says so (session.Shell) only gets its count of tasks.
func inBackground(s *session.Session) {
	if s.Status != session.Idle && s.Status != session.Background {
		return
	}
	n := 0
	if s.Stats != nil {
		for _, at := range s.Stats.Tasks {
			if s.Started.IsZero() || !at.Before(s.Started) {
				n++
			}
		}
	}
	if s.Status == session.Background {
		s.Tasks = n
		return
	}
	working := false
	for _, a := range s.Agents {
		if a.Stuck {
			return
		}
		working = working || session.Working(a.Status)
	}
	if n > 0 || working {
		s.Status, s.Tasks = session.Background, n
	}
}

func has(ss []session.Session, id string) bool {
	for _, s := range ss {
		if s.ID == id {
			return true
		}
	}
	return false
}

// Snapshot returns the latest snapshot and the error of reading the sessions
// directory, if any.
func (f *Feed) Snapshot() (session.Snapshot, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return f.snap, f.err
}

// Run refreshes every interval until ctx ends.
func (f *Feed) Run(ctx context.Context, interval time.Duration) {
	f.Refresh()
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			f.Refresh()
		}
	}
}

// ServeHTTP serves GET /sessions with the latest snapshot.
func (f *Feed) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/sessions" {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	snap, err := f.Snapshot()
	if err != nil {
		http.Error(w, "cannot read the sessions directory: "+err.Error(), http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(snap)
}

// Ref is the process of a session in a container that publishes to the
// registry: the registry directory name, and the process's PID and procStart.
// Left is when the session left the snapshot without a confirmed end (zero
// while it is listed).
type Ref struct {
	Container, ProcStart string
	PID                  int
	Left                 time.Time
}

// Ends tells which of the sessions seen in the last snapshot (prev) ended
// for certain, and which of this snapshot's sessions it may confirm next
// time. An end is confirmed when the session ran in a container that
// publishes to claude-docker's registry, so no other container's state file
// can stand in for its own, and now:
//   - the snapshot lists it nowhere (not as a copy either),
//   - the container's directory has no state file of that process (gone, or
//     another procStart), and
//   - no Claude process with that PID runs in the container (after /clear the
//     process runs on under another ID: not confirmed).
//
// These need not all happen in one refresh: Claude's process exits a few
// seconds before the container's copy of its state file goes (the registry
// directory goes stale). A session that left the list is checked again on
// every refresh until its end is confirmed, for at most EndedKeep.
//
// A session that is just not listed (a feed that dropped it for a moment, a
// container on an older image) is not confirmed; the cockpit then waits as
// before. Sessions that run as copies are never confirmed.
func Ends(prev map[string]Ref, snap session.Snapshot, files []session.File, tab procfs.Table, registry []string, now time.Time) (ended []string, next map[string]Ref) {
	publishes := map[string]bool{}
	for _, c := range registry {
		publishes[c] = true
	}
	listed := map[string]bool{}
	next = map[string]Ref{}
	for _, s := range snap.Sessions {
		listed[s.ID] = true
		if s.CopyOf != "" {
			listed[s.CopyOf] = true
		}
		c := session.RegistryName(s.ContainerID)
		if s.Copies > 1 || s.CopyOf != "" || s.ProcStart == "" || c == "" || !publishes[c] {
			continue
		}
		next[s.ID] = Ref{Container: c, ProcStart: s.ProcStart, PID: s.PID}
	}
	for id, r := range prev {
		if listed[id] {
			continue
		}
		gone := true
		for _, f := range files {
			if f.Container == r.Container && f.PID == r.PID && f.ProcStart == r.ProcStart {
				gone = false
			}
		}
		for _, p := range tab.Claude {
			if session.RegistryName(p.Container) == r.Container && p.Key.NSPID == r.PID {
				gone = false
			}
		}
		switch {
		case gone:
			ended = append(ended, id)
		case r.Left.IsZero():
			r.Left = now
			next[id] = r
		case now.Sub(r.Left) < EndedKeep:
			next[id] = r
		}
	}
	sort.Strings(ended)
	return ended, next
}

// noteEnds adds the confirmed ends of the last EndedKeep to the snapshot. ok
// says the snapshot was built from a full read (state files, registry and a
// host view of /proc); without one nothing is confirmed, and the sessions seen
// are forgotten.
func (f *Feed) noteEnds(snap *session.Snapshot, files []session.File, tab procfs.Table, registry []string, ok bool, now time.Time) {
	if f.ended == nil {
		f.ended = map[string]time.Time{}
	}
	if ok {
		var ended []string
		ended, f.seen = Ends(f.seen, *snap, files, tab, registry, now)
		for _, id := range ended {
			f.ended[id] = now
		}
	} else {
		f.seen = nil
	}
	for _, s := range snap.Sessions {
		delete(f.ended, s.ID) // runs again (resumed)
		delete(f.ended, s.CopyOf)
	}
	for id, at := range f.ended {
		if now.Sub(at) > EndedKeep {
			delete(f.ended, id)
		}
	}
	for id, at := range f.ended {
		snap.Ended = append(snap.Ended, session.Ended{ID: id, At: at})
	}
	sort.Slice(snap.Ended, func(i, j int) bool { return snap.Ended[i].ID < snap.Ended[j].ID })
}

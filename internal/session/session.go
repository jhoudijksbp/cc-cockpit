// Package session reads the state files Claude Code keeps per running session
// (/root/.claude/sessions/<pid>.json, or the copies claude-docker publishes in
// /root/.claude/sessions.d/<container>/) and defines the snapshot the feed
// serves.
//
// The file format is internal to Claude Code and undocumented, so parsing is
// tolerant: unknown fields are ignored and missing ones stay empty.
package session

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"cc-cockpit/internal/transcript"
)

// States as Claude Code writes them.
const (
	Waiting = "waiting"
	Idle    = "idle"
	Busy    = "busy"
)

// Background is set by the feed, never by Claude Code: the turn ended, but
// Claude waits on background tasks it started (shell commands, agents) and
// goes on by itself when they finish.
const Background = "background"

// Liveness of a session or of a whole snapshot.
const (
	Live    = "live"
	Unknown = "unknown"
)

// File is one session state file as Claude Code writes it.
type File struct {
	Path            string
	PID             int
	SessionID       string
	Name            string
	Cwd             string
	Status          string
	WaitingFor      string
	StatusUpdatedAt time.Time
	ProcStart       string
	StartedAt       time.Time
	ModTime         time.Time
	// Kind is "interactive" for a session the user started, "bg" for a
	// background job Claude Code runs for one.
	Kind string
	// Spare marks a process Claude Code keeps ready for the next background
	// job: it runs no session yet.
	Spare bool
	// Container is the registry directory the file came from: the container's
	// hostname, which claude-docker leaves at the first 12 characters of its
	// ID. "" for a file in the shared sessions directory.
	Container string
}

// Worker tells a background job or a spare process: Claude Code's own
// helpers, not a session the user runs.
func (f File) Worker() bool {
	return f.Kind == "bg" || f.Spare
}

// raw mirrors the JSON; numbers that may come as strings use flex.
type raw struct {
	PID             flex   `json:"pid"`
	SessionID       string `json:"sessionId"`
	Name            string `json:"name"`
	Cwd             string `json:"cwd"`
	Status          string `json:"status"`
	WaitingFor      string `json:"waitingFor"`
	StatusUpdatedAt flex   `json:"statusUpdatedAt"`
	UpdatedAt       flex   `json:"updatedAt"`
	ProcStart       flex   `json:"procStart"`
	StartedAt       flex   `json:"startedAt"`
	Kind            string `json:"kind"`
	Spare           bool   `json:"spare"`
}

// flex accepts a JSON number or string and keeps its text.
type flex string

func (f *flex) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(b))
	if s == "null" {
		*f = ""
		return nil
	}
	if unq, err := strconv.Unquote(s); err == nil {
		s = unq
	}
	*f = flex(s)
	return nil
}

func (f flex) int() int {
	n, _ := strconv.Atoi(string(f))
	return n
}

func (f flex) millis() time.Time {
	n, err := strconv.ParseInt(string(f), 10, 64)
	if err != nil || n <= 0 {
		return time.Time{}
	}
	return time.UnixMilli(n)
}

// Parse reads one state file. modTime is used when the file has no timestamps.
func Parse(path string, data []byte, modTime time.Time) (File, error) {
	var r raw
	if err := json.Unmarshal(data, &r); err != nil {
		return File{}, err
	}
	f := File{
		Path:       path,
		PID:        r.PID.int(),
		SessionID:  r.SessionID,
		Name:       r.Name,
		Cwd:        r.Cwd,
		Status:     r.Status,
		WaitingFor: r.WaitingFor,
		ProcStart:  string(r.ProcStart),
		StartedAt:  r.StartedAt.millis(),
		ModTime:    modTime,
		Kind:       r.Kind,
		Spare:      r.Spare,
	}
	f.StatusUpdatedAt = r.StatusUpdatedAt.millis()
	if f.StatusUpdatedAt.IsZero() {
		f.StatusUpdatedAt = r.UpdatedAt.millis()
	}
	if f.StatusUpdatedAt.IsZero() {
		f.StatusUpdatedAt = modTime
	}
	return f, nil
}

// ReadDir reads every *.json state file in dir; dot files, such as the
// registry's .heartbeat.json, are none. Files that cannot be read or
// parsed are skipped: a file being rewritten by Claude must not stop the feed.
// A directory it cannot list is an error, not an empty list. It only opens
// files for reading.
func ReadDir(dir string) ([]File, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".json") && !strings.HasPrefix(e.Name(), ".") {
			paths = append(paths, filepath.Join(dir, e.Name()))
		}
	}
	sort.Strings(paths)
	var files []File
	for _, p := range paths {
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var mod time.Time
		if st, err := os.Stat(p); err == nil {
			mod = st.ModTime()
		}
		f, err := Parse(p, data, mod)
		if err != nil {
			continue
		}
		files = append(files, f)
	}
	return files, nil
}

// RegistryStale is the heartbeat age after which claude-docker's session
// registry counts a container as gone (claude-docker docs/usage.md,
// "Concurrent sessions").
const RegistryStale = 10 * time.Second

// ReadRegistry reads claude-docker's session registry: one directory per
// container, <dir>/<container>/*.json, each a copy of a live state file, next
// to a .heartbeat.json {"v":1,"container":..,"ts":<unix seconds>} that the
// container rewrites every few seconds. A directory whose heartbeat is
// missing, unreadable or older than RegistryStale is skipped. live are the
// containers whose directory counts, also those without a state file yet. A
// registry that does not exist (claude-docker without one) is no error.
func ReadRegistry(dir string, now time.Time) (files []File, live []string, err error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		sub := filepath.Join(dir, e.Name())
		if !freshHeartbeat(filepath.Join(sub, ".heartbeat.json"), now) {
			continue
		}
		live = append(live, e.Name())
		got, err := ReadDir(sub)
		if err != nil {
			continue
		}
		for _, f := range got {
			f.Container = e.Name()
			files = append(files, f)
		}
	}
	return files, live, nil
}

func freshHeartbeat(path string, now time.Time) bool {
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	var hb struct {
		TS *float64 `json:"ts"`
	}
	if json.Unmarshal(data, &hb) != nil || hb.TS == nil {
		return false
	}
	return now.Sub(time.Unix(int64(*hb.TS), 0)) <= RegistryStale
}

// Session is one session as the feed serves it.
type Session struct {
	ID          string    `json:"id"`
	PID         int       `json:"pid"`
	Name        string    `json:"name"`
	Cwd         string    `json:"cwd"`
	Status      string    `json:"status"`
	WaitingFor  string    `json:"waitingFor,omitempty"`
	Since       time.Time `json:"since"`
	ContainerID string    `json:"containerId,omitempty"`
	Liveness    string    `json:"liveness"`
	// Tasks is the number of background tasks a session in Background waits on.
	Tasks int `json:"tasks,omitempty"`
	// Started is when the session's process started, zero when unknown.
	Started time.Time `json:"-"`
	// Stats from the transcript; nil when there is none yet.
	Stats *transcript.Stats `json:"stats,omitempty"`
	// Copies is how many live processes run this session (set from 2 up):
	// one conversation started twice, e.g. with --continue while it ran. The
	// transcript cannot tell the copies apart, so each is "unknown".
	Copies int `json:"copies,omitempty"`
	// CopyOf is the session ID of a copy that is served under its own
	// pid:<container>:<pid> ID, so each copy is a row with its own tab.
	CopyOf string `json:"copyOf,omitempty"`
	// Agents are the session's subagents (running, or finished in the last ten
	// minutes) and its teammates, from the files Claude Code keeps for them.
	Agents []Agent `json:"agents,omitempty"`
	// Named: Name is the one the user gave in the inbox (internal/names),
	// not Claude Code's. Set on the host, never by the feed.
	Named bool `json:"-"`
}

// Agent is a subagent (Agent tool) or a teammate (agent team) of a session.
type Agent struct {
	ID   string `json:"id"`
	Kind string `json:"kind"` // subagent | teammate
	// Type is the subagent's type, or the teammate's name.
	Type string `json:"type"`
	// Description is the subagent's task, or the teammate's model.
	Description string `json:"description"`
	// Status is unknown | running | done for a subagent and unknown | busy |
	// idle for a teammate. Unknown: seen joining (a subagent started, a
	// teammate in the team config) with no transcript entry since; never idle
	// by default.
	Status string `json:"status"`
	// Since is when Status last changed (first seen: the best guess from the
	// files).
	Since time.Time `json:"since"`
	// LastActivity is the time of the agent's last transcript entry; nil when
	// it wrote none.
	LastActivity *time.Time `json:"lastActivity,omitempty"`
	// Stuck: working (running, busy or unknown) but silent for longer than
	// StuckAfter, measured from LastActivity, or from Since when unknown.
	Stuck bool `json:"stuck,omitempty"`
}

// StuckAfter is how long a working agent may be silent before it is stuck.
const StuckAfter = 5 * time.Minute

// Working tells whether an agent status means the agent still works. "active"
// is what older feeds sent for a busy teammate.
func Working(status string) bool {
	switch status {
	case "running", "busy", "active", "unknown":
		return true
	}
	return false
}

// Snapshot is what the feed serves on GET /sessions.
type Snapshot struct {
	GeneratedAt time.Time `json:"generatedAt"`
	Liveness    string    `json:"liveness"`
	Sessions    []Session `json:"sessions"`
}

// NeedsYou tells whether a state asks for the user: waiting (stopped
// mid-task) or idle (turn finished). Busy, background and unknown states do
// not.
func NeedsYou(status string) bool {
	return status == Waiting || status == Idle
}

// Place splits a working directory into repository and worktree, for
// /workspaces/<repo>[/.claude/worktrees/<worktree>].
func Place(cwd string) (repo, worktree string) {
	if i := strings.Index(cwd, "/.claude/worktrees/"); i >= 0 {
		worktree = strings.SplitN(cwd[i+len("/.claude/worktrees/"):], "/", 2)[0]
		cwd = cwd[:i]
	}
	rest := strings.TrimPrefix(cwd, "/workspaces/")
	if rest != cwd {
		return strings.SplitN(rest, "/", 2)[0], worktree
	}
	return filepath.Base(cwd), worktree
}

// Package procfs finds live Claude Code processes and their containers by
// reading a /proc tree (design D3). With the feed container started with
// --pid=host and --cgroupns=host, that tree holds every process of the Docker VM.
//
// Scan reads only /proc/<p>/stat, /proc/<p>/status and /proc/<p>/cgroup, which
// need no extra capabilities. SessionID also reads the links in /proc/<p>/fd,
// which works for processes of the reader's own user (the feed runs as the
// user Claude runs as).
package procfs

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Key identifies a process across PID namespaces: its start time in clock
// ticks since boot (the same in every namespace) and its PID in its own,
// innermost namespace.
type Key struct {
	StartTime string
	NSPID     int
}

// Proc is a running Claude Code process.
type Proc struct {
	Key       Key
	HostPID   int    // its PID in the reader's view of /proc
	Container string // "" when the cgroup names none
}

// Table maps live processes to the ID of the container they run in ("" when
// the cgroup names none).
type Table struct {
	Procs map[Key]string
	// Claude holds the main Claude Code processes: command "claude", not
	// started by another claude process.
	Claude []Proc
	// HostView is true when the tree shows more than the reader's own PID
	// namespace, which is what makes "not in the table" mean "not running".
	HostView bool
}

var containerID = regexp.MustCompile(`[0-9a-f]{64}`)

// Scan reads the /proc tree at root.
func Scan(root string) (Table, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return Table{}, err
	}
	t := Table{Procs: map[Key]string{}}
	type seen struct {
		proc Proc
		comm string
		ppid int
	}
	all := map[int]seen{}
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		dir := filepath.Join(root, e.Name())
		comm, start, ppid, ok := stat(dir)
		if !ok {
			continue
		}
		nspid, ok := innermostPID(dir)
		if !ok {
			continue
		}
		k := Key{StartTime: start, NSPID: nspid}
		c := cgroupContainer(dir)
		t.Procs[k] = c
		all[pid] = seen{Proc{Key: k, HostPID: pid, Container: c}, comm, ppid}
	}
	for _, s := range all {
		if s.comm == "claude" && all[s.ppid].comm != "claude" {
			t.Claude = append(t.Claude, s.proc)
		}
	}
	sort.Slice(t.Claude, func(i, j int) bool { return t.Claude[i].HostPID < t.Claude[j].HostPID })
	t.HostView = hostView(root, len(t.Procs))
	return t, nil
}

// sessionDir matches the folder Claude Code keeps per session under /tmp
// (/tmp/claude-<uid>/<project>/<session ID>/...), as an open file shows it.
var sessionDir = regexp.MustCompile(`/claude-[0-9]+/[^/]+/([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})(/|$)`)

// SessionID returns the ID of the session a Claude Code process runs, from
// the files it holds open; "" when none tells. The format is internal to
// Claude Code, so this is a best effort.
//
// Standard input, output and error (fds 0-2), and other fds on the same
// files (the runtime duplicates them), are left out: they are inherited, not
// opened. A claude started from a session's shell (claude mcp serve, claude
// -p) writes to that shell's output file in the session's folder, and would
// otherwise be taken for a second process of that session, which turns both
// rows unknown.
func SessionID(root string, hostPID int) string {
	dir := filepath.Join(root, strconv.Itoa(hostPID), "fd")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	stdio := map[string]bool{}
	for _, fd := range []string{"0", "1", "2"} {
		if link, err := os.Readlink(filepath.Join(dir, fd)); err == nil {
			stdio[link] = true
		}
	}
	for _, e := range entries {
		link, err := os.Readlink(filepath.Join(dir, e.Name()))
		if err != nil || stdio[link] {
			continue
		}
		if m := sessionDir.FindStringSubmatch(link); m != nil {
			return m[1]
		}
	}
	return ""
}

// stat returns the command name (field 2), the start time (field 22) and the
// parent PID (field 4) of /proc/<p>/stat. The command name may hold spaces
// and parentheses, so fields are counted after the last ')'.
func stat(dir string) (comm, start string, ppid int, ok bool) {
	b, err := os.ReadFile(filepath.Join(dir, "stat"))
	if err != nil {
		return "", "", 0, false
	}
	s := string(b)
	i := strings.LastIndexByte(s, ')')
	j := strings.IndexByte(s, '(')
	if i < 0 || j < 0 || j > i {
		return "", "", 0, false
	}
	fields := strings.Fields(s[i+1:])
	// After ')' the first field is field 3, so field 22 is index 19.
	if len(fields) < 20 {
		return "", "", 0, false
	}
	ppid, _ = strconv.Atoi(fields[1])
	return s[j+1 : i], fields[19], ppid, true
}

// innermostPID returns the last value of the NSpid line of /proc/<p>/status.
func innermostPID(dir string) (int, bool) {
	b, err := os.ReadFile(filepath.Join(dir, "status"))
	if err != nil {
		return 0, false
	}
	for _, line := range strings.Split(string(b), "\n") {
		if !strings.HasPrefix(line, "NSpid:") {
			continue
		}
		f := strings.Fields(strings.TrimPrefix(line, "NSpid:"))
		if len(f) == 0 {
			return 0, false
		}
		n, err := strconv.Atoi(f[len(f)-1])
		return n, err == nil
	}
	return 0, false
}

func cgroupContainer(dir string) string {
	b, err := os.ReadFile(filepath.Join(dir, "cgroup"))
	if err != nil {
		return ""
	}
	ids := containerID.FindAllString(string(b), -1)
	if len(ids) == 0 {
		return ""
	}
	return ids[len(ids)-1]
}

// hostView tells whether the reader sees beyond its own container: in a PID
// namespace of its own, the feed (started without --init) is PID 1.
func hostView(root string, procs int) bool {
	self, err := os.Readlink(filepath.Join(root, "self"))
	if err != nil {
		return false
	}
	return self != "1" && procs > 1
}

// Package jump finds the tmux pane that runs a container and switches to it
// (design D4). claude-docker starts the agent container with
// `docker run --rm -it --init` in the user's terminal, without a name or label,
// so the pane is found by time: its `docker run` process starts shortly before
// the container is created.
package jump

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Volume is the volume every claude-docker container mounts.
const Volume = "claude-code-home"

// Window: a pane's `docker run` must start at most Before ahead of the
// container's creation, and at most After behind it (ps reports whole seconds).
const (
	Before = 10 * time.Second
	After  = 2 * time.Second
)

var (
	ErrNoPane    = errors.New("this session does not run in a tmux pane")
	ErrAmbiguous = errors.New("more than one tmux pane started a container at that moment")
	ErrNoID      = errors.New("the feed does not know this session's container")
)

// Runner runs a command and returns its standard output.
type Runner interface {
	Run(name string, args ...string) (string, error)
}

// Exec runs real commands.
type Exec struct{}

func (Exec) Run(name string, args ...string) (string, error) {
	if p := Look(name); p != "" {
		name = p
	}
	out, err := exec.Command(name, args...).Output()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) && len(ee.Stderr) > 0 {
			return string(out), fmt.Errorf("%s: %s", name, strings.TrimSpace(string(ee.Stderr)))
		}
		return string(out), fmt.Errorf("%s: %w", name, err)
	}
	return string(out), nil
}

// Folders is where Look searches after the PATH: Homebrew's folders.
var Folders = []string{"/opt/homebrew/bin", "/usr/local/bin"}

// Look finds a command on the PATH and in Folders, "" when missing. tmux, and
// a terminal started from the Dock, can have a short PATH without Homebrew.
func Look(name string) string {
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	for _, dir := range Folders {
		p := dir + "/" + name
		if st, err := os.Stat(p); err == nil && !st.IsDir() && st.Mode()&0o111 != 0 {
			return p
		}
	}
	return ""
}

// Pane is one tmux pane.
type Pane struct {
	ID      string // %12
	TTY     string // ttys012 (without /dev/)
	Session string // tmux session name
	Window  string // window index
}

// Panes lists every tmux pane.
func Panes(r Runner) ([]Pane, error) {
	out, err := r.Run("tmux", "list-panes", "-a", "-F", "#{pane_id}\t#{pane_tty}\t#{session_name}\t#{window_index}")
	if err != nil {
		return nil, err
	}
	var panes []Pane
	for _, line := range lines(out) {
		f := strings.Split(line, "\t")
		if len(f) != 4 {
			continue
		}
		panes = append(panes, Pane{ID: f[0], TTY: strings.TrimPrefix(f[1], "/dev/"), Session: f[2], Window: f[3]})
	}
	return panes, nil
}

// Launch is a `docker run -it` process found in a pane.
type Launch struct {
	Pane  Pane
	Start time.Time
}

var runCmd = regexp.MustCompile(`(^|/)(docker|podman) run .*(\s-it\b|\s--interactive\b)`)

// Launches finds the `docker run -it` processes on the panes' terminals.
// ps -o etime is used rather than lstart: it does not depend on the locale.
func Launches(r Runner, panes []Pane, now time.Time) ([]Launch, error) {
	out, err := r.Run("ps", "-A", "-o", "tty=,etime=,command=")
	if err != nil {
		return nil, err
	}
	byTTY := map[string]Pane{}
	for _, p := range panes {
		byTTY[p.TTY] = p
	}
	var ls []Launch
	for _, line := range lines(out) {
		f := strings.Fields(line)
		if len(f) < 3 {
			continue
		}
		pane, ok := byTTY[f[0]]
		if !ok {
			continue
		}
		cmd := strings.Join(f[2:], " ")
		if !runCmd.MatchString(cmd) {
			continue
		}
		elapsed, err := ParseEtime(f[1])
		if err != nil {
			continue
		}
		ls = append(ls, Launch{Pane: pane, Start: now.Add(-elapsed)})
	}
	return ls, nil
}

// ParseEtime parses ps elapsed time: [[dd-]hh:]mm:ss.
func ParseEtime(s string) (time.Duration, error) {
	days := 0
	if d, rest, ok := strings.Cut(s, "-"); ok {
		n, err := strconv.Atoi(d)
		if err != nil {
			return 0, fmt.Errorf("etime %q", s)
		}
		days, s = n, rest
	}
	parts := strings.Split(s, ":")
	if len(parts) < 2 || len(parts) > 3 {
		return 0, fmt.Errorf("etime %q", s)
	}
	total := 0
	for _, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil {
			return 0, fmt.Errorf("etime %q", s)
		}
		total = total*60 + n
	}
	return time.Duration(days*86400+total) * time.Second, nil
}

// Created returns when the container was created.
func Created(r Runner, containerID string) (time.Time, error) {
	out, err := r.Run("docker", "inspect", "-f", "{{.Created}}", containerID)
	if err != nil {
		return time.Time{}, err
	}
	return time.Parse(time.RFC3339Nano, strings.TrimSpace(out))
}

// Match picks the one launch that started the container created at created.
func Match(created time.Time, ls []Launch) (Pane, error) {
	var hits []Launch
	for _, l := range ls {
		if !l.Start.Before(created.Add(-Before)) && !l.Start.After(created.Add(After)) {
			hits = append(hits, l)
		}
	}
	switch len(hits) {
	case 0:
		return Pane{}, ErrNoPane
	case 1:
		return hits[0].Pane, nil
	default:
		return Pane{}, ErrAmbiguous
	}
}

// Find returns the pane that runs the container.
func Find(r Runner, containerID string, now time.Time) (Pane, error) {
	if containerID == "" {
		return Pane{}, ErrNoID
	}
	created, err := Created(r, containerID)
	if err != nil {
		return Pane{}, err
	}
	panes, err := Panes(r)
	if err != nil {
		return Pane{}, ErrNoPane
	}
	ls, err := Launches(r, panes, now)
	if err != nil {
		return Pane{}, err
	}
	return Match(created, ls)
}

// Commands are the tmux commands that show the pane.
func Commands(p Pane) [][]string {
	return [][]string{
		{"tmux", "switch-client", "-t", p.Session},
		{"tmux", "select-window", "-t", p.Session + ":" + p.Window},
		{"tmux", "select-pane", "-t", p.ID},
	}
}

// To shows the pane that runs the container.
func To(r Runner, containerID string, now time.Time) error {
	p, err := Find(r, containerID, now)
	if err != nil {
		return err
	}
	cmds := Commands(p)
	if _, err := r.Run(cmds[0][0], cmds[0][1:]...); err != nil {
		// Outside a tmux client (a click on a notification) there is no
		// current client: switch the one used last.
		client, cerr := lastClient(r)
		if cerr != nil {
			return err
		}
		if _, err := r.Run("tmux", "switch-client", "-c", client, "-t", p.Session); err != nil {
			return err
		}
	}
	for _, c := range cmds[1:] {
		if _, err := r.Run(c[0], c[1:]...); err != nil {
			return err
		}
	}
	return nil
}

// lastClient is the tmux client with the most recent activity.
func lastClient(r Runner) (string, error) {
	out, err := r.Run("tmux", "list-clients", "-F", "#{client_activity} #{client_name}")
	if err != nil {
		return "", err
	}
	best, bestAt := "", int64(-1)
	for _, l := range lines(out) {
		at, name, ok := strings.Cut(l, " ")
		n, perr := strconv.ParseInt(at, 10, 64)
		if !ok || perr != nil {
			continue
		}
		if n > bestAt {
			best, bestAt = name, n
		}
	}
	if best == "" {
		return "", errors.New("no tmux client attached")
	}
	return best, nil
}

func lines(s string) []string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

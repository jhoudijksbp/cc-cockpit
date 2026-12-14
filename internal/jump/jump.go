// Package jump finds the tmux pane or Ghostty terminal that runs a container
// and goes to it (design D4). claude-docker starts the agent container with
// `docker run --rm -it --init` in the user's terminal, without a name or label,
// so the terminal is found by time: its `docker run` process starts shortly
// before the container is created. Go is the one entry point; To and Find are
// its tmux half.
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

	"cc-cockpit/internal/ghostty"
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
	ErrAmbiguous = errors.New("more than one terminal started a container at that moment")
	// ErrNoTerminal is Go's answer when neither a tmux pane nor a Ghostty
	// terminal runs the container.
	ErrNoTerminal = errors.New("this session does not run in a tmux pane or a Ghostty tab I can find")
	ErrNoID       = errors.New("the feed does not know this session's container")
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

// Panes lists every tmux pane. The fields are separated by spaces, with the
// session name (the only one that may hold a space) last: some tmux versions
// escape a tab in -F output, and then no line would parse.
func Panes(r Runner) ([]Pane, error) {
	out, err := r.Run("tmux", "list-panes", "-a", "-F", "#{pane_id} #{pane_tty} #{window_index} #{session_name}")
	if err != nil {
		return nil, err
	}
	var panes []Pane
	for _, line := range lines(out) {
		f := strings.SplitN(line, " ", 4)
		if len(f) != 4 {
			continue
		}
		panes = append(panes, Pane{ID: f[0], TTY: strings.TrimPrefix(f[1], "/dev/"), Window: f[2], Session: f[3]})
	}
	if len(panes) == 0 && strings.TrimSpace(out) != "" {
		return nil, fmt.Errorf("tmux list-panes gave output I cannot read: %q", firstLine(out))
	}
	return panes, nil
}

func firstLine(s string) string {
	l, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return l
}

// Launch is a `docker run -it` process found in a pane.
type Launch struct {
	Pane  Pane
	Start time.Time
}

// TTYLaunch is a `docker run -it` process on a terminal.
type TTYLaunch struct {
	TTY   string // /dev/ttys012
	Start time.Time
}

var runCmd = regexp.MustCompile(`(^|/)(docker|podman) run .*(\s-it\b|\s--interactive\b)`)

// runs lists the `docker run -it` processes on a terminal, by ps tty name
// (ttys012). ps -o etime is used rather than lstart: it does not depend on
// the locale.
func runs(r Runner, now time.Time) (map[string][]time.Time, error) {
	out, err := r.Run("ps", "-A", "-o", "tty=,etime=,command=")
	if err != nil {
		return nil, err
	}
	found := map[string][]time.Time{}
	for _, line := range lines(out) {
		f := strings.Fields(line)
		if len(f) < 3 || !runCmd.MatchString(strings.Join(f[2:], " ")) {
			continue
		}
		elapsed, err := ParseEtime(f[1])
		if err != nil {
			continue
		}
		found[f[0]] = append(found[f[0]], now.Add(-elapsed))
	}
	return found, nil
}

// Launches finds the `docker run -it` processes on the panes' terminals.
func Launches(r Runner, panes []Pane, now time.Time) ([]Launch, error) {
	found, err := runs(r, now)
	if err != nil {
		return nil, err
	}
	var ls []Launch
	for _, p := range panes {
		for _, start := range found[p.TTY] {
			ls = append(ls, Launch{Pane: p, Start: start})
		}
	}
	return ls, nil
}

// TTYLaunches finds the `docker run -it` processes on any terminal that
// Ghostty can name (/dev/ttys<N>).
func TTYLaunches(r Runner, now time.Time) ([]TTYLaunch, error) {
	found, err := runs(r, now)
	if err != nil {
		return nil, err
	}
	var ls []TTYLaunch
	for tty, starts := range found {
		n, ok := ghostty.NormaliseTTY(tty)
		if !ok {
			continue
		}
		for _, s := range starts {
			ls = append(ls, TTYLaunch{TTY: n, Start: s})
		}
	}
	return ls, nil
}

// MatchTTY picks the one terminal whose `docker run -it` started the
// container created at created. Several launches on one tty count once.
func MatchTTY(created time.Time, ls []TTYLaunch) (string, error) {
	ttys := map[string]bool{}
	for _, l := range ls {
		if inWindow(created, l.Start) {
			ttys[l.TTY] = true
		}
	}
	switch len(ttys) {
	case 0:
		return "", ErrNoTerminal
	case 1:
		for t := range ttys {
			return t, nil
		}
	}
	return "", ErrAmbiguous
}

func inWindow(created, start time.Time) bool {
	return !start.Before(created.Add(-Before)) && !start.After(created.Add(After))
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
		if inWindow(created, l.Start) {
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

// Find returns the tmux pane that runs the container.
func Find(r Runner, containerID string, now time.Time) (Pane, error) {
	if containerID == "" {
		return Pane{}, ErrNoID
	}
	created, err := Created(r, containerID)
	if err != nil {
		return Pane{}, err
	}
	return findPane(r, created, now)
}

func findPane(r Runner, created, now time.Time) (Pane, error) {
	panes, err := Panes(r)
	if err != nil {
		// No tmux server is not an error: the session may run elsewhere.
		if noServer(err) {
			return Pane{}, ErrNoPane
		}
		return Pane{}, err
	}
	ls, err := Launches(r, panes, now)
	if err != nil {
		return Pane{}, err
	}
	return Match(created, ls)
}

// Go takes the user to the session that runs the container: the tmux pane
// when one started it (then Ghostty comes to the front, so the terminal is
// what shows), else the Ghostty terminal on the tty of the `docker run -it`
// that started it. It is the one entry point of `cockpit jump`, a click on a
// notification, the inbox and the web page. Errors keep their plain reasons:
// ErrNoID, ErrNoTerminal, ErrAmbiguous.
func Go(r Runner, containerID string, now time.Time) error {
	if containerID == "" {
		return ErrNoID
	}
	created, err := Created(r, containerID)
	if err != nil {
		return err
	}
	p, err := findPane(r, created, now)
	tmuxErr := err
	switch {
	case err == nil:
		client, err := switchTo(r, p)
		if err != nil {
			return err
		}
		// Show the terminal tab that holds the tmux client, not just Ghostty:
		// from a browser, tmux switches in a tab that may be behind another.
		// A bonus: someone on another terminal app has no Ghostty, and the
		// switch itself worked.
		if client == "" || ghostty.Focus(r, client) != nil {
			_ = ghostty.Activate(r)
		}
		return nil
	case errors.Is(err, ErrAmbiguous):
		return err
	}
	// No pane, or tmux could not be read: try Ghostty, and name tmux's error
	// when that fails too.
	ls, err := TTYLaunches(r, now)
	if err != nil {
		return err
	}
	tty, err := MatchTTY(created, ls)
	if err == nil {
		err = ghostty.Focus(r, tty)
	}
	if err != nil && tmuxErr != nil && !errors.Is(tmuxErr, ErrNoPane) {
		// Say why tmux had no pane: that is usually the real problem.
		return fmt.Errorf("%w (tmux: %v)", err, tmuxErr)
	}
	return err
}

// Commands are the tmux commands that show the pane.
func Commands(p Pane) [][]string {
	return [][]string{
		{"tmux", "switch-client", "-t", p.Session},
		{"tmux", "select-window", "-t", p.Session + ":" + p.Window},
		{"tmux", "select-pane", "-t", p.ID},
	}
}

// To switches tmux to the pane that runs the container; ErrNoPane when there
// is none. Go is what callers want: it also finds Ghostty tabs.
func To(r Runner, containerID string, now time.Time) error {
	p, err := Find(r, containerID, now)
	if err != nil {
		return err
	}
	_, err = switchTo(r, p)
	return err
}

// switchTo shows the pane and returns the terminal (tty) of the tmux client
// that now shows it, "" when unknown.
func switchTo(r Runner, p Pane) (client string, err error) {
	cmds := Commands(p)
	if _, err := r.Run(cmds[0][0], cmds[0][1:]...); err != nil {
		// Outside a tmux client (a click on a notification, the web page)
		// there is no current client: switch the one used last.
		last, cerr := lastClient(r)
		if cerr != nil {
			return "", err
		}
		if _, err := r.Run("tmux", "switch-client", "-c", last, "-t", p.Session); err != nil {
			return "", err
		}
		client = last
	} else if out, err := r.Run("tmux", "display-message", "-p", "#{client_tty}"); err == nil {
		client = strings.TrimSpace(out)
	}
	for _, c := range cmds[1:] {
		if _, err := r.Run(c[0], c[1:]...); err != nil {
			return "", err
		}
	}
	return client, nil
}

// lastClient is the tmux client with the most recent activity.
func lastClient(r Runner) (string, error) {
	out, err := r.Run("tmux", "list-clients", "-F", "#{client_activity} #{client_tty}")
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

// noServer tells tmux's answer when it does not run at all.
func noServer(err error) bool {
	m := err.Error()
	return strings.Contains(m, "no server running") || strings.Contains(m, "error connecting to") ||
		strings.Contains(m, "executable file not found")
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

// Package launches finds the claude-docker launches that run on this host:
// each launcher process with its working directory and arguments. They are
// the suggestions for a new session: what the user started by hand and no
// preset covers.
package launches

import (
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"cc-cockpit/internal/ghostty"
)

// Launcher is the command that starts a session.
const Launcher = "claude-docker"

// maxArgs is how many arguments a launch may have to be launched again.
const maxArgs = 20

// Runner runs a command and returns its standard output. jump.Runner fits.
type Runner interface {
	Run(name string, args ...string) (string, error)
}

// Launch is one running launcher.
type Launch struct {
	Folder  string   // absolute working folder
	Options []string // the other arguments, extra folders made absolute
	PID     int
	TTY     string // /dev/ttys012
}

// Proc is a launcher process found in the process list.
type Proc struct {
	PID  int
	TTY  string // /dev/ttys012
	Args []string
}

// argRe is what one launcher argument may hold: no shell metacharacters, so
// a line typed again cannot do more than the launch did.
var argRe = regexp.MustCompile(`^[A-Za-z0-9._/@:=+~-]+$`)

// shells run a launcher script: ps shows the shell first, then the script.
var shells = map[string]bool{"bash": true, "sh": true, "zsh": true, "dash": true}

// ParseLauncher returns the arguments of a launcher command line, without the
// part after `--` (that is for Claude itself). ok is false when the line is
// not a launcher or its arguments could not be launched again.
func ParseLauncher(command, launcher string) (args []string, ok bool) {
	words := strings.Fields(command)
	i := -1
	for j, w := range words {
		if strings.Contains(w, "/claude-docker/") && strings.HasSuffix(w, "run.sh") {
			i = j
			break
		}
	}
	if i < 0 && len(words) > 0 && path.Base(words[0]) == launcher {
		i = 0
	}
	// A launcher script as ps shows it run by its shell: bash ~/bin/claude-docker ...
	if i < 0 && len(words) > 1 && shells[path.Base(words[0])] && path.Base(words[1]) == launcher {
		i = 1
	}
	if i < 0 {
		return nil, false
	}
	args = words[i+1:]
	for j, a := range args {
		if a == "--" {
			args = args[:j]
			break
		}
	}
	if len(args) > maxArgs {
		return nil, false
	}
	for _, a := range args {
		if !argRe.MatchString(a) {
			return nil, false
		}
	}
	return append([]string{}, args...), true
}

// ParseProcs returns every launcher process on a terminal. Input is
// `ps -A -o pid=,tty=,command=`.
// A launch seen twice on one terminal with the same arguments (a shim that
// starts the real launcher) counts once.
func ParseProcs(ps, launcher string) []Proc {
	var found []Proc
	seen := map[string]bool{}
	for _, line := range strings.Split(ps, "\n") {
		f := strings.Fields(line)
		if len(f) < 3 {
			continue
		}
		pid, err := strconv.Atoi(f[0])
		if err != nil {
			continue
		}
		tty, ok := ghostty.NormaliseTTY(f[1])
		if !ok {
			continue
		}
		// The command is the rest of the line, as ps printed it.
		cmd := strings.TrimSpace(line[strings.Index(line, f[1])+len(f[1]):])
		if args, ok := ParseLauncher(cmd, launcher); ok {
			key := tty + "\x00" + strings.Join(args, "\x00")
			if seen[key] {
				continue
			}
			seen[key] = true
			found = append(found, Proc{PID: pid, TTY: tty, Args: args})
		}
	}
	return found
}

// ParseCwd returns the directory from `lsof -a -p <pid> -d cwd -Fn`, "" when
// there is none.
func ParseCwd(out string) string {
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "n/") {
			return line[1:]
		}
	}
	return ""
}

// Split turns a launcher's arguments into the working folder and the
// options. Arguments that do not start with `-` are folders, resolved against
// cwd (`~` against home); the first is the working folder, and none means cwd
// itself. The options keep their order, with the other folders absolute and
// without repeats.
func Split(cwd string, args []string, home string) (folder string, options []string) {
	seen := map[string]bool{}
	for _, a := range args {
		if strings.HasPrefix(a, "-") {
			options = append(options, a)
			continue
		}
		if a == "~" || strings.HasPrefix(a, "~/") {
			a = home + a[1:]
		}
		if !filepath.IsAbs(a) {
			a = filepath.Join(cwd, a)
		}
		f := filepath.Clean(a)
		if seen[f] {
			continue
		}
		seen[f] = true
		if folder == "" {
			folder = f
		} else {
			options = append(options, f)
		}
	}
	if folder == "" {
		folder = filepath.Clean(cwd)
	}
	return folder, options
}

// Running lists the launches on this host, each with the working directory
// of its launcher. A launcher whose directory cannot be read is skipped. Home
// is the user's home folder, for `~` in arguments.
func Running(r Runner, launcher, home string) ([]Launch, error) {
	out, err := r.Run("ps", "-A", "-o", "pid=,tty=,command=")
	if err != nil {
		return nil, err
	}
	var ls []Launch
	for _, p := range ParseProcs(out, launcher) {
		o, err := r.Run("lsof", "-a", "-p", strconv.Itoa(p.PID), "-d", "cwd", "-Fn")
		if err != nil {
			continue
		}
		cwd := ParseCwd(o)
		if cwd == "" {
			continue
		}
		folder, options := Split(cwd, p.Args, home)
		ls = append(ls, Launch{Folder: folder, Options: options, PID: p.PID, TTY: p.TTY})
	}
	return ls, nil
}

// Package presets reads and edits the user's list of sessions to start from
// the inbox and the web page (design H4): one per line,
// `[name]  folder  [claude-docker options...]`.
// Optional `env` lines put a variable before the claude-docker command, for
// every preset (`env *`) or one (`env name`), e.g. a fresh token.
package presets

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Preset is one line of the presets file.
type Preset struct {
	Name    string // may be empty: see Label
	Folder  string
	Options []string
	// Env holds `NAME=value` assignments typed before claude-docker, as the
	// user wrote them: value is shell code (`$(...)` runs at the start).
	Env []string
	// Line is the 1-based line number in the file and Raw the line as
	// written there (both zero when the preset was not read from a file).
	Line int
	Raw  string

	home string // for Label: options are shown with "~"
}

// Label is the name, or for a preset without one the launch label: the
// folder's base name followed by the options.
func (p Preset) Label() string {
	if p.Name != "" {
		return p.Name
	}
	words := []string{filepath.Base(filepath.Clean(p.Folder))}
	for _, o := range p.Options {
		words = append(words, Tilde(o, p.home))
	}
	return strings.Join(words, " ")
}

// FileName is the presets file in cc-cockpit's configuration directory.
const FileName = "presets"

// Example is what install.sh and the inbox show as the format.
const Example = "shop  ~/Projects/webshop  --gh"

// Template starts a presets file the user opens from the inbox before they
// have one (install.sh writes the same text).
const Template = `# cc-cockpit presets: what ` + "`n`" + ` in the inbox can start, one per line:
#   name   folder   [claude-docker options...]
# For example (remove the # to use a line):
# shop     ~/Projects/webshop      --gh
# cockpit  ~/Projects/cc-cockpit
#
# Optional: a variable set for claude-docker at every start, for all presets
# (env *) or one (env name, which wins over * for the same variable):
# env *     GH_TOKEN=$(my-token-tool personal)
# env shop  GH_TOKEN=$(my-token-tool work)
`

// Ensure creates the presets file at path with Template when it is missing,
// so the editor opens on the format rather than an empty page.
func Ensure(path string) error {
	if _, err := os.Stat(path); err == nil || !os.IsNotExist(err) {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if os.IsExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err := f.WriteString(Template); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// File is everything a presets file holds.
type File struct {
	Presets []Preset
	Env     []Env
	Errors  []error
}

// Env is one `env target NAME=value` line, as in the file.
type Env struct {
	Line   int    // 1-based
	Raw    string // the line as in the file
	Target string // "*" or a preset name
	Name   string
	Value  string
}

// Parse reads presets. home expands a leading "~". Lines that are not a
// preset are returned as errors with their line number and skipped.
func Parse(r io.Reader, home string) ([]Preset, []error) {
	f := ParseFile(r, home)
	return f.Presets, f.Errors
}

// ParseFile is Parse that also returns the env lines.
//
// A preset line is `[name words...] folder [options...]`: the folder is the
// first word that starts with "/", "~" or ".", the words before it are the
// name (none: the preset has no name). A line with no such word is read the
// old way: first word the name, second the folder.
func ParseFile(r io.Reader, home string) File {
	var out File
	sc := bufio.NewScanner(r)
	n := 0
	for sc.Scan() {
		n++
		raw := sc.Text()
		if e, ok := parseEnv(raw); ok {
			e.Line, e.Raw = n, raw
			out.Env = append(out.Env, e)
			continue
		}
		line := raw
		if i := strings.IndexByte(line, '#'); i >= 0 {
			line = line[:i]
		}
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		at := folderAt(f)
		if at < 0 {
			if len(f) < 2 {
				out.Errors = append(out.Errors, fmt.Errorf("line %d: want a folder (starting with / ~ or .), got %q", n, strings.TrimSpace(line)))
				continue
			}
			at = 1
		}
		// Options may hold more folders for claude-docker (~/Downloads): the
		// command quotes every word, so "~" is expanded here, not by the shell.
		opts := make([]string, 0, len(f)-at-1)
		for _, o := range f[at+1:] {
			opts = append(opts, expand(o, home))
		}
		out.Presets = append(out.Presets, Preset{
			Name: strings.Join(f[:at], " "), Folder: expand(f[at], home), Options: opts,
			Line: n, Raw: raw, home: home,
		})
	}
	if err := sc.Err(); err != nil {
		out.Errors = append(out.Errors, err)
	}
	out.Errors = append(out.Errors, applyEnv(out.Presets, out.Env)...)
	return out
}

// folderAt is the index of the first word that looks like a path, or -1.
func folderAt(f []string) int {
	for i, w := range f {
		if isPathWord(w) {
			return i
		}
	}
	return -1
}

func isPathWord(w string) bool {
	return w != "" && (w[0] == '/' || w[0] == '~' || w[0] == '.')
}

// parseEnv recognises `env target NAME=value`; a target with spaces is in
// double quotes. The value is the rest of the line, kept as written: it is
// shell code, so a "#" inside it (in a quote or a URL) stays; only a "#"
// after a space starts a comment.
func parseEnv(raw string) (Env, bool) {
	rest, ok := cutWord(strings.TrimLeft(raw, " \t"), "env")
	if !ok {
		return Env{}, false
	}
	var target string
	rest = strings.TrimLeft(rest, " \t")
	if strings.HasPrefix(rest, `"`) {
		end := strings.IndexByte(rest[1:], '"')
		if end < 0 || (len(rest) > end+2 && rest[end+2] != ' ' && rest[end+2] != '\t') {
			return Env{}, false
		}
		target, rest = rest[1:end+1], rest[end+2:]
	} else {
		target, rest = word(rest)
	}
	assign, _ := word(rest)
	eq := strings.IndexByte(assign, '=')
	if target == "" || eq <= 0 || !isName(assign[:eq]) {
		return Env{}, false
	}
	rest = strings.TrimLeft(rest, " \t")
	for i := 1; i < len(rest); i++ {
		if rest[i] == '#' && (rest[i-1] == ' ' || rest[i-1] == '\t') {
			rest = rest[:i]
			break
		}
	}
	rest = strings.TrimRight(rest, " \t")
	return Env{Target: target, Name: assign[:eq], Value: rest[eq+1:]}, true
}

// applyEnv gives each preset its variables: `env *` first, then its own,
// which replace a `*` one of the same name. An env line for a preset that is
// not in the file is an error, so a typo does not go unnoticed.
func applyEnv(ps []Preset, envs []Env) []error {
	var errs []error
	known := map[string]bool{"*": true}
	labels := map[string]bool{}
	for _, p := range ps {
		if p.Name != "" {
			known[p.Name] = true
		} else {
			labels[p.Label()] = true
		}
	}
	for _, e := range envs {
		switch {
		case known[e.Target]:
		case labels[e.Target]:
			errs = append(errs, fmt.Errorf("line %d: env for %q, but a preset without a name can only get env *; give it a name", e.Line, e.Target))
		default:
			errs = append(errs, fmt.Errorf("line %d: env for %q, but there is no preset by that name", e.Line, e.Target))
		}
	}
	for i := range ps {
		var names []string
		vals := map[string]string{}
		targets := []string{"*"}
		if ps[i].Name != "" {
			targets = append(targets, ps[i].Name)
		}
		for _, target := range targets {
			for _, e := range envs {
				if e.Target != target {
					continue
				}
				if _, ok := vals[e.Name]; !ok {
					names = append(names, e.Name)
				}
				vals[e.Name] = e.Value
			}
		}
		for _, n := range names {
			ps[i].Env = append(ps[i].Env, n+"="+vals[n])
		}
	}
	return errs
}

// cutWord removes w from the start of s when it is a whole word there.
func cutWord(s, w string) (string, bool) {
	if !strings.HasPrefix(s, w) || len(s) == len(w) || (s[len(w)] != ' ' && s[len(w)] != '\t') {
		return s, false
	}
	return s[len(w):], true
}

// word splits off the first space-separated word of s.
func word(s string) (string, string) {
	s = strings.TrimLeft(s, " \t")
	if i := strings.IndexAny(s, " \t"); i >= 0 {
		return s[:i], s[i:]
	}
	return s, ""
}

// isName says whether s is a shell variable name.
func isName(s string) bool {
	for i, c := range s {
		if c != '_' && !(c >= 'A' && c <= 'Z') && !(c >= 'a' && c <= 'z') && !(i > 0 && c >= '0' && c <= '9') {
			return false
		}
	}
	return s != ""
}

// Load reads the presets file at path. A missing file returns an error for
// which os.IsNotExist is true.
func Load(path string) ([]Preset, []error, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	home, _ := os.UserHomeDir()
	p, errs := Parse(f, home)
	return p, errs, nil
}

// LoadFile is Load that also returns the env lines.
func LoadFile(path string) (File, error) {
	f, err := os.Open(path)
	if err != nil {
		return File{}, err
	}
	defer f.Close()
	home, _ := os.UserHomeDir()
	return ParseFile(f, home), nil
}

func expand(p, home string) string {
	if p == "~" {
		return home
	}
	if strings.HasPrefix(p, "~/") {
		return filepath.Join(home, p[2:])
	}
	return p
}

// ForRepo returns the first preset (file order) whose folder's base name is
// the repo name: claude-docker mounts <folder> at /workspaces/<base name>, so
// that is how a session's repo finds its preset.
func ForRepo(ps []Preset, repo string) (Preset, bool) {
	for _, p := range ps {
		if filepath.Base(filepath.Clean(p.Folder)) == repo {
			return p, true
		}
	}
	return Preset{}, false
}

// Package presets reads the user's list of sessions to start from the inbox
// (design H4): one per line, `name  folder  [claude-docker options...]`.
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
	Name    string
	Folder  string
	Options []string
	// Env holds `NAME=value` assignments typed before claude-docker, as the
	// user wrote them: value is shell code (`$(...)` runs at the start).
	Env []string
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

// Parse reads presets. home expands a leading "~". Lines that are not a
// preset are returned as errors with their line number and skipped.
func Parse(r io.Reader, home string) ([]Preset, []error) {
	var out []Preset
	var errs []error
	var envs []envLine
	sc := bufio.NewScanner(r)
	n := 0
	for sc.Scan() {
		n++
		raw := sc.Text()
		if e, ok := parseEnv(raw); ok {
			e.line = n
			envs = append(envs, e)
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
		if len(f) < 2 {
			errs = append(errs, fmt.Errorf("line %d: want a name and a folder, got %q", n, strings.TrimSpace(line)))
			continue
		}
		// Options may hold more folders for claude-docker (~/Downloads): the
		// command quotes every word, so "~" is expanded here, not by the shell.
		opts := make([]string, 0, len(f)-2)
		for _, o := range f[2:] {
			opts = append(opts, expand(o, home))
		}
		out = append(out, Preset{Name: f[0], Folder: expand(f[1], home), Options: opts})
	}
	if err := sc.Err(); err != nil {
		errs = append(errs, err)
	}
	return out, append(errs, applyEnv(out, envs)...)
}

// envLine is one `env target NAME=value` line.
type envLine struct {
	target, name, value string
	line                int
}

// parseEnv recognises `env target NAME=value`. The value is the rest of the
// line, kept as written: it is shell code, so a "#" inside it (in a quote or
// a URL) stays; only a "#" after a space starts a comment.
func parseEnv(raw string) (envLine, bool) {
	rest, ok := cutWord(strings.TrimLeft(raw, " \t"), "env")
	if !ok {
		return envLine{}, false
	}
	target, rest := word(rest)
	assign, _ := word(rest)
	eq := strings.IndexByte(assign, '=')
	if target == "" || eq <= 0 || !isName(assign[:eq]) {
		return envLine{}, false
	}
	rest = strings.TrimLeft(rest, " \t")
	for i := 1; i < len(rest); i++ {
		if rest[i] == '#' && (rest[i-1] == ' ' || rest[i-1] == '\t') {
			rest = rest[:i]
			break
		}
	}
	rest = strings.TrimRight(rest, " \t")
	return envLine{target: target, name: assign[:eq], value: rest[eq+1:]}, true
}

// applyEnv gives each preset its variables: `env *` first, then its own,
// which replace a `*` one of the same name. An env line for a preset that is
// not in the file is an error, so a typo does not go unnoticed.
func applyEnv(ps []Preset, envs []envLine) []error {
	var errs []error
	known := map[string]bool{"*": true}
	for _, p := range ps {
		known[p.Name] = true
	}
	for _, e := range envs {
		if !known[e.target] {
			errs = append(errs, fmt.Errorf("line %d: env for %q, but there is no preset by that name", e.line, e.target))
		}
	}
	for i := range ps {
		var names []string
		vals := map[string]string{}
		for _, target := range []string{"*", ps[i].Name} {
			for _, e := range envs {
				if e.target != target {
					continue
				}
				if _, ok := vals[e.name]; !ok {
					names = append(names, e.name)
				}
				vals[e.name] = e.value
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

func expand(p, home string) string {
	if p == "~" {
		return home
	}
	if strings.HasPrefix(p, "~/") {
		return filepath.Join(home, p[2:])
	}
	return p
}

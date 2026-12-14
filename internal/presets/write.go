package presets

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// ErrChanged says the line to edit is not what the caller saw: the file was
// edited meanwhile. The caller reloads.
var ErrChanged = errors.New("the presets file changed; it has been reloaded")

// FormatPreset is the file line for a preset: `name  folder  options...`
// (no name: `folder  options...`). The folder should be written with "~" for
// the home folder (see Tilde).
func FormatPreset(name, folder string, options []string) (string, error) {
	words := strings.Fields(name)
	for i, w := range words {
		switch {
		case isPathWord(w) || w[0] == '#':
			return "", fmt.Errorf("a name cannot have a word starting with / ~ . or #, got %q", w)
		case i == 0 && w == "env":
			return "", errors.New(`a name cannot start with the word "env"`)
		}
	}
	if folder == "" {
		return "", errors.New("the folder is empty")
	}
	if strings.ContainsAny(folder, " \t\r\n") {
		return "", errors.New("folders with spaces are not supported yet")
	}
	if !isPathWord(folder) {
		return "", errors.New("the folder must start with / ~ or .")
	}
	if strings.Contains(folder, "#") {
		return "", errors.New("a folder cannot have a #")
	}
	parts := []string{}
	if len(words) > 0 {
		parts = append(parts, strings.Join(words, " "))
	}
	parts = append(parts, folder)
	for _, o := range options {
		if o == "" || strings.ContainsAny(o, " \t\r\n") {
			return "", fmt.Errorf("an option is one word, got %q", o)
		}
		if strings.Contains(o, "#") {
			return "", fmt.Errorf("an option cannot have a #, got %q", o)
		}
		parts = append(parts, o)
	}
	return strings.Join(parts, "  "), nil
}

// FormatEnv is the file line for an env assignment: `env target NAME=value`.
// target is "*" or a preset name (quoted when it has a space). The value is
// kept as typed, apart from trailing white space.
func FormatEnv(target, assignment string) (string, error) {
	if target == "" {
		return "", errors.New("the env target is empty: use * or a preset name")
	}
	if strings.ContainsAny(target, "\"#\r\n\t") || strings.TrimSpace(target) != target {
		return "", fmt.Errorf("not a usable preset name: %q", target)
	}
	if strings.Contains(target, " ") {
		target = `"` + target + `"`
	}
	name, value, ok := strings.Cut(assignment, "=")
	if !ok || !isName(name) {
		return "", fmt.Errorf("want NAME=value with NAME of letters, digits and _, got %q", assignment)
	}
	if strings.ContainsAny(value, "\r\n") {
		return "", errors.New("the value must be one line")
	}
	value = strings.TrimRight(value, " \t")
	if strings.Contains(value, " #") || strings.Contains(value, "\t#") {
		return "", errors.New(`the value cannot have a "#" after a space: it would start a comment`)
	}
	return "env " + target + " " + name + "=" + value, nil
}

// Tilde writes folder with "~" for the home folder (home "" or no match:
// unchanged).
func Tilde(folder, home string) string {
	if home == "" || home == "/" {
		return folder
	}
	if folder == home {
		return "~"
	}
	if strings.HasPrefix(folder, home+"/") {
		return "~" + folder[len(home):]
	}
	return folder
}

// AddPreset appends a preset line after the last preset line (or at the end).
func AddPreset(path, name, folder string, options []string) error {
	line, err := FormatPreset(name, folder, options)
	if err != nil {
		return err
	}
	return edit(path, func(lines []string) ([]string, error) { return insert(lines, line, true), nil })
}

// ReplacePreset replaces the preset line at line, when it is exactly raw.
// A comment at the end of the old line stays.
func ReplacePreset(path string, line int, raw, name, folder string, options []string) error {
	text, err := FormatPreset(name, folder, options)
	if err != nil {
		return err
	}
	return edit(path, func(lines []string) ([]string, error) {
		i, err := guard(lines, line, raw, false)
		if err != nil {
			return nil, err
		}
		lines = setLine(lines, i, text, raw, false)
		// A renamed preset keeps its env lines: they follow the new name.
		if old := nameOf(raw); old != "" && name != "" && old != strings.Join(strings.Fields(name), " ") && !nameUsed(lines, i, old) {
			lines = retarget(lines, old, strings.Join(strings.Fields(name), " "))
		}
		return lines, nil
	})
}

// DeletePreset removes the preset line at line, when it is exactly raw, and
// the env lines for its name (unless another preset has the same name).
func DeletePreset(path string, line int, raw string) error {
	return edit(path, func(lines []string) ([]string, error) {
		i, err := guard(lines, line, raw, false)
		if err != nil {
			return nil, err
		}
		old := nameOf(raw)
		lines = append(lines[:i:i], lines[i+1:]...)
		if old == "" || nameUsed(lines, -1, old) {
			return lines, nil
		}
		out := lines[:0:0]
		for _, l := range lines {
			if e, ok := parseEnv(strings.TrimSuffix(l, "\r")); ok && e.Target == old {
				continue
			}
			out = append(out, l)
		}
		return out, nil
	})
}

// nameOf is the name of the preset line raw ("" for none).
func nameOf(raw string) string {
	ps, _ := Parse(strings.NewReader(raw), "")
	if len(ps) != 1 {
		return ""
	}
	return ps[0].Name
}

// nameUsed says whether a preset line other than the one at skip has the name.
func nameUsed(lines []string, skip int, name string) bool {
	for i, l := range lines {
		if i == skip {
			continue
		}
		l = strings.TrimSuffix(l, "\r")
		if _, ok := parseEnv(l); !ok && nameOf(l) == name {
			return true
		}
	}
	return false
}

// retarget points the env lines for preset old at preset new, keeping the
// rest of each line byte for byte.
func retarget(lines []string, old, new string) []string {
	quoted := func(t string) string {
		if strings.Contains(t, " ") {
			return `"` + t + `"`
		}
		return t
	}
	out := append([]string{}, lines...)
	for i, l := range out {
		e, ok := parseEnv(strings.TrimSuffix(l, "\r"))
		if !ok || e.Target != old {
			continue
		}
		lead := len(l) - len(strings.TrimLeft(l, " \t"))
		rest := strings.TrimLeft(l[lead+len("env"):], " \t")
		gap := l[lead+len("env") : len(l)-len(rest)]
		rest = rest[len(quoted(old)):]
		out[i] = l[:lead] + "env" + gap + quoted(new) + rest
	}
	return out
}

// AddEnv appends an env line after the last env line, else after the last
// preset line, else at the end.
func AddEnv(path, target, assignment string) error {
	line, err := FormatEnv(target, assignment)
	if err != nil {
		return err
	}
	return edit(path, func(lines []string) ([]string, error) { return insert(lines, line, false), nil })
}

// ReplaceEnv replaces the env line at line, when it is exactly raw.
func ReplaceEnv(path string, line int, raw, target, assignment string) error {
	text, err := FormatEnv(target, assignment)
	if err != nil {
		return err
	}
	return replace(path, line, raw, text, true)
}

// DeleteEnv removes the env line at line, when it is exactly raw.
func DeleteEnv(path string, line int, raw string) error { return remove(path, line, raw, true) }

func replace(path string, line int, raw, text string, env bool) error {
	return edit(path, func(lines []string) ([]string, error) {
		i, err := guard(lines, line, raw, env)
		if err != nil {
			return nil, err
		}
		return setLine(lines, i, text, raw, env), nil
	})
}

// setLine puts text at i, keeping the old line's comment and line ending.
func setLine(lines []string, i int, text, raw string, env bool) []string {
	cr := ""
	if strings.HasSuffix(lines[i], "\r") {
		cr = "\r"
	}
	lines[i] = text + trailingComment(raw, env) + cr
	return lines
}

func remove(path string, line int, raw string, env bool) error {
	return edit(path, func(lines []string) ([]string, error) {
		i, err := guard(lines, line, raw, env)
		if err != nil {
			return nil, err
		}
		return append(lines[:i:i], lines[i+1:]...), nil
	})
}

// guard checks the line at n is raw, and of the kind asked for.
func guard(lines []string, n int, raw string, env bool) (int, error) {
	i := n - 1
	if i < 0 || i >= len(lines) || strings.TrimSuffix(lines[i], "\r") != raw {
		return 0, ErrChanged
	}
	if _, isEnv := parseEnv(raw); isEnv != env {
		return 0, ErrChanged
	}
	return i, nil
}

// trailingComment is the comment at the end of a line, with the space before
// it, so an edit keeps it.
func trailingComment(raw string, env bool) string {
	for i := 1; i < len(raw); i++ {
		if raw[i] == '#' && (raw[i-1] == ' ' || raw[i-1] == '\t' || !env) {
			j := i
			for j > 0 && (raw[j-1] == ' ' || raw[j-1] == '\t') {
				j--
			}
			if j == i { // no space before it: put one
				return " " + raw[i:]
			}
			return raw[j:]
		}
	}
	return ""
}

// insert places line after the last preset line (preset) or the last env
// line, else the last preset line, else at the end.
func insert(lines []string, line string, preset bool) []string {
	lastPreset, lastEnv := -1, -1
	for i, l := range lines {
		l = strings.TrimSuffix(l, "\r")
		if _, ok := parseEnv(l); ok {
			lastEnv = i
			continue
		}
		if f := strings.Fields(stripComment(l)); len(f) > 0 && (folderAt(f) >= 0 || len(f) >= 2) {
			lastPreset = i
		}
	}
	at := lastPreset
	if !preset && lastEnv >= 0 {
		at = lastEnv
	}
	if at < 0 {
		at = len(lines) - 1
	}
	out := append([]string{}, lines[:at+1]...)
	out = append(out, line)
	return append(out, lines[at+1:]...)
}

func stripComment(l string) string {
	if i := strings.IndexByte(l, '#'); i >= 0 {
		return l[:i]
	}
	return l
}

var mu sync.Mutex

// edit reads the file (Template when missing), applies f to its lines and
// writes the result atomically, keeping every other byte.
func edit(path string, f func(lines []string) ([]string, error)) error {
	mu.Lock()
	defer mu.Unlock()
	b, err := os.ReadFile(path)
	missing := os.IsNotExist(err)
	if err != nil && !missing {
		return err
	}
	text := string(b)
	if missing {
		text = Template
	}
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	if text == "" {
		lines = nil
	}
	if lines, err = f(lines); err != nil {
		return err
	}
	out := ""
	if len(lines) > 0 {
		out = strings.Join(lines, "\n") + "\n"
	}
	return writeAtomic(path, []byte(out))
}

func writeAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	mode := os.FileMode(0o644)
	if fi, err := os.Stat(path); err == nil {
		mode = fi.Mode().Perm()
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

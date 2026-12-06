// Package presets reads the user's list of sessions to start from the inbox
// (design H4): one per line, `name  folder  [claude-docker options...]`.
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
	sc := bufio.NewScanner(r)
	n := 0
	for sc.Scan() {
		n++
		line := sc.Text()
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
	return out, errs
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

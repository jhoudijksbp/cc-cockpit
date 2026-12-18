package units

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// MigrateFolders moves every legacy unit file <slug>.md to <slug>/index.md
// (the folder is created, the new file is written atomically, then the old
// one is removed) and rewrites the relative links of its body so they still
// resolve one level deeper. A unit that already has <slug>/index.md is left
// alone. A failure leaves that unit's old file in place; the others go on.
// It returns the number of units it moved and the failures joined. It is
// idempotent.
func (s *Store) MigrateFolders() (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Dir == "" {
		return 0, nil
	}
	list, _, err := discover(s.Dir)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, nil
		}
		return 0, err
	}
	n := 0
	var errs []error
	for _, f := range list {
		if !f.legacy {
			continue
		}
		if err := moveIntoFolder(s.Dir, f); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", f.label, err))
			continue
		}
		n++
	}
	return n, errors.Join(errs...)
}

func moveIntoFolder(dir string, f found) error {
	fi, err := os.Lstat(f.path)
	if err != nil {
		return err
	}
	if !fi.Mode().IsRegular() {
		return errors.New("not a regular file (a link?), not moved")
	}
	raw, err := os.ReadFile(f.path)
	if err != nil {
		return err
	}
	loc := bodyStartRe.FindSubmatchIndex(raw)
	if loc == nil {
		return errors.New("no frontmatter, not moved")
	}
	next := append(append([]byte{}, raw[:loc[4]]...), RewriteLinks(string(raw[loc[4]:]))...)
	folder := filepath.Join(dir, f.slug)
	_, statErr := os.Lstat(folder)
	created := os.IsNotExist(statErr)
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return err
	}
	idx := filepath.Join(folder, pageName)
	if _, err := os.Lstat(idx); err == nil {
		return errors.New(f.slug + "/" + pageName + " exists, not moved")
	}
	if err := writeAtomic(idx, next, fi.Mode().Perm()); err != nil {
		if created {
			os.Remove(folder)
		}
		return err
	}
	if err := os.Remove(f.path); err != nil {
		return fmt.Errorf("%w (the folder wins now; remove the old file)", err)
	}
	return nil
}

var (
	schemeRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*:`)
	refDefRe = regexp.MustCompile(`^( {0,3}\[(?:[^\]\\]|\\.)+\]:[ \t]*)(<[^>]*>|\S+)`)
	fenceRe  = regexp.MustCompile("^ {0,3}(`{3,}|~{3,})")
)

// relativeTarget says whether a link target is a relative path: not empty, not
// a fragment, not absolute, not a URL with a scheme.
func relativeTarget(t string) bool {
	if t == "" || t[0] == '#' || t[0] == '/' || t[0] == '\\' || t[0] == '<' {
		return false
	}
	return !schemeRe.MatchString(t)
}

// RewriteLinks puts "../" in front of the relative targets of the Markdown
// links, images and reference definitions of a body, for a page that moves one
// folder deeper. Fenced code blocks and inline code spans are left alone, and
// so is every other byte.
func RewriteLinks(body string) string {
	lines := strings.SplitAfter(body, "\n")
	var out strings.Builder
	fence := "" // the opening fence while inside a code block
	for _, line := range lines {
		if m := fenceRe.FindStringSubmatch(line); m != nil {
			mark := m[1]
			if fence == "" {
				fence = mark
				out.WriteString(line)
				continue
			}
			rest := strings.TrimSpace(strings.TrimLeft(line, " "))
			if mark[0] == fence[0] && len(mark) >= len(fence) && strings.Trim(rest, string(mark[0])) == "" {
				fence = ""
			}
			out.WriteString(line)
			continue
		}
		if fence != "" {
			out.WriteString(line)
			continue
		}
		if m := refDefRe.FindStringSubmatchIndex(line); m != nil {
			t0, t1 := m[4], m[5]
			target := line[t0:t1]
			if strings.HasPrefix(target, "<") {
				if relativeTarget(target[1 : len(target)-1]) {
					line = line[:t0+1] + "../" + line[t0+1:]
				}
			} else if relativeTarget(target) {
				line = line[:t0] + "../" + line[t0:]
			}
			out.WriteString(line)
			continue
		}
		out.WriteString(rewriteInline(line))
	}
	return out.String()
}

// rewriteInline handles the "](target)" parts of one line outside code spans.
func rewriteInline(l string) string {
	var out strings.Builder
	i := 0
	for i < len(l) {
		c := l[i]
		switch {
		case c == '\\':
			end := min(i+2, len(l))
			out.WriteString(l[i:end])
			i = end
		case c == '`':
			j := i
			for j < len(l) && l[j] == '`' {
				j++
			}
			run := l[i:j]
			if k := indexRun(l, j, len(run)); k >= 0 {
				out.WriteString(l[i : k+len(run)])
				i = k + len(run)
			} else {
				out.WriteString(run)
				i = j
			}
		case c == ']' && i+1 < len(l) && l[i+1] == '(':
			out.WriteString("](")
			i += 2
			k := i
			for k < len(l) && (l[k] == ' ' || l[k] == '\t') {
				k++
			}
			if k < len(l) && l[k] == '<' {
				end := strings.IndexByte(l[k+1:], '>')
				if end >= 0 && relativeTarget(l[k+1:k+1+end]) {
					out.WriteString(l[i:k+1] + "../")
					i = k + 1
				}
			} else if k < len(l) && relativeTarget(destination(l[k:])) {
				out.WriteString(l[i:k] + "../")
				i = k
			}
		default:
			out.WriteByte(c)
			i++
		}
	}
	return out.String()
}

// destination is the bare link destination at the start of s: up to a space or
// the closing parenthesis, with balanced parentheses inside.
func destination(s string) string {
	depth := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\\':
			i++
		case '(':
			depth++
		case ')':
			if depth == 0 {
				return s[:i]
			}
			depth--
		case ' ', '\t', '\n', '\r':
			return s[:i]
		}
	}
	return s
}

// indexRun finds a run of exactly n backticks in l at or after from.
func indexRun(l string, from, n int) int {
	for i := from; i < len(l); i++ {
		if l[i] != '`' {
			continue
		}
		j := i
		for j < len(l) && l[j] == '`' {
			j++
		}
		if j-i == n {
			return i
		}
		i = j - 1
	}
	return -1
}

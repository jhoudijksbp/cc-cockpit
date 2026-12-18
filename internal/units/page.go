package units

import (
	"os"
	"regexp"
	"strings"
	"unicode"
)

// Limits of /session/page/edit.
const (
	// MaxPageEdits is the most edits one request holds.
	MaxPageEdits = 20
	// MaxEditText is the longest "old" or "new" text of one edit, in bytes.
	MaxEditText = 16 << 10
	// MaxPageBytes is the longest body a page edit may leave.
	MaxPageBytes = 256 << 10
)

// bodyStartRe finds where the body starts in the raw text of a unit file
// (group 2 is the body); like frontRe, but it also takes CRLF line endings.
var bodyStartRe = regexp.MustCompile(`(?s)^---\r?\n(.*?)\r?\n---(?:\r?\n)?(.*)$`)

// pageEdit is one change of a unit page: old must occur exactly once in the
// body; "" appends new. An empty new removes old.
type pageEdit struct{ old, new string }

// readEdits reads the "edits" of a request: 1 to MaxPageEdits objects with
// the texts "old" and "new".
func readEdits(v any) ([]pageEdit, error) {
	raw, ok := v.([]any)
	if !ok || len(raw) < 1 || len(raw) > MaxPageEdits {
		return nil, reject("'edits' must be a list of 1 to %d edits", MaxPageEdits)
	}
	out := make([]pageEdit, len(raw))
	for i, r := range raw {
		m, _ := r.(map[string]any)
		o, ok1 := m["old"].(string)
		n, ok2 := m["new"].(string)
		if !ok1 || !ok2 {
			return nil, reject("edit %d: 'old' and 'new' must be text (\"old\": \"\" appends)", i+1)
		}
		out[i] = pageEdit{o, n}
	}
	return out, nil
}

func opPageEdit(e *Edit, c *opCtx, body map[string]any) error {
	slug, err := sessionUnitOf(e, c, body)
	if err != nil {
		return err
	}
	d := e.docs[slug]
	if u, ok := unitOf(d, e.state); !ok || u.Status == "archived" {
		return reject("this unit is archived: its page is a source now, not something a session changes")
	}
	edits, err := readEdits(body["edits"])
	if err != nil {
		return err
	}
	page := d.Body
	for i, ed := range edits {
		n := i + 1
		old, nw := strings.ReplaceAll(ed.old, "\r\n", "\n"), strings.ReplaceAll(ed.new, "\r\n", "\n")
		if len(old) > MaxEditText || len(nw) > MaxEditText {
			return reject("edit %d: 'old' and 'new' are at most %d bytes each", n, MaxEditText)
		}
		if badControl(old) || badControl(nw) {
			return reject("edit %d: control characters other than tab and newline are not allowed", n)
		}
		if old == nw {
			return reject("edit %d: 'old' and 'new' are the same", n)
		}
		if hasTaskLine(old) || hasTaskLine(nw) {
			return reject("edit %d: tasks are changed with /session/tasks", n)
		}
		var next string
		if old == "" {
			if strings.TrimSpace(page) == "" {
				next = strings.TrimRight(nw, "\n") + "\n"
			} else {
				next = strings.TrimRight(page, "\n") + "\n\n" + strings.TrimRight(nw, "\n") + "\n"
			}
		} else {
			i := strings.Index(page, old)
			if i < 0 {
				return reject("edit %d: 'old' is not in the page (as it is after the edits before it)", n)
			}
			if strings.Contains(page[i+1:], old) {
				return reject("edit %d: 'old' occurs more than once in the page; give more of the surrounding text", n)
			}
			next = page[:i] + nw + page[i+len(old):]
		}
		if len(next) > MaxPageBytes {
			return reject("edit %d: the page would be over %d KB", n, MaxPageBytes>>10)
		}
		if old != "" && !sameLines(taskLines(page), taskLines(next)) { // a cut through a task line
			return reject("edit %d: tasks are changed with /session/tasks", n)
		}
		page = next
	}
	if err := e.setPage(slug, page); err != nil {
		return err
	}
	if out, ok := body["out"].(*string); ok {
		*out = page
	}
	return nil
}

func badControl(s string) bool {
	for _, r := range s {
		if r != '\t' && r != '\n' && unicode.IsControl(r) {
			return true
		}
	}
	return false
}

// hasTaskLine says whether a line of s is a task line (open or done: the
// pattern the task parser and the task writer use).
func hasTaskLine(s string) bool { return len(taskLines(s)) > 0 }

func taskLines(s string) []string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		if taskLineRe.MatchString(l) {
			out = append(out, l)
		}
	}
	return out
}

func sameLines(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// setPage replaces the body of a unit file and nothing else: write puts the
// new body behind the frontmatter exactly as it is in the file.
func (e *Edit) setPage(slug, body string) error {
	e.docs[slug].Body = body
	if e.pages == nil {
		e.pages = map[string]string{}
	}
	e.pages[slug] = body
	return nil
}

// writePages writes the bodies set by setPage: the file's bytes up to the
// body stay as they are.
func (e *Edit) writePages(target func(string) (string, error)) error {
	for _, slug := range sortedKeys(boolKeysOf(e.pages)) {
		t, err := target(slug)
		if err != nil {
			return err
		}
		raw, err := os.ReadFile(t)
		if err != nil {
			return err
		}
		loc := bodyStartRe.FindSubmatchIndex(raw)
		if loc == nil {
			return reject("the unit file has no frontmatter")
		}
		prefix := raw[:loc[4]]
		next := append(append([]byte{}, prefix...), e.pages[slug]...)
		if string(next) == string(raw) {
			continue
		}
		mode := os.FileMode(0o644)
		if fi, err := os.Stat(t); err == nil {
			mode = fi.Mode().Perm()
		}
		if err := writeAtomic(t, next, mode); err != nil {
			return err
		}
	}
	return nil
}

func boolKeysOf(m map[string]string) map[string]bool {
	out := make(map[string]bool, len(m))
	for k := range m {
		out[k] = true
	}
	return out
}

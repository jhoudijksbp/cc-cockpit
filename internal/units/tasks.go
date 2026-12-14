package units

import (
	"regexp"
	"strings"
	"time"
)

// Task is an open "- [ ]" item of a unit.
type Task struct {
	Text    string
	Owner   string // "" is me
	Waiting string // who the task waits on
	Due     string // YYYY-MM-DD, "" when none
	Line    int    // 0-based line in the body
	Raw     string
}

var (
	openRe    = regexp.MustCompile(`^(\s*)- \[ \] (.*)$`)
	ownerRe   = regexp.MustCompile(`^\(([\p{L}\p{N}_][^)]*)\)\s*`)
	dueRe     = regexp.MustCompile(`\s*\(due (\d{4}-\d{2}-\d{2})\)`)
	waitingRe = regexp.MustCompile(`(?i)\s*\(waiting on ([^()]*[\p{L}\p{N}_][^()]*)\)`)
)

// cutFirst removes the first match (loc from FindStringSubmatchIndex).
func cutFirst(s string, loc []int) string { return s[:loc[0]] + s[loc[1]:] }

// ParseTask reads the text after "- [ ] ": optional owner "(Name)" first,
// "(due YYYY-MM-DD)" and "(waiting on Name)" anywhere. An invalid date stays
// in the text.
func ParseTask(raw string, line int) Task {
	text := strings.TrimSpace(raw)
	due := ""
	if loc := dueRe.FindStringSubmatchIndex(text); loc != nil {
		d := text[loc[2]:loc[3]]
		if _, err := time.Parse("2006-01-02", d); err == nil {
			due = d
			text = cutFirst(text, loc)
		}
	}
	waiting := ""
	if loc := waitingRe.FindStringSubmatchIndex(text); loc != nil {
		waiting = strings.TrimSpace(text[loc[2]:loc[3]])
		text = cutFirst(text, loc)
	}
	text = strings.TrimSpace(text)
	owner := ""
	if loc := ownerRe.FindStringSubmatchIndex(text); loc != nil {
		owner = strings.TrimSpace(text[loc[2]:loc[3]])
		text = cutFirst(text, loc)
	}
	return Task{Text: strings.TrimSpace(text), Owner: owner, Waiting: waiting, Due: due, Line: line, Raw: raw}
}

// OpenTasks lists every open item in the body, also indented ones.
func OpenTasks(body string) []Task {
	out := []Task{}
	for i, line := range strings.Split(body, "\n") {
		if m := openRe.FindStringSubmatch(line); m != nil && strings.TrimSpace(m[2]) != "" {
			t := ParseTask(m[2], i)
			if strings.EqualFold(t.Owner, "me") {
				t.Owner = ""
			}
			out = append(out, t)
		}
	}
	return out
}

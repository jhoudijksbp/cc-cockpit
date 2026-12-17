// Package units reads context units: Markdown files with YAML frontmatter in
// one folder, each a piece of work (a project, an area) with repos, open
// tasks and the sessions that belong to it. Reading only: what the server
// keeps per unit at run time (sessions, task links, launch) is in the unit
// state (state.go), not in the file; writing is in write.go.
package units

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

var (
	errNoFrontmatter = errors.New("no frontmatter")
	errInvalidYAML   = errors.New("invalid YAML")
	errNoName        = errors.New("no name")
)

// Link is a reference shown on a unit.
type Link struct {
	URL   string `json:"url"`
	Label string `json:"label"`
	Kind  string `json:"kind"`
}

// Unit is one context unit file.
type Unit struct {
	Slug     string
	Name     string
	Kind     string
	Parents  []string
	Priority int
	Status   string // active | parked | closed
	Ongoing  bool
	Repos    []string
	// Sessions are the IDs pinned to the unit, from the unit state.
	Sessions []string
	// TaskSessions maps a session ID to the text of the task it was started
	// for, from the unit state.
	TaskSessions map[string]string
	Links        []Link
	Tasks        []Task
	// Instructions is the body's "## Instructions" section: how sessions work
	// in this unit. Written by hand only.
	Instructions string
	// References is the body's "## References" section, as text.
	References string
	// Presets are the names or labels of the presets this unit starts sessions
	// from (frontmatter `presets`).
	Presets []string
	// Launch is the last start from the page in this unit (the unit state), or
	// else a hand-written `launch` key of the file. Read as a suggestion.
	Launch *Launch
}

// Launch is how a session was started: workspace folders and launcher flags.
type Launch struct {
	Folders []string `json:"folders"`
	Flags   []string `json:"flags"`
}

var (
	slugRe    = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
	linkKinds = map[string]bool{
		"link": true, "slack-thread": true, "slack-channel": true, "slack-dm": true, "slack-group": true,
		"github-pr": true, "github-issue": true, "github-repo": true,
		"gitlab-mr": true, "gitlab-issue": true, "gitlab-repo": true,
		"path": true,
	}
)

// Load reads every unit in dir and puts the unit state on it (nil is an empty
// state). Unreadable files are skipped and reported in errs as
// "<file>: <reason>"; err is set when the folder itself cannot be read.
func Load(dir string, st *State) (us []Unit, errs []string, err error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil, err
	}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".md") {
			continue
		}
		slug := strings.TrimSuffix(name, ".md")
		if !slugRe.MatchString(slug) || slug == "ambiguous" || slug == "index" {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			errs = append(errs, name+": "+err.Error())
			continue
		}
		u, err := Parse(slug, string(raw))
		if err != nil {
			errs = append(errs, name+": "+err.Error())
			continue
		}
		if st != nil {
			u.applyState(st.Units[slug])
		}
		us = append(us, u)
	}
	return us, errs, nil
}

// split separates the frontmatter from the body.
func split(text string) (front, body string, ok bool) {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	if !strings.HasPrefix(text, "---\n") {
		return "", "", false
	}
	rest := text[4:]
	if strings.HasPrefix(rest, "---\n") || rest == "---" {
		return "", strings.TrimPrefix(rest, "---\n"), true
	}
	i := strings.Index(rest, "\n---")
	for i >= 0 {
		end := i + 4
		if end == len(rest) {
			return rest[:i], "", true
		}
		if rest[end] == '\n' {
			return rest[:i], rest[end+1:], true
		}
		j := strings.Index(rest[end:], "\n---")
		if j < 0 {
			break
		}
		i = end + j
	}
	return "", "", false
}

// Parse reads one unit file's text. The `sessions` and `task_sessions` keys
// are not read (the unit state holds them); a `launch` key is, as the
// hand-written fallback.
func Parse(slug, text string) (Unit, error) {
	front, body, ok := split(text)
	if !ok {
		return Unit{}, fmt.Errorf("no frontmatter")
	}
	var m map[string]any
	if err := yaml.Unmarshal([]byte(front), &m); err != nil {
		return Unit{}, fmt.Errorf("invalid YAML")
	}
	if m == nil {
		return Unit{}, fmt.Errorf("frontmatter is not a mapping")
	}
	return build(slug, m, body)
}

// build makes a Unit from decoded frontmatter and the body.
func build(slug string, m map[string]any, body string) (Unit, error) {
	name, _ := m["name"].(string)
	if strings.TrimSpace(name) == "" {
		return Unit{}, fmt.Errorf("no name")
	}
	u := Unit{
		Slug: slug, Name: strings.TrimSpace(name),
		Priority: 9, Status: "active",
		Parents: []string{}, Repos: []string{}, Sessions: []string{}, Links: []Link{},
		TaskSessions: map[string]string{},
	}
	u.Kind, _ = m["kind"].(string)
	u.Parents = strs(m["parents"])
	if p, ok := m["priority"].(int); ok {
		u.Priority = p
	}
	if s, _ := m["status"].(string); s == "active" || s == "parked" || s == "closed" {
		u.Status = s
	}
	u.Ongoing, _ = m["ongoing"].(bool)
	u.Repos = strs(m["repos"])
	if ls, ok := m["links"].([]any); ok {
		for _, it := range ls {
			lm, ok := it.(map[string]any)
			if !ok {
				continue
			}
			url, ok1 := lm["url"].(string)
			label, ok2 := lm["label"].(string)
			kind, _ := lm["kind"].(string)
			if !ok1 || !ok2 {
				continue
			}
			if kind == "path" {
				if !validPath(url) {
					continue
				}
			} else if !strings.HasPrefix(url, "https://") {
				continue
			}
			if !linkKinds[kind] {
				kind = "link"
			}
			u.Links = append(u.Links, Link{URL: url, Label: label, Kind: kind})
		}
	}
	u.Presets = strs(m["presets"])
	u.Launch = readLaunch(m["launch"])
	u.Tasks = OpenTasks(body)
	u.Instructions = Section(body, "Instructions")
	u.References = Section(body, "References")
	return u, nil
}

func synthetic(id string) bool {
	return strings.HasPrefix(id, "pid:") || strings.HasPrefix(id, "tty:")
}

// strs reads a list of strings, skipping other items; anything else is empty.
func strs(v any) []string {
	out := []string{}
	l, _ := v.([]any)
	for _, it := range l {
		if s, ok := it.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func lower(s string) string { return strings.ToLower(s) }

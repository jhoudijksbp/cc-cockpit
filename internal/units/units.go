// Package units reads context units: a folder <slug>/ with an index.md (a
// legacy <slug>.md still counts) with YAML frontmatter, in one folder, each a piece of work (a project, an area) with repos, open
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
	"sort"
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
	// Editable says the link has a line of its own under References, which the
	// cockpit may change; a link in a sentence is the owner's.
	Editable bool `json:"editable,omitempty"`
}

// Unit is one context unit file.
type Unit struct {
	Slug     string
	Name     string
	Kind     string
	Parents  []string
	Priority int
	Status   string // active | parked | archived
	Ongoing  bool
	Repos    []string
	// Sessions are the IDs pinned to the unit, from the unit state.
	Sessions []string
	// TaskSessions maps a session ID to the text of the task it was started
	// for, from the unit state.
	TaskSessions map[string]string
	Links        []Link
	Tasks        []Task
	// Body is the unit file's body, everything after the frontmatter, as it is
	// in the file (CRLF read as LF). A session gets it whole.
	Body string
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

// pageName is the unit's page inside its folder.
const pageName = "index.md"

// found is one unit page on disk.
type found struct {
	slug   string
	path   string // the page file
	label  string // the file as errors name it: "<slug>/index.md" or "<slug>.md"
	legacy bool   // the old layout: <slug>.md beside the folders
}

// discover lists the unit pages of dir. A unit is <slug>/index.md; a legacy
// <slug>.md is one too, unless <slug>/index.md exists (the folder wins and the
// file is reported in errs). A folder without index.md is not a unit, and the
// other files of a unit's folder are never looked at.
func discover(dir string) (list []found, errs []string, err error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil, err
	}
	folders := map[string]bool{}
	for _, e := range entries {
		name := e.Name()
		if !slugRe.MatchString(name) || reservedSlug(name) {
			continue
		}
		if fi, err := os.Stat(filepath.Join(dir, name)); err != nil || !fi.IsDir() {
			continue
		}
		page := filepath.Join(dir, name, pageName)
		if fi, err := os.Stat(page); err != nil || !fi.Mode().IsRegular() {
			continue
		}
		folders[name] = true
		list = append(list, found{slug: name, path: page, label: name + "/" + pageName})
	}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".md") {
			continue
		}
		slug := strings.TrimSuffix(name, ".md")
		if !slugRe.MatchString(slug) || reservedSlug(slug) {
			continue
		}
		if folders[slug] {
			errs = append(errs, name+": ignored, "+slug+"/"+pageName+" exists (the folder wins; delete this file)")
			continue
		}
		list = append(list, found{slug: slug, path: filepath.Join(dir, name), label: name, legacy: true})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].slug < list[j].slug })
	return list, errs, nil
}

// pageFile is the page file of a unit that exists: the folder's index.md, else
// the legacy file, else (a unit not written yet) the place a new one goes.
func pageFile(dir, slug string) string {
	idx := filepath.Join(dir, slug, pageName)
	if fi, err := os.Stat(idx); err == nil && fi.Mode().IsRegular() {
		return idx
	}
	old := filepath.Join(dir, slug+".md")
	if _, err := os.Stat(old); err == nil {
		return old
	}
	return idx
}

// Load reads every unit in dir and puts the unit state on it (nil is an empty
// state). Unreadable pages are skipped and reported in errs as
// "<file>: <reason>"; err is set when the folder itself cannot be read.
func Load(dir string, st *State) (us []Unit, errs []string, err error) {
	list, errs, err := discover(dir)
	if err != nil {
		return nil, nil, err
	}
	for _, f := range list {
		raw, err := os.ReadFile(f.path)
		if err != nil {
			errs = append(errs, f.label+": "+err.Error())
			continue
		}
		u, err := Parse(f.slug, string(raw))
		if err != nil {
			errs = append(errs, f.label+": "+err.Error())
			continue
		}
		if st != nil {
			u.applyState(st.Units[f.slug])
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
	if s, _ := m["status"].(string); s == "closed" { // the old name of archived
		u.Status = "archived"
	} else if s == "active" || s == "parked" || s == "archived" {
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
	u.Links = withFrontLinks(pageLinks(body), u.Links)
	u.Presets = strs(m["presets"])
	u.Launch = readLaunch(m["launch"])
	u.Tasks = OpenTasks(body)
	u.Body = body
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

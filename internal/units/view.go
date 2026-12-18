package units

import (
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"
)

// ViewVersion is the version of the JSON shape of View.
const ViewVersion = 1

// SummaryMax is the most characters of a unit's summary.
const SummaryMax = 300

// View is the read view of the context units: what `cockpit units --json` and
// GET /session/units answer.
type View struct {
	Version int        `json:"version"`
	Units   []ViewUnit `json:"units"`
}

// ViewUnit is one unit of the View. Rank is the "P1, P2" of the page: null for
// ongoing and parked units.
type ViewUnit struct {
	Slug    string     `json:"slug"`
	Name    string     `json:"name"`
	Kind    string     `json:"kind"`
	Status  string     `json:"status"`
	Ongoing bool       `json:"ongoing"`
	Rank    *int       `json:"rank"`
	Repos   []string   `json:"repos"`
	File    string     `json:"file"`
	Summary string     `json:"summary"`
	Tasks   []ViewTask `json:"tasks"`
}

// ViewTask is an open task; Due is null without a deadline.
type ViewTask struct {
	Text    string  `json:"text"`
	Owner   string  `json:"owner"`
	Waiting string  `json:"waiting"`
	Due     *string `json:"due"`
}

// BuildView lists the units of dir (loaded as us) in the order of the page:
// ongoing units, active projects by priority, then parked ones. Archived units
// are left out. The order and ranks are the ones of Compute without sessions.
func BuildView(dir string, us []Unit) View {
	res := Compute(us, nil)
	bySlug := map[string]*Unit{}
	for i := range us {
		bySlug[us[i].Slug] = &us[i]
	}
	v := View{Version: ViewVersion, Units: []ViewUnit{}}
	for _, gs := range [][]Group{res.Groups, res.Parked} {
		for _, g := range gs {
			u := bySlug[g.Slug]
			if g.Auto || u == nil || u.Status == "archived" {
				continue
			}
			file := filepath.Join(dir, u.Slug+".md")
			if abs, err := filepath.Abs(file); err == nil {
				file = abs
			}
			vu := ViewUnit{
				Slug: u.Slug, Name: u.Name, Kind: u.Kind, Status: u.Status, Ongoing: u.Ongoing,
				Rank: g.Priority, Repos: append([]string{}, u.Repos...), File: file,
				Summary: Summary(u.Body), Tasks: []ViewTask{},
			}
			for _, t := range g.Tasks {
				vt := ViewTask{Text: t.Text, Owner: t.Owner, Waiting: t.Waiting}
				if t.Due != "" {
					d := t.Due
					vt.Due = &d
				}
				vu.Tasks = append(vu.Tasks, vt)
			}
			v.Units = append(v.Units, vu)
		}
	}
	return v
}

var (
	mdLinkRe = regexp.MustCompile(`!?\[([^\]]*)\]\([^)]*\)`)
	mdMarkRe = regexp.MustCompile("[*`]+")
)

func placeholder(line string) bool {
	return strings.HasPrefix(line, "To fill in") || strings.HasPrefix(line, "What this is, in a few lines")
}

// Summary is the first paragraph of a unit body after its "# heading", as
// plain text of at most SummaryMax characters (cut at a word, with "…"). HTML
// comments, blank lines and placeholder prompts are skipped; a "## " heading
// ends the search. "" when there is none.
func Summary(body string) string {
	var para []string
	inComment := false
	for _, raw := range strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(raw)
		if inComment {
			if i := strings.Index(line, "-->"); i >= 0 {
				inComment = false
				line = strings.TrimSpace(line[i+3:])
			} else {
				continue
			}
		}
		for strings.HasPrefix(line, "<!--") {
			if i := strings.Index(line, "-->"); i >= 0 {
				line = strings.TrimSpace(line[i+3:])
			} else {
				inComment, line = true, ""
			}
		}
		switch {
		case strings.HasPrefix(line, "## "):
			return plain(para)
		case line == "":
			if len(para) > 0 {
				return plain(para)
			}
		case strings.HasPrefix(line, "# "):
			if len(para) > 0 {
				return plain(para)
			}
		case placeholder(line):
		default:
			para = append(para, line)
		}
	}
	return plain(para)
}

func plain(lines []string) string {
	s := strings.Join(lines, " ")
	s = mdLinkRe.ReplaceAllString(s, "$1")
	s = strings.Join(strings.Fields(mdMarkRe.ReplaceAllString(s, "")), " ")
	if utf8.RuneCountInString(s) <= SummaryMax {
		return s
	}
	r := []rune(s)[:SummaryMax]
	cut := string(r)
	if i := strings.LastIndex(cut, " "); i > 0 && r[len(r)-1] != ' ' && []rune(s)[SummaryMax] != ' ' {
		cut = cut[:i]
	}
	return strings.TrimRight(cut, " ,;:.") + "…"
}

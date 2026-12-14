package units

import (
	"sort"
	"strings"
	"time"

	"cc-cockpit/internal/order"
	"cc-cockpit/internal/session"
)

// Live is a session from the feed, as far as grouping needs it.
type Live struct {
	ID     string
	Repo   string // folder under /workspaces/, "" when none
	Status string
	Since  time.Time
}

// TaskLink is an open task with the live sessions started for it.
type TaskLink struct {
	Task
	Sessions []string
}

// Group is a unit, the "ambiguous" group or the auto group of a repo, with
// the IDs of its live sessions in display order.
type Group struct {
	Key      string // unit slug, "ambiguous" or "repo:<repo>"
	Auto     bool
	Slug     string // "" for ambiguous and auto groups
	Name     string
	Kind     string
	Parents  []string
	Priority *int // nil: ambiguous group or ongoing unit
	Ongoing  bool
	Tasks    []TaskLink
	Sessions []string
	Links    []Link
	// Task maps a session ID to the text of its linked task.
	Task map[string]string
}

// Needs is a session waiting for the user, with the key of its group.
type Needs struct {
	ID, Group string
}

// Result is the grouped view.
type Result struct {
	Groups   []Group
	Parked   []Group // sessions of parked units
	NeedsYou []Needs
}

// Compute groups sessions (in feed order) under the units.
func Compute(us []Unit, live []Live) Result {
	bySession := map[string]*Unit{}
	for i := range us {
		for _, id := range us[i].Sessions {
			if _, ok := bySession[id]; !ok {
				bySession[id] = &us[i]
			}
		}
	}
	byRepo := map[string][]*Unit{}
	for i := range us {
		if us[i].Status != "active" {
			continue
		}
		for _, r := range us[i].Repos {
			byRepo[r] = append(byRepo[r], &us[i])
		}
	}

	members := map[string][]Live{}
	autoName := map[string]string{}
	for _, s := range live {
		if s.ID == "" {
			continue
		}
		var key string
		if u := bySession[s.ID]; u != nil {
			key = u.Slug
		} else if s.Repo != "" && len(byRepo[s.Repo]) > 1 {
			key = "ambiguous"
		} else if s.Repo != "" && len(byRepo[s.Repo]) == 1 {
			key = byRepo[s.Repo][0].Slug
		} else {
			key = "repo:" + s.Repo
			autoName[key] = s.Repo
			if s.Repo == "" {
				autoName[key] = "Other"
			}
		}
		members[key] = append(members[key], s)
	}
	for _, ms := range members {
		sort.SliceStable(ms, func(i, j int) bool {
			if a, b := order.Group(ms[i].Status), order.Group(ms[j].Status); a != b {
				return a < b
			}
			return ms[i].Since.Before(ms[j].Since)
		})
	}

	build := func(u *Unit) Group {
		g := Group{Key: u.Slug, Slug: u.Slug, Name: u.Name, Kind: u.Kind, Parents: u.Parents,
			Ongoing: u.Ongoing, Links: u.Links, Task: map[string]string{}, Tasks: []TaskLink{}, Sessions: []string{}}
		inGroup := map[string]bool{}
		for _, s := range members[u.Slug] {
			g.Sessions = append(g.Sessions, s.ID)
			inGroup[s.ID] = true
		}
		linked := map[string][]string{}
		for _, id := range g.Sessions {
			if text, ok := u.TaskSessions[id]; ok {
				linked[text] = append(linked[text], id)
			}
		}
		for _, t := range u.Tasks {
			tl := TaskLink{Task: t, Sessions: []string{}}
			tl.Sessions = append(tl.Sessions, linked[t.Text]...)
			for _, id := range tl.Sessions {
				g.Task[id] = t.Text
			}
			g.Tasks = append(g.Tasks, tl)
		}
		return g
	}

	var res Result
	res.Groups, res.Parked = []Group{}, []Group{}
	if ms := members["ambiguous"]; len(ms) > 0 {
		g := Group{Key: "ambiguous", Name: "Which unit?", Parents: []string{}, Tasks: []TaskLink{},
			Links: []Link{}, Task: map[string]string{}, Sessions: []string{}}
		for _, s := range ms {
			g.Sessions = append(g.Sessions, s.ID)
		}
		res.Groups = append(res.Groups, g)
	}
	var shown, parked []*Unit
	for i := range us {
		u := &us[i]
		switch {
		case u.Status == "parked":
			parked = append(parked, u)
		case u.Status == "active" || len(members[u.Slug]) > 0:
			shown = append(shown, u)
		}
	}
	sort.SliceStable(shown, func(i, j int) bool {
		a, b := shown[i], shown[j]
		if a.Ongoing != b.Ongoing {
			return a.Ongoing
		}
		if a.Priority != b.Priority {
			return a.Priority < b.Priority
		}
		return lower(a.Name) < lower(b.Name)
	})
	for _, u := range shown {
		res.Groups = append(res.Groups, build(u))
	}
	sort.SliceStable(parked, func(i, j int) bool { return lower(parked[i].Name) < lower(parked[j].Name) })
	for _, u := range parked {
		res.Parked = append(res.Parked, build(u))
	}
	var autos []string
	for k := range autoName {
		autos = append(autos, k)
	}
	sort.Slice(autos, func(i, j int) bool {
		if a, b := strings.ToLower(autos[i]), strings.ToLower(autos[j]); a != b {
			return a < b
		}
		return autos[i] < autos[j]
	})
	for _, k := range autos {
		g := Group{Key: k, Auto: true, Name: autoName[k], Parents: []string{}, Tasks: []TaskLink{},
			Links: []Link{}, Task: map[string]string{}, Sessions: []string{}}
		for _, s := range members[k] {
			g.Sessions = append(g.Sessions, s.ID)
		}
		res.Groups = append(res.Groups, g)
	}

	// Ranks.
	pos := 0
	for i := range res.Groups {
		g := &res.Groups[i]
		if g.Key == "ambiguous" || g.Ongoing {
			continue
		}
		pos++
		p := pos
		g.Priority = &p
	}

	// Needs you: waiting or idle sessions of non-parked groups.
	liveByID := map[string]Live{}
	for _, s := range live {
		liveByID[s.ID] = s
	}
	type need struct {
		Needs
		rank, grank int
		since       time.Time
	}
	var ns []need
	for _, g := range res.Groups {
		gr := 0
		if g.Priority != nil {
			gr = *g.Priority
		}
		for _, id := range g.Sessions {
			s := liveByID[id]
			if s.Status == session.Waiting || s.Status == session.Idle {
				ns = append(ns, need{Needs{id, g.Key}, order.Group(s.Status), gr, s.Since})
			}
		}
	}
	sort.SliceStable(ns, func(i, j int) bool {
		a, b := ns[i], ns[j]
		if a.rank != b.rank {
			return a.rank < b.rank
		}
		if a.grank != b.grank {
			return a.grank < b.grank
		}
		return a.since.Before(b.since)
	})
	res.NeedsYou = []Needs{}
	for _, n := range ns {
		res.NeedsYou = append(res.NeedsYou, n.Needs)
	}
	return res
}

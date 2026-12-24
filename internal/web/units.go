package web

import (
	"slices"
	"sort"
	"strings"

	"cc-cockpit/internal/history"
	"cc-cockpit/internal/session"
	"cc-cockpit/internal/units"
)

// UnitsView is the context units part of /state.
type UnitsView struct {
	Groups []UnitGroup  `json:"groups"`
	Parked []ParkedUnit `json:"parked"`
	// Archived are the archived units that are not on the board, by name.
	Archived []ArchivedUnit `json:"archived"`
	NeedsYou []NeedsView    `json:"needsYou"`
	Errors   []string       `json:"errors"`
}

// UnitGroup is a context unit, the "Which unit?" group or a repo without unit.
type UnitGroup struct {
	Key       string        `json:"key"`
	Auto      bool          `json:"auto"`
	Slug      *string       `json:"slug"`
	Name      string        `json:"name"`
	Kind      string        `json:"kind"`
	Parents   []string      `json:"parents"`
	Priority  *int          `json:"priority"`
	Ongoing   bool          `json:"ongoing"`
	OpenTasks int           `json:"openTasks"`
	Tasks     []UnitTask    `json:"tasks"`
	Sessions  []UnitSession `json:"sessions"`
	Links     []units.Link  `json:"links"`
	Repos     []UnitRepo    `json:"repos"`
	// Recent are the ended sessions last seen here that can be resumed.
	Recent []RecentSession `json:"recent"`
}

// UnitRepo is a repo a unit lists. AlsoIn names the other active units that
// list it: sessions there that are in no unit yet go to "Which unit?".
type UnitRepo struct {
	Name   string   `json:"name"`
	AlsoIn []string `json:"alsoIn"`
}

// unitRepos are the repos of u (none for a group without a file).
func unitRepos(u *units.Unit, us []units.Unit) []UnitRepo {
	out := []UnitRepo{}
	if u == nil {
		return out
	}
	for _, r := range u.Repos {
		ur := UnitRepo{Name: r, AlsoIn: []string{}}
		for i := range us {
			if u.Status == "active" && us[i].Status == "active" && us[i].Slug != u.Slug && slices.Contains(us[i].Repos, r) {
				ur.AlsoIn = append(ur.AlsoIn, us[i].Name)
			}
		}
		out = append(out, ur)
	}
	return out
}

// UnitTask is an open task; Due is null without a deadline.
type UnitTask struct {
	Text     string   `json:"text"`
	Owner    string   `json:"owner"`
	Waiting  string   `json:"waiting"`
	Due      *string  `json:"due"`
	Line     int      `json:"line"`
	Raw      string   `json:"raw"`
	Sessions []string `json:"sessions"`
}

// UnitSession is a session row plus the task it was started for.
type UnitSession struct {
	SessionView
	Task string `json:"task"`
}

// ParkedUnit is a parked unit; its sessions never need you.
type ParkedUnit struct {
	Key      string        `json:"key"`
	Name     string        `json:"name"`
	Kind     string        `json:"kind"`
	Sessions []SessionView `json:"sessions"`
}

// ArchivedUnit is an archived unit: done work whose page is kept.
type ArchivedUnit struct {
	Key  string `json:"key"`
	Name string `json:"name"`
	Kind string `json:"kind"`
}

// NeedsView is a waiting or idle session with its group's key.
type NeedsView struct {
	SessionView
	Unit string `json:"unit"`
}

// buildUnits reads the units folder and groups the sessions (in feed order, names applied) under it.
func (s *Server) buildUnits(rows []session.Session, prio map[string]int) *UnitsView {
	v := &UnitsView{Groups: []UnitGroup{}, Parked: []ParkedUnit{}, Archived: []ArchivedUnit{}, NeedsYou: []NeedsView{}, Errors: []string{}}
	us, errs, err := s.unitStore().Load()
	if err != nil {
		v.Errors = append(v.Errors, err.Error())
		return v
	}
	v.Errors = append(v.Errors, errs...)

	views := map[string]SessionView{}
	live := make([]units.Live, 0, len(rows))
	caches := map[string]*history.Cache{}
	for _, r := range rows {
		caches[r.ID] = cacheOf(r)
		repo, _ := session.Place(r.Cwd)
		views[r.ID] = s.view(r, prio[r.ID])
		live = append(live, units.Live{ID: r.ID, Repo: repo, Status: r.Status, Since: r.Since})
	}
	res := units.Compute(us, live)
	s.observe(res, views, caches)
	bySlug := map[string]*units.Unit{}
	for i := range us {
		bySlug[us[i].Slug] = &us[i]
	}
	liveIDs := map[string]bool{}
	for _, r := range rows {
		liveIDs[r.ID] = true
	}
	resolve := s.resumeResolver()
	for _, g := range res.Groups {
		ug := UnitGroup{
			Key: g.Key, Auto: g.Auto, Name: g.Name, Kind: g.Kind, Parents: orEmpty(g.Parents),
			Priority: g.Priority, Ongoing: g.Ongoing, OpenTasks: len(g.Tasks),
			Tasks: []UnitTask{}, Sessions: []UnitSession{}, Links: g.Links, Repos: unitRepos(bySlug[g.Slug], us),
			Recent: s.recent(g, bySlug[g.Slug], liveIDs, resolve),
		}
		if g.Slug != "" {
			slug := g.Slug
			ug.Slug = &slug
		}
		for _, t := range g.Tasks {
			ut := UnitTask{Text: t.Text, Owner: t.Owner, Waiting: t.Waiting, Line: t.Line, Raw: t.Raw, Sessions: t.Sessions}
			if t.Due != "" {
				d := t.Due
				ut.Due = &d
			}
			ug.Tasks = append(ug.Tasks, ut)
		}
		for _, id := range g.Sessions {
			ug.Sessions = append(ug.Sessions, UnitSession{SessionView: views[id], Task: g.Task[id]})
		}
		v.Groups = append(v.Groups, ug)
	}
	for _, g := range res.Parked {
		pu := ParkedUnit{Key: g.Key, Name: g.Name, Kind: g.Kind, Sessions: []SessionView{}}
		for _, id := range g.Sessions {
			pu.Sessions = append(pu.Sessions, views[id])
		}
		v.Parked = append(v.Parked, pu)
	}
	onBoard := map[string]bool{}
	for _, g := range res.Groups {
		onBoard[g.Key] = true
	}
	for _, g := range res.Parked {
		onBoard[g.Key] = true
	}
	for _, u := range us {
		if u.Status == "archived" && !onBoard[u.Slug] {
			v.Archived = append(v.Archived, ArchivedUnit{Key: u.Slug, Name: u.Name, Kind: u.Kind})
		}
	}
	sort.SliceStable(v.Archived, func(i, j int) bool {
		a, b := strings.ToLower(v.Archived[i].Name), strings.ToLower(v.Archived[j].Name)
		if a != b {
			return a < b
		}
		return v.Archived[i].Key < v.Archived[j].Key
	})
	for _, n := range res.NeedsYou {
		v.NeedsYou = append(v.NeedsYou, NeedsView{SessionView: views[n.ID], Unit: n.Group})
	}
	return v
}

func orEmpty(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

package web

import (
	"cc-cockpit/internal/session"
	"cc-cockpit/internal/units"
)

// UnitsView is the context units part of /state.
type UnitsView struct {
	Groups   []UnitGroup  `json:"groups"`
	Parked   []ParkedUnit `json:"parked"`
	NeedsYou []NeedsView  `json:"needsYou"`
	Errors   []string     `json:"errors"`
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
	// Instructions is the unit's "## Instructions" section; "" without one.
	Instructions string `json:"instructions"`
	// Recent are the ended sessions last seen here that can be resumed.
	Recent []RecentSession `json:"recent"`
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
	// Doc is the task's document ("<slug>/<name>.md" in the units folder); null without one.
	Doc *string `json:"doc"`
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

// NeedsView is a waiting or idle session with its group's key.
type NeedsView struct {
	SessionView
	Unit string `json:"unit"`
}

// buildUnits reads the units folder and groups the sessions (in feed order, names applied) under it.
func (s *Server) buildUnits(rows []session.Session, prio map[string]int) *UnitsView {
	v := &UnitsView{Groups: []UnitGroup{}, Parked: []ParkedUnit{}, NeedsYou: []NeedsView{}, Errors: []string{}}
	us, errs, err := units.Load(s.cfg.UnitsDir)
	if err != nil {
		v.Errors = append(v.Errors, err.Error())
		return v
	}
	v.Errors = append(v.Errors, errs...)

	views := map[string]SessionView{}
	live := make([]units.Live, 0, len(rows))
	for _, r := range rows {
		repo, _ := session.Place(r.Cwd)
		views[r.ID] = s.view(r, prio[r.ID])
		live = append(live, units.Live{ID: r.ID, Repo: repo, Status: r.Status, Since: r.Since})
	}
	res := units.Compute(us, live)
	s.observe(res, views)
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
			Tasks: []UnitTask{}, Sessions: []UnitSession{}, Links: g.Links,
			Recent: s.recent(g, bySlug[g.Slug], liveIDs, resolve),
		}
		if g.Slug != "" {
			slug := g.Slug
			ug.Slug = &slug
		}
		if u := bySlug[g.Slug]; u != nil {
			ug.Instructions = u.Instructions
		}
		for _, t := range g.Tasks {
			ut := UnitTask{Text: t.Text, Owner: t.Owner, Waiting: t.Waiting, Line: t.Line, Raw: t.Raw, Sessions: t.Sessions}
			if t.Due != "" {
				d := t.Due
				ut.Due = &d
			}
			if t.Doc != "" {
				d := t.Doc
				ut.Doc = &d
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

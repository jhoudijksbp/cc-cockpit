package web

import (
	"os"
	"path/filepath"
	"time"

	"cc-cockpit/internal/history"
	"cc-cockpit/internal/inbox"
	"cc-cockpit/internal/names"
	"cc-cockpit/internal/order"
	"cc-cockpit/internal/presets"
	"cc-cockpit/internal/session"
)

// State is what GET /state answers.
type State struct {
	GeneratedAt  time.Time `json:"generatedAt"`
	Feed         string    `json:"feed"` // ok | unreachable
	Error        string    `json:"error"`
	Liveness     string    `json:"liveness"`
	PresetErrors []string  `json:"presetErrors"`
	Counts       Counts    `json:"counts"`
	Groups       []Group   `json:"groups"`
	// Units is the context units view; null without a units folder.
	Units *UnitsView `json:"units"`
	// Sync is the unit sync (sync.go); null without a sync_command.
	Sync *SyncStatus `json:"sync"`
}

// Counts feed the summary line, like the tmux status bar.
type Counts struct {
	Waiting    int `json:"waiting"`
	Idle       int `json:"idle"`
	Background int `json:"background"`
	Busy       int `json:"busy"`
	Sessions   int `json:"sessions"`
	P1NeedsYou int `json:"p1NeedsYou"`
}

// Group is a preset folder (or a repo without preset) and its live sessions.
type Group struct {
	Key      string        `json:"key"`
	Name     string        `json:"name"`
	Auto     bool          `json:"auto"`
	Folder   string        `json:"folder"`
	Sessions []SessionView `json:"sessions"`
}

// SessionView is one row of the page.
type SessionView struct {
	ID         string    `json:"id"`
	Title      string    `json:"title"`
	Subtitle   string    `json:"subtitle"`
	Name       string    `json:"name"`
	Repo       string    `json:"repo"`
	Worktree   string    `json:"worktree"`
	Branch     string    `json:"branch"`
	Status     string    `json:"status"`
	WaitingFor string    `json:"waitingFor"`
	Since      time.Time `json:"since"`
	Tasks      int       `json:"tasks"`
	Priority   int       `json:"priority"`
	Model      string    `json:"model"`
	Effort     string    `json:"effort"`
	Context    int64     `json:"context"`
	Cost       *float64  `json:"cost"`
	// Cold is when the prompt cache of a big session that waits for the user
	// runs out; nil when there is nothing to warn about.
	Cold   *ColdView       `json:"cold"`
	Agents []session.Agent `json:"agents"`
	// Copies: how many processes run this conversation (2 and up), else 0.
	Copies int `json:"copies"`
	// Launch is how its launcher was started (folders with ~); nil when unknown.
	Launch *LaunchView `json:"launch"`
}

// ColdView is when a session's prompt cache expires, and what its next prompt
// then costs extra: the whole context is written to the cache again.
type ColdView struct {
	At   time.Time `json:"at"`
	Cost *float64  `json:"cost"` // null without a price
}

// coldContext is the context from which a cold cache is worth a warning: below
// it the reload is cheap, and marking every row would only be noise.
const coldContext = 100_000

// cacheOf is what a session's prompt cache depends on, nil when that is not
// known. The clock starts at the last answer. While the session waits on a
// question that answer is not in the transcript yet (and an older feed reports
// none), so the last state change counts. The mark and the history both use
// this, so they cannot differ.
func cacheOf(r session.Session) *history.Cache {
	st := r.Stats
	if st == nil || st.Context <= 0 {
		return nil
	}
	last := st.LastAnswer
	if r.Status == session.Waiting || last.IsZero() {
		last = r.Since
	}
	if last.IsZero() {
		return nil
	}
	return &history.Cache{Context: st.Context, LastAnswer: last.UTC(), Model: st.Model, OneHour: st.Usage[st.Model].CacheWrite1h > 0}
}

// cold is the ColdView of a session, nil when it is small or not waiting for
// the user.
func (s *Server) cold(r session.Session) *ColdView {
	c := cacheOf(r)
	if c == nil || c.Context < coldContext || !session.NeedsYou(r.Status) {
		return nil
	}
	return &ColdView{At: c.Expires().UTC(), Cost: s.reloadCost(*c)}
}

// reloadCost is what loading the context again costs, nil without a price.
func (s *Server) reloadCost(c history.Cache) *float64 {
	if d, known := s.cfg.Prices.Reload(c.Model, c.Context, c.OneHour); known {
		return &d
	}
	return nil
}

// build turns a feed snapshot into the page's state.
func (s *Server) build(snap session.Snapshot, feedErr error) State {
	st := State{
		GeneratedAt:  s.cfg.Now().UTC(),
		Feed:         "ok",
		Liveness:     snap.Liveness,
		PresetErrors: []string{},
		Groups:       []Group{},
		Sync:         s.syncStatus(),
	}
	if feedErr != nil {
		st.Feed, st.Error, st.Liveness = "unreachable", feedErr.Error(), session.Unknown
		return st
	}
	if st.Liveness == "" {
		st.Liveness = session.Unknown
	}
	ps, errs, err := presets.Load(s.cfg.PresetsPath)
	if err != nil && !os.IsNotExist(err) {
		st.PresetErrors = append(st.PresetErrors, err.Error())
	}
	for _, e := range errs {
		st.PresetErrors = append(st.PresetErrors, e.Error())
	}

	// One read of the priorities per state, so the sort is consistent and
	// does not stat the file per comparison.
	prio := map[string]int{}
	rows := append([]session.Session(nil), snap.Sessions...)
	for _, r := range rows {
		prio[r.ID] = s.cfg.Prio.Get(r.ID)
	}
	get := func(string) string { return "" }
	if s.cfg.Names != nil {
		get = s.cfg.Names.Get
	}
	names.Apply(rows, get, ps)
	feedRows := append([]session.Session(nil), rows...) // feed order, for the units view
	order.Sort(rows, func(id string) int { return prio[id] })

	groups := newGrouper(ps)
	for _, r := range rows {
		v := s.view(r, prio[r.ID])
		groups.add(v)
		st.Counts.Sessions++
		switch r.Status {
		case session.Waiting:
			st.Counts.Waiting++
		case session.Idle:
			st.Counts.Idle++
		case session.Background:
			st.Counts.Background++
		case session.Busy:
			st.Counts.Busy++
		}
		if v.Priority == 1 && session.NeedsYou(r.Status) {
			st.Counts.P1NeedsYou++
		}
	}
	st.Groups = groups.list
	if s.cfg.UnitsDir != "" {
		if s.cfg.History != nil {
			s.cfg.History.Confirm(endedIDs(snap))
		}
		st.Units = s.buildUnits(feedRows, prio)
	}
	return st
}

// view is the title and subtitle rules plus the numbers the inbox shows.
func (s *Server) view(r session.Session, prio int) SessionView {
	repo, worktree := session.Place(r.Cwd)
	v := SessionView{
		ID: r.ID, Repo: repo, Worktree: worktree,
		Status: r.Status, WaitingFor: r.WaitingFor, Since: r.Since.UTC(),
		Tasks: r.Tasks, Priority: prio, Agents: r.Agents, Copies: r.Copies,
	}
	if v.Agents == nil {
		v.Agents = []session.Agent{}
	}
	v.Launch = s.liveLaunch(r.ID)
	v.Cold = s.cold(r)
	if r.Named {
		v.Name = r.Name
	}
	var stTitle string
	if st := r.Stats; st != nil {
		stTitle = st.Title
		v.Branch = st.Branch
		if st.Model != "" {
			v.Model = inbox.ShortModel(st.Model)
		}
		v.Effort, v.Context = st.Effort, st.Context
		if s.cfg.Prices != nil && len(st.Usage) > 0 {
			if d, known := s.cfg.Prices.Of(st.Usage); known {
				v.Cost = &d
			}
		}
		// Claude's own custom title (/name) comes after the user's name here.
		v.Title = first(v.Name, st.CustomTitle, st.Title)
	} else {
		v.Title = v.Name
	}
	if v.Title == "" {
		v.Title = first(r.Name, filepath.Base(r.Cwd))
	}
	if stTitle != "" && stTitle != v.Title {
		v.Subtitle = stTitle
	}
	return v
}

func first(ss ...string) string {
	for _, s := range ss {
		if s != "" {
			return s
		}
	}
	return ""
}

// grouper puts sessions, already in inbox order, into groups. A group shows up
// where its first (most urgent) session is, so the group holding the most
// urgent session comes first.
type grouper struct {
	ps    []presets.Preset
	names map[string]string // folder -> preset names joined
	list  []Group
	index map[string]int
}

func newGrouper(ps []presets.Preset) *grouper {
	g := &grouper{ps: ps, names: map[string]string{}, index: map[string]int{}}
	for _, p := range ps {
		folder := filepath.Clean(p.Folder)
		if n, ok := g.names[folder]; ok {
			g.names[folder] = n + " / " + p.Label()
		} else {
			g.names[folder] = p.Label()
		}
	}
	return g
}

func (g *grouper) add(v SessionView) {
	key, name, folder, auto := "repo:"+v.Repo, v.Repo, "", true
	if p, ok := presets.ForRepo(g.ps, v.Repo); ok {
		f := filepath.Clean(p.Folder)
		key, name, folder, auto = "preset:"+f, g.names[f], f, false
	}
	i, ok := g.index[key]
	if !ok {
		i = len(g.list)
		g.index[key] = i
		g.list = append(g.list, Group{Key: key, Name: name, Auto: auto, Folder: folder, Sessions: []SessionView{}})
	}
	g.list[i].Sessions = append(g.list[i].Sessions, v)
}

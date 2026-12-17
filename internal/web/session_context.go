package web

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"cc-cockpit/internal/session"
	"cc-cockpit/internal/units"
)

// What /session/context gives a session at most; longer text is cut with a
// note that names the full file.
const (
	MaxInstructions = 8 << 10
	MaxReferences   = 4 << 10
	MaxTaskDocument = 16 << 10
)

func (s *Server) registerSessionContext() {
	s.mux.HandleFunc("/session/context", s.sessionAPI(http.MethodGet, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		writeJSON(w, http.StatusOK, s.sessionContext(q.Get("id"), q.Get("cwd")))
	}))
}

// sessionContext is GET /session/context: the context of the unit a session
// works in. A session the feed does not list yet (it asks at its very start)
// is matched to the one pending page start for the repo of cwd, else to the
// unit that claims that repo.
func (s *Server) sessionContext(sid, cwd string) map[string]any {
	if sid == "" {
		return map[string]any{"ok": false, "reason": "'id' is missing: pass the session ID"}
	}
	us, _, err := units.Load(s.cfg.UnitsDir)
	if err != nil {
		return map[string]any{"ok": false, "reason": "could not read the unit files: " + err.Error()}
	}
	snap, ferr := s.cfg.Fetch()
	live := unitInput(snap, ferr).Live
	known := false
	for _, l := range live {
		known = known || l.ID == sid
	}
	repo := ""
	if strings.HasPrefix(cwd, "/") {
		repo, _ = session.Place(filepath.Clean(cwd))
	}
	slug, task := "", ""
	if !known {
		slug, task = s.pendingFor(repo)
	}
	if slug == "" {
		if !known && repo != "" {
			live = append(live, units.Live{ID: sid, Repo: repo, Status: session.Busy, Since: s.cfg.Now()})
		}
		g, ok := groupOfSession(units.Compute(us, live), sid)
		switch {
		case !ok:
			return noUnit("this session is not in a context unit: its folder is not a repo, and the cockpit does not list it")
		case g.Key == units.Ambiguous:
			return noUnit(fmt.Sprintf("the repo %s is in more than one context unit (%s): choose one for this session on the cockpit page",
				repoOf(live, sid), strings.Join(claiming(us, repoOf(live, sid)), ", ")))
		case g.Auto || g.Slug == "":
			return noUnit(fmt.Sprintf("the repo %s is in no context unit: assign it to one on the cockpit page", repoOf(live, sid)))
		}
		slug = g.Slug
	}
	var u *units.Unit
	for i := range us {
		if us[i].Slug == slug {
			u = &us[i]
		}
	}
	if u == nil {
		return noUnit("this session's context unit has no file yet")
	}
	file := filepath.Join(s.cfg.UnitsDir, slug+".md")
	out := map[string]any{
		"ok": true, "unit": u.Name, "slug": slug, "note": nil,
		"instructions": capText(u.Instructions, MaxInstructions, file),
		"references":   map[string]any{"links": orLinks(u.Links), "text": capText(u.References, MaxReferences, file)},
		"task":         nil,
	}
	if task == "" {
		task = u.TaskSessions[sid]
	}
	for _, t := range u.Tasks {
		if task == "" || t.Text != task {
			continue
		}
		tv := map[string]any{"text": t.Text, "owner": t.Owner, "waiting": t.Waiting, "due": nil, "doc": nil, "document": nil}
		if t.Due != "" {
			tv["due"] = t.Due
		}
		if t.Doc != "" {
			tv["doc"] = t.Doc
			if text, ok := s.readDoc(t.Doc); ok {
				tv["document"] = capText(text, MaxTaskDocument, filepath.Join(s.cfg.UnitsDir, t.Doc))
			}
		}
		out["task"] = tv
		break
	}
	return out
}

func noUnit(note string) map[string]any {
	return map[string]any{"ok": true, "unit": nil, "note": note}
}

// pendingFor is the unit and task of the one pending page start for a repo.
func (s *Server) pendingFor(repo string) (slug, task string) {
	if repo == "" {
		return "", ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, p := range s.pending {
		if p.unit != "" && p.repo == repo && s.cfg.Now().Sub(p.since) < PendingFor {
			n++
			slug, task = p.unit, p.task
		}
	}
	if n != 1 {
		return "", ""
	}
	return slug, task
}

func groupOfSession(res units.Result, sid string) (units.Group, bool) {
	for _, gs := range [][]units.Group{res.Groups, res.Parked} {
		for _, g := range gs {
			for _, id := range g.Sessions {
				if id == sid {
					return g, true
				}
			}
		}
	}
	return units.Group{}, false
}

func repoOf(live []units.Live, sid string) string {
	for _, l := range live {
		if l.ID == sid {
			return l.Repo
		}
	}
	return ""
}

// claiming are the names of the active units that list a repo.
func claiming(us []units.Unit, repo string) []string {
	var out []string
	for _, u := range us {
		if u.Status != "active" {
			continue
		}
		for _, r := range u.Repos {
			if r == repo {
				out = append(out, u.Name)
			}
		}
	}
	sort.Strings(out)
	return out
}

func orLinks(l []units.Link) []units.Link {
	if l == nil {
		return []units.Link{}
	}
	return l
}

// capText cuts text at max bytes (on a rune boundary) with a note naming the
// full file; "" stays "".
func capText(text string, max int, file string) string {
	if len(text) <= max {
		return text
	}
	cut := max
	for cut > 0 && !utf8.RuneStart(text[cut]) {
		cut--
	}
	return strings.TrimRight(text[:cut], " \n") + fmt.Sprintf("\n\n[Cut at %d KB: the full text is in %s]", max>>10, file)
}

// readDoc reads a task document of the units folder; false when it is
// missing or lies outside the folder.
func (s *Server) readDoc(rel string) (string, bool) {
	root, err := filepath.EvalSymlinks(s.cfg.UnitsDir)
	if err != nil {
		return "", false
	}
	p, err := filepath.EvalSymlinks(filepath.Join(root, rel))
	if err != nil || !strings.HasPrefix(p, root+string(filepath.Separator)) {
		return "", false
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return "", false
	}
	return string(b), true
}

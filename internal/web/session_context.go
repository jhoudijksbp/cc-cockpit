package web

import (
	"fmt"
	"net/http"
	"path/filepath"
	"sort"
	"strings"

	"cc-cockpit/internal/session"
	"cc-cockpit/internal/units"
)

func (s *Server) registerSessionContext() {
	s.mux.HandleFunc("/session/context", s.sessionAPI(http.MethodGet, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		ctx := s.sessionContext(q.Get("id"), q.Get("cwd"))
		if q.Get("format") == "text" {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			_, _ = w.Write([]byte(s.contextText(ctx)))
			return
		}
		writeJSON(w, http.StatusOK, ctx)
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
	us, _, err := s.unitStore().Load()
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
		slug, task = s.pendingFor(repo, sid)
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
	if u.Status == "archived" {
		return noUnit("the context unit " + u.Name + " is archived")
	}
	out := map[string]any{
		"ok": true, "unit": u.Name, "slug": slug, "note": nil,
		"page": u.Body, "bytes": len(u.Body), "links": orLinks(u.Links), "task": nil,
	}
	if task == "" {
		task = u.TaskSessions[sid]
	}
	for _, t := range u.Tasks {
		if task == "" || t.Text != task {
			continue
		}
		tv := map[string]any{"text": t.Text, "owner": t.Owner, "waiting": t.Waiting, "due": nil}
		if t.Due != "" {
			tv["due"] = t.Due
		}
		out["task"] = tv
		break
	}
	return out
}

// contextText is the answer as Markdown for Claude's context (what the
// SessionStart hook prints): the unit's name, the task, the page as it is and
// the links. "" for a refusal and for a session outside a unit, so sessions
// that have nothing to do with units get nothing.
func (s *Server) contextText(ctx map[string]any) string {
	if ctx["ok"] != true || ctx["unit"] == nil { // the note is in the JSON answer
		return ""
	}
	var b strings.Builder
	unit, _ := ctx["unit"].(string)
	fmt.Fprintf(&b, "# Context unit: %s\n", unit)
	if t, ok := ctx["task"].(map[string]any); ok {
		fmt.Fprintf(&b, "\nThe task of this session: %s\n", t["text"])
		var tags []string
		if o, _ := t["owner"].(string); o != "" {
			tags = append(tags, "owner: "+o)
		}
		if w, _ := t["waiting"].(string); w != "" {
			tags = append(tags, "waiting on: "+w)
		}
		if d, _ := t["due"].(string); d != "" {
			tags = append(tags, "due: "+d)
		}
		if len(tags) > 0 {
			b.WriteString("(" + strings.Join(tags, ", ") + ")\n")
		}
	}
	page, _ := ctx["page"].(string)
	if page != "" {
		b.WriteString("\n" + page)
		if !strings.HasSuffix(page, "\n") {
			b.WriteString("\n")
		}
	}
	var links []units.Link // those the page does not have yet (an old file with links in its frontmatter)
	all, _ := ctx["links"].([]units.Link)
	for _, l := range all {
		if !strings.Contains(page, l.URL) {
			links = append(links, l)
		}
	}
	if len(links) > 0 {
		b.WriteString("\nLinks:\n\n")
		for _, l := range links {
			where := l.URL
			if l.Kind == "path" {
				where += " (a folder or file on the user's Mac; inside this container only if it is one of the /workspaces folders)"
			}
			fmt.Fprintf(&b, "- %s: %s\n", l.Label, where)
		}
	}
	return b.String()
}

func noUnit(note string) map[string]any {
	return map[string]any{"ok": true, "unit": nil, "note": note}
}

// pendingFor is the unit and task of the page start a session that the feed
// does not list yet came from: the one it got before, else the one start for
// its repo that no other session has asked for (which is then its own).
func (s *Server) pendingFor(repo, sid string) (slug, task string) {
	if repo == "" {
		return "", ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	free := -1
	n := 0
	for i := range s.pending {
		p := &s.pending[i]
		if p.unit == "" || p.repo != repo || s.cfg.Now().Sub(p.since) >= PendingFor {
			continue
		}
		if p.asked == sid {
			return p.unit, p.task
		}
		if p.asked == "" {
			free, n = i, n+1
		}
	}
	if n != 1 {
		return "", ""
	}
	s.pending[free].asked = sid
	return s.pending[free].unit, s.pending[free].task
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
	out := make([]units.Link, len(l))
	for i, x := range l {
		x.Editable = false // for the page only
		out[i] = x
	}
	return out
}

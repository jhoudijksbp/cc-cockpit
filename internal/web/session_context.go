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
		ctx := s.sessionContext(q.Get("id"), q.Get("cwd"))
		if q.Get("format") == "text" {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			_, _ = w.Write([]byte(s.contextText(ctx, q.Get("id"))))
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
		if t.Doc != "" && strings.HasPrefix(t.Doc, slug+"/") { // a link into another unit's folder is not this task's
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

// contextText is the answer as Markdown for Claude's context (what the
// SessionStart hook prints); "" for a refusal and for a session outside a
// unit, so sessions that have nothing to do with units get nothing.
func (s *Server) contextText(ctx map[string]any, sid string) string {
	if ctx["ok"] != true {
		return ""
	}
	var b strings.Builder
	if ctx["unit"] == nil { // nothing to add; the note is in the JSON answer
		return ""
	}
	unit, _ := ctx["unit"].(string)
	fmt.Fprintf(&b, "# Context unit: %s\n\nThis session works in the context unit %q on the user's cockpit: a piece of work "+
		"with its own instructions, references and tasks. Use them; they come from the user.\n", unit, unit)
	if ins, _ := ctx["instructions"].(string); ins != "" {
		b.WriteString("\n## Instructions\n\n" + ins + "\n")
	}
	refs, _ := ctx["references"].(map[string]any)
	links, _ := refs["links"].([]units.Link)
	text, _ := refs["text"].(string)
	if len(links) > 0 || text != "" {
		b.WriteString("\n## References\n\n")
		for _, l := range links {
			where := l.URL
			if l.Kind == "path" {
				where += " (a folder or file on the user's Mac; inside this container only if it is one of the /workspaces folders)"
			}
			fmt.Fprintf(&b, "- %s: %s\n", l.Label, where)
		}
		if text != "" {
			if len(links) > 0 {
				b.WriteString("\n")
			}
			b.WriteString(text + "\n")
		}
	}
	if t, ok := ctx["task"].(map[string]any); ok {
		fmt.Fprintf(&b, "\n## The task of this session\n\n%s\n", t["text"])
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
		if doc, _ := t["document"].(string); doc != "" {
			fmt.Fprintf(&b, "\n### Task document (%s)\n\n%s\n", t["doc"], strings.TrimRight(doc, "\n"))
		}
		fmt.Fprintf(&b, "\nTo keep what you learn about this task for later sessions, append it to the task document: "+
			"POST http://host.docker.internal:%d/session/docs/append with JSON {\"id\": %q, \"text\": \"...\"} "+
			"(no Origin header). Ask the user before you do.\n", s.cfg.Port, sid)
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

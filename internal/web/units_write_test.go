package web

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"cc-cockpit/internal/session"
	"cc-cockpit/internal/units"
)

const unitsOrigin = "http://127.0.0.1:47232"

func unitsEnv(t *testing.T) (*env, string) {
	t.Helper()
	e := newEnv(t, "",
		sess("s1", "/workspaces/a", session.Busy, mins(5)),
		sess("s2", "/workspaces/b", session.Busy, mins(9)),
		sess("s3", "/workspaces/b", session.Waiting, mins(1)),
	)
	root := t.TempDir()
	dir := filepath.Join(root, "units")
	e.srv.cfg.UnitsDir = dir
	e.srv.cfg.UnitState = filepath.Join(root, "state", "unit-state.json")
	return e, dir
}

func (e *env) unitsPost(route string, body any) (int, map[string]json.RawMessage) {
	b, _ := json.Marshal(body)
	w := e.post(route, string(b))
	var out map[string]json.RawMessage
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func unitFiles(t *testing.T, dir string) []string {
	t.Helper()
	es, _ := os.ReadDir(dir)
	var out []string
	for _, e := range es {
		n := e.Name()
		if e.IsDir() {
			n += ".md" // a unit folder shows as <slug>.md
		}
		out = append(out, n)
	}
	return out
}

func TestUnitWritesRoundtripReturnsState(t *testing.T) {
	e, dir := unitsEnv(t)
	code, out := e.unitsPost("/units/rename", map[string]any{"key": "repo:a", "name": "Alpha"})
	if code != 200 || string(out["ok"]) != "true" {
		t.Fatalf("%d %v", code, out)
	}
	var st State
	if err := json.Unmarshal(out["state"], &st); err != nil {
		t.Fatal(err)
	}
	if st.Units == nil || len(st.Units.Groups) == 0 || st.Units.Groups[0].Name != "Alpha" || st.Units.Groups[0].Key != "alpha" {
		t.Fatalf("state: %s", out["state"])
	}
	if got := unitFiles(t, dir); len(got) != 1 || got[0] != "alpha.md" {
		t.Fatalf("files: %v", got)
	}
	// the same state as GET /state
	if got := e.state(t); got.Units.Groups[0].Key != "alpha" {
		t.Fatalf("GET: %+v", got.Units.Groups)
	}
	// a rejected write: 200, ok false, a reason
	code, out = e.unitsPost("/units/park", map[string]any{"key": "nope"})
	if code != 200 || string(out["ok"]) != "false" || string(out["reason"]) != `"unknown unit"` {
		t.Fatalf("%d %v", code, out)
	}
}

func TestStateListsReposAndWhoSharesThem(t *testing.T) {
	e, _ := unitsEnv(t)
	for _, s := range []struct {
		route string
		body  map[string]any
	}{
		{"/units/new", map[string]any{"name": "One"}},
		{"/units/new", map[string]any{"name": "Two"}},
		{"/units/repos/add", map[string]any{"key": "one", "repo": "shop"}},
		{"/units/repos/add", map[string]any{"key": "one", "repo": "tools"}},
		{"/units/repos/add", map[string]any{"key": "two", "repo": "shop"}},
	} {
		if code, out := e.unitsPost(s.route, s.body); code != 200 || string(out["ok"]) != "true" {
			t.Fatalf("%s: %d %s", s.route, code, out["reason"])
		}
	}
	repos := func(key string) string {
		for _, g := range e.state(t).Units.Groups {
			if g.Key == key {
				b, _ := json.Marshal(g.Repos)
				return string(b)
			}
		}
		return "no group"
	}
	if got := repos("one"); got != `[{"name":"shop","alsoIn":["Two"]},{"name":"tools","alsoIn":[]}]` {
		t.Fatal(got)
	}
	if code, out := e.unitsPost("/units/park", map[string]any{"key": "two"}); code != 200 || string(out["ok"]) != "true" {
		t.Fatal(string(out["reason"]))
	}
	if got := repos("one"); got != `[{"name":"shop","alsoIn":[]},{"name":"tools","alsoIn":[]}]` { // a parked unit claims nothing
		t.Fatal(got)
	}
}

func TestUnitWritesFullFlow(t *testing.T) {
	e, dir := unitsEnv(t)
	steps := []struct {
		route string
		body  map[string]any
	}{
		{"/units/new", map[string]any{"name": "Billing API"}},
		{"/units/tasks/add", map[string]any{"key": "billing-api", "text": "Fix invoice export", "owner": "Jan"}},
		{"/units/links/add", map[string]any{"key": "billing-api", "url": "https://github.com/acme/billing/pull/3"}},
		{"/sessions/move", map[string]any{"id": "s1", "to": "billing-api"}},
		{"/sessions/task", map[string]any{"id": "s1"}},
		{"/units/ongoing", map[string]any{"key": "billing-api", "ongoing": true}},
		{"/units/order", map[string]any{"order": []string{"billing-api", "repo:b"}}},
		{"/units/park", map[string]any{"key": "billing-api"}},
		{"/units/unpark", map[string]any{"key": "billing-api"}},
	}
	for _, s := range steps {
		if s.route == "/sessions/task" { // the task's line comes from the state, as on the page
			tk := e.state(t).Units.Groups[0].Tasks[0]
			s.body["task"] = map[string]any{"line": tk.Line, "raw": tk.Raw}
		}
		if code, out := e.unitsPost(s.route, s.body); code != 200 || string(out["ok"]) != "true" {
			t.Fatalf("%s: %d %s", s.route, code, out["reason"])
		}
	}
	st := e.state(t)
	g := st.Units.Groups[0]
	if g.Key != "billing-api" || !g.Ongoing || len(g.Tasks) != 1 || len(g.Links) != 1 || len(g.Sessions) != 1 || len(g.Tasks[0].Sessions) != 1 {
		t.Fatalf("group: %+v", g)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "billing-api", "index.md"))
	if strings.Contains(string(b), "task_sessions") || strings.Contains(string(b), "sessions:") || !strings.Contains(string(b), "ongoing: true") {
		t.Fatalf("file: %s", b)
	}
	sb, _ := os.ReadFile(e.srv.cfg.UnitState)
	if !strings.Contains(string(sb), `"s1": "Fix invoice export"`) {
		t.Fatalf("state: %s", sb)
	}
	// A unit with a running session is not deleted: s1 first moves to another unit.
	if code, out := e.unitsPost("/units/delete", map[string]any{"key": "billing-api"}); code != 200 || string(out["ok"]) != "false" ||
		string(out["reason"]) != `"this context unit has running sessions: end them or move them to another unit first"` {
		t.Fatalf("delete with a session: %d %s %s", code, out["ok"], out["reason"])
	}
	if code, out := e.unitsPost("/sessions/move", map[string]any{"id": "s1", "toNew": "Elsewhere"}); code != 200 || string(out["ok"]) != "true" {
		t.Fatalf("move to a new unit: %d %s", code, out["reason"])
	}
	if code, out := e.unitsPost("/units/delete", map[string]any{"key": "billing-api"}); code != 200 || string(out["ok"]) != "true" {
		t.Fatal(string(out["reason"]))
	}
	if got := unitFiles(t, dir); len(got) != 1 || got[0] != "elsewhere.md" { // no auto group became a unit on the way
		t.Fatalf("files: %v", got)
	}
}

func TestUnitWritesChecks(t *testing.T) {
	e, dir := unitsEnv(t)
	routes := make([]string, 0, len(units.Routes))
	for r := range units.Routes {
		routes = append(routes, r)
	}
	body := `{"key":"repo:a","name":"N","order":["repo:a"],"from":"repo:a","into":"repo:b","id":"s1","toNew":"N"}`
	for _, route := range routes {
		for name, c := range map[string]struct{ origin, ctype string }{
			"no origin":      {"", "application/json"},
			"foreign origin": {"http://evil.example", "application/json"},
		} {
			if w := e.do("POST", route, c.origin, c.ctype, body); w.Code != 403 {
				t.Errorf("%s %s: %d", route, name, w.Code)
			}
		}
		if w := e.do("POST", route, unitsOrigin, "text/plain", body); w.Code != 415 {
			t.Errorf("%s text/plain: %d", route, w.Code)
		}
		if w := e.do("POST", route, unitsOrigin, "application/json", "not json"); w.Code != 400 {
			t.Errorf("%s bad json: %d", route, w.Code)
		}
		if w := e.do("POST", route, unitsOrigin, "application/json", "null"); w.Code != 400 {
			t.Errorf("%s null: %d", route, w.Code)
		}
		if w := e.do("POST", route, unitsOrigin, "application/json", "[]"); w.Code != 400 {
			t.Errorf("%s array: %d", route, w.Code)
		}
		if w := e.do("GET", route, unitsOrigin, "", ""); w.Code != 405 {
			t.Errorf("%s GET: %d", route, w.Code)
		}
		// the Host check comes first
		r := httptest.NewRequest("POST", route, strings.NewReader(body))
		r.Host, r.Header = "evil.example", map[string][]string{"Origin": {unitsOrigin}, "Content-Type": {"application/json"}}
		w := httptest.NewRecorder()
		e.srv.ServeHTTP(w, r)
		if w.Code != 403 {
			t.Errorf("%s host: %d", route, w.Code)
		}
	}
	if len(unitFiles(t, dir)) != 0 {
		t.Fatalf("a refused request wrote: %v", unitFiles(t, dir))
	}
	// body limits: 4 KiB by default, more for the task routes
	big := `{"order":["repo:a"],"x":"` + strings.Repeat("y", 5000) + `"}`
	if w := e.post("/units/order", big); w.Code != 413 {
		t.Errorf("big order: %d", w.Code)
	}
	bigTasks := `{"key":"repo:a","changes":[],"x":"` + strings.Repeat("y", 5000) + `"}`
	if w := e.post("/units/tasks/update", bigTasks); w.Code != 200 {
		t.Errorf("tasks/update takes 64 KiB: %d %s", w.Code, w.Body)
	}
	if w := e.post("/units/nope", `{}`); w.Code != 404 {
		t.Errorf("unknown route: %d", w.Code)
	}
}

func TestUnitWritesWithoutUnitsFolderAre404(t *testing.T) {
	e := newEnv(t, "", sess("s1", "/workspaces/a", session.Busy, mins(5)))
	for route := range units.Routes {
		if w := e.post(route, `{}`); w.Code != 404 {
			t.Errorf("%s: %d", route, w.Code)
		}
	}
}

func TestUnitWritesFeedDownAndRekeyHook(t *testing.T) {
	e, _ := unitsEnv(t)
	var got []units.Rekey
	e.srv.cfg.Rekey = func(r []units.Rekey) { got = append(got, r...) }
	if code, out := e.unitsPost("/units/rename", map[string]any{"key": "repo:a", "name": "Alpha"}); code != 200 || string(out["ok"]) != "true" {
		t.Fatalf("%d %s", code, out["reason"])
	}
	if len(got) != 1 || got[0] != (units.Rekey{From: "repo:a", To: "alpha"}) {
		t.Fatalf("rekeys: %v", got)
	}
	e.feedErr = os.ErrDeadlineExceeded
	code, out := e.unitsPost("/sessions/move", map[string]any{"id": "s1", "toNew": "N"})
	if code != 200 || string(out["ok"]) != "false" || string(out["reason"]) != `"the feed is unreachable"` {
		t.Fatalf("%d %v", code, out)
	}
	// unit-only writes still work, and the state says the feed is down
	code, out = e.unitsPost("/units/new", map[string]any{"name": "Offline"})
	if code != 200 || string(out["ok"]) != "true" || !strings.Contains(string(out["state"]), `"feed":"unreachable"`) {
		t.Fatalf("%d %s", code, out["state"])
	}
}

func TestUnitWritesUseTheTemplate(t *testing.T) {
	e, dir := unitsEnv(t)
	tpl := filepath.Join(t.TempDir(), "tpl.md")
	if err := os.WriteFile(tpl, []byte("---\nname:\n---\n\n# {{ name }}\n\nFrom the template.\n\n## Open tasks\n\n- [ ] \n"), 0o644); err != nil {
		t.Fatal(err)
	}
	e.srv.cfg.UnitTemplate = tpl
	if code, out := e.unitsPost("/units/new", map[string]any{"name": "Shop checkout"}); code != 200 || string(out["ok"]) != "true" {
		t.Fatalf("%d %s", code, out["reason"])
	}
	b, _ := os.ReadFile(filepath.Join(dir, "shop-checkout", "index.md"))
	if !strings.HasSuffix(string(b), "---\n\n# Shop checkout\n\nFrom the template.\n\n## Open tasks\n\n") {
		t.Fatalf("file: %q", b)
	}
}

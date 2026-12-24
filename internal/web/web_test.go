package web

import (
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"cc-cockpit/internal/cost"
	"cc-cockpit/internal/names"
	"cc-cockpit/internal/priority"
	"cc-cockpit/internal/session"
	"cc-cockpit/internal/transcript"
)

var t0 = time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

const host = "127.0.0.1:47232"

type env struct {
	srv      *Server
	snap     session.Snapshot
	feedErr  error
	prio     *priority.Store
	names    *names.Store
	jumpErr  error
	jumped   []string
	renamed  []string
	presetsP string
}

func newEnv(t *testing.T, presetsText string, ss ...session.Session) *env {
	t.Helper()
	dir := t.TempDir()
	e := &env{snap: session.Snapshot{Liveness: session.Live, Sessions: ss}}
	var err error
	if e.prio, err = priority.Open(filepath.Join(dir, "priorities.json")); err != nil {
		t.Fatal(err)
	}
	if e.names, err = names.Open(filepath.Join(dir, "names.json")); err != nil {
		t.Fatal(err)
	}
	e.presetsP = filepath.Join(dir, "presets")
	if presetsText != "" {
		if err := os.WriteFile(e.presetsP, []byte(presetsText), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	e.srv = New(Config{
		Port:    47232,
		Origins: []string{"http://127.0.0.1:8000"},
		Fetch:   func() (session.Snapshot, error) { return e.snap, e.feedErr },
		Prio:    e.prio, Names: e.names, PresetsPath: e.presetsP,
		Prices: cost.Builtin(),
		Jump:   func(id string) error { e.jumped = append(e.jumped, id); return e.jumpErr },
		Rename: func(id, n string) error { e.renamed = append(e.renamed, id+"="+n); return nil },
		Now:    func() time.Time { return t0 },
	})
	return e
}

func sess(id, cwd, status string, since time.Duration) session.Session {
	return session.Session{ID: id, Cwd: cwd, Status: status, Since: t0.Add(-since), ContainerID: "c-" + id, Liveness: session.Live}
}

func (e *env) do(method, path, origin, ctype, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Host = host
	if origin != "" {
		r.Header.Set("Origin", origin)
	}
	if ctype != "" {
		r.Header.Set("Content-Type", ctype)
	}
	w := httptest.NewRecorder()
	e.srv.ServeHTTP(w, r)
	return w
}

func (e *env) state(t *testing.T) State {
	t.Helper()
	w := e.do("GET", "/state", "", "", "")
	if w.Code != 200 {
		t.Fatalf("GET /state = %d %s", w.Code, w.Body)
	}
	var st State
	if err := json.Unmarshal(w.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	return st
}

func (e *env) post(path, body string) *httptest.ResponseRecorder {
	return e.do("POST", path, "http://127.0.0.1:47232", "application/json", body)
}

func ids(g Group) string {
	var out []string
	for _, s := range g.Sessions {
		out = append(out, s.ID)
	}
	return strings.Join(out, ",")
}

func TestGrouping(t *testing.T) {
	e := newEnv(t, `
billing   ~/Projects/billing-api
api-docs  ~/Projects/billing-api
shop      ~/Projects/web-shop
unused    ~/Projects/nothing
`,
		sess("b1", "/workspaces/billing-api", session.Busy, time.Hour),
		sess("s1", "/workspaces/web-shop", session.Idle, time.Minute),
		sess("b2", "/workspaces/billing-api/.claude/worktrees/fix", session.Waiting, time.Minute),
		sess("x1", "/workspaces/infra", session.Busy, time.Minute),
		sess("s2", "/workspaces/web-shop", session.Idle, time.Hour),
	)
	e.prio.Set("s2", 1)
	st := e.state(t)
	if len(st.Groups) != 3 {
		t.Fatalf("groups = %+v", st.Groups)
	}
	// billing holds the waiting session, so it comes first; web-shop has idle;
	// the auto group has only busy.
	g := st.Groups
	if g[0].Name != "billing / api-docs" || g[0].Auto || !strings.HasSuffix(g[0].Key, "/billing-api") || !strings.HasPrefix(g[0].Key, "preset:") {
		t.Errorf("group 0 = %+v", g[0])
	}
	if ids(g[0]) != "b2,b1" {
		t.Errorf("group 0 order = %s", ids(g[0]))
	}
	if g[1].Name != "shop" || ids(g[1]) != "s2,s1" { // s2 is P1
		t.Errorf("group 1 = %s %s", g[1].Name, ids(g[1]))
	}
	if g[2].Key != "repo:infra" || !g[2].Auto || g[2].Name != "infra" || g[2].Folder != "" {
		t.Errorf("group 2 = %+v", g[2])
	}
	if g[0].Sessions[0].Worktree != "fix" || g[0].Sessions[0].Repo != "billing-api" {
		t.Errorf("place = %+v", g[0].Sessions[0])
	}
	c := st.Counts
	if c.Waiting != 1 || c.Idle != 2 || c.Busy != 2 || c.Background != 0 || c.Sessions != 5 || c.P1NeedsYou != 1 {
		t.Errorf("counts = %+v", c)
	}
}

func TestNoPresetsFileAndBadLines(t *testing.T) {
	e := newEnv(t, "", sess("a", "/workspaces/infra", session.Idle, 0))
	st := e.state(t)
	if len(st.Groups) != 1 || !st.Groups[0].Auto || len(st.PresetErrors) != 0 {
		t.Errorf("state = %+v", st)
	}
	e = newEnv(t, "shop\n", sess("a", "/workspaces/infra", session.Idle, 0))
	if st := e.state(t); len(st.PresetErrors) != 1 || !strings.Contains(st.PresetErrors[0], "line 1") {
		t.Errorf("preset errors = %v", st.PresetErrors)
	}
}

func TestTitleSubtitleAndNumbers(t *testing.T) {
	mk := func(id string, st *transcript.Stats, claudeName string) session.Session {
		s := sess(id, "/workspaces/infra/sub", session.Idle, 0)
		s.Stats, s.Name = st, claudeName
		return s
	}
	usage := map[string]transcript.Usage{"claude-opus-5-5": {Input: 1000, Output: 1000}}
	e := newEnv(t, "",
		mk("named", &transcript.Stats{Title: "Fix retry", CustomTitle: "custom"}, "claude-name"),
		mk("custom", &transcript.Stats{Title: "Fix retry", CustomTitle: "custom"}, "claude-name"),
		mk("title", &transcript.Stats{Title: "Fix retry", Model: "claude-opus-5-5", Effort: "high", Context: 463000, Branch: "fix", Usage: usage}, "claude-name"),
		mk("name", &transcript.Stats{}, "claude-name"),
		mk("base", nil, ""),
		mk("unpriced", &transcript.Stats{Usage: map[string]transcript.Usage{"mystery": {Input: 5}}}, "n"),
	)
	e.names.Set("named", "mine")
	got := map[string]SessionView{}
	for _, s := range e.state(t).Groups[0].Sessions {
		got[s.ID] = s
	}
	cases := []struct{ id, title, sub, name string }{
		{"named", "mine", "Fix retry", "mine"},
		{"custom", "custom", "Fix retry", ""},
		{"title", "Fix retry", "", ""},
		{"name", "claude-name", "", ""},
		{"base", "infra", "", ""}, // no name: the default, the repo
	}
	for _, c := range cases {
		v := got[c.id]
		if v.Title != c.title || v.Subtitle != c.sub || v.Name != c.name {
			t.Errorf("%s: title %q subtitle %q name %q", c.id, v.Title, v.Subtitle, v.Name)
		}
	}
	v := got["title"]
	if v.Model != "opus-5.5" || v.Effort != "high" || v.Context != 463000 || v.Branch != "fix" || v.Cost == nil || *v.Cost <= 0 {
		t.Errorf("numbers = %+v", v)
	}
	if got["unpriced"].Cost != nil || got["base"].Cost != nil {
		t.Errorf("cost should be null without a price")
	}
	if got["base"].Agents == nil {
		t.Error("agents must be [] not null")
	}
}

func TestFeedUnreachable(t *testing.T) {
	e := newEnv(t, "shop ~/x/shop")
	e.feedErr = errors.New("connection refused")
	w := e.do("GET", "/state", "", "", "")
	var raw map[string]any
	json.Unmarshal(w.Body.Bytes(), &raw)
	if raw["feed"] != "unreachable" || raw["error"] != "connection refused" {
		t.Errorf("body = %s", w.Body)
	}
	if g, ok := raw["groups"].([]any); !ok || len(g) != 0 {
		t.Errorf("groups = %v", raw["groups"])
	}
}

func TestHostCheck(t *testing.T) {
	e := newEnv(t, "")
	for _, h := range []string{"127.0.0.1:47232", "localhost:47232", "[::1]:47232"} {
		r := httptest.NewRequest("GET", "/", nil)
		r.Host = h
		w := httptest.NewRecorder()
		e.srv.ServeHTTP(w, r)
		if w.Code != 200 {
			t.Errorf("host %s = %d", h, w.Code)
		}
	}
	for _, h := range []string{"evil.example:47232", "127.0.0.1:1", "127.0.0.1", "127.0.0.1.evil.example:47232"} {
		for _, path := range []string{"/", "/state", "/cockpit.js"} {
			r := httptest.NewRequest("GET", path, nil)
			r.Host = h
			w := httptest.NewRecorder()
			e.srv.ServeHTTP(w, r)
			if w.Code != 403 {
				t.Errorf("host %s %s = %d, want 403", h, path, w.Code)
			}
		}
	}
}

func TestOriginRules(t *testing.T) {
	e := newEnv(t, "", sess("a", "/workspaces/x", session.Idle, 0))
	// Same-origin GET without Origin.
	if w := e.do("GET", "/state", "", "", ""); w.Code != 200 || w.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Errorf("no origin: %d %v", w.Code, w.Header())
	}
	// Allowed extra origin.
	w := e.do("GET", "/state", "http://127.0.0.1:8000", "", "")
	if w.Code != 200 || w.Header().Get("Access-Control-Allow-Origin") != "http://127.0.0.1:8000" || w.Header().Get("Vary") != "Origin" {
		t.Errorf("allowed: %d %v", w.Code, w.Header())
	}
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("cache-control = %q", w.Header().Get("Cache-Control"))
	}
	// Unknown origins, also a look-alike and a different port.
	for _, o := range []string{"http://evil.example", "http://127.0.0.1:8001", "null", "http://127.0.0.1:8000.evil.example"} {
		w := e.do("GET", "/state", o, "", "")
		if w.Code != 403 || w.Header().Get("Access-Control-Allow-Origin") != "" {
			t.Errorf("origin %s: %d %v", o, w.Code, w.Header())
		}
	}
	// POST without Origin, and from an unknown origin.
	body := `{"id":"a","priority":1}`
	if w := e.do("POST", "/priority", "", "application/json", body); w.Code != 403 {
		t.Errorf("POST no origin = %d", w.Code)
	}
	if w := e.do("POST", "/priority", "http://evil.example", "application/json", body); w.Code != 403 || w.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Errorf("POST evil = %d", w.Code)
	}
	if got := e.prio.Get("a"); got != priority.Default {
		t.Errorf("a refused POST changed the priority to %d", got)
	}
	// Own origin on localhost.
	if w := e.do("POST", "/priority", "http://localhost:47232", "application/json", body); w.Code != 200 {
		t.Errorf("POST localhost origin = %d %s", w.Code, w.Body)
	}
}

func TestPreflight(t *testing.T) {
	e := newEnv(t, "")
	w := e.do("OPTIONS", "/priority", "http://127.0.0.1:8000", "", "")
	h := w.Header()
	if w.Code != 204 || h.Get("Access-Control-Allow-Origin") != "http://127.0.0.1:8000" ||
		h.Get("Access-Control-Allow-Methods") != "GET, POST, OPTIONS" ||
		h.Get("Access-Control-Allow-Headers") != "Content-Type" || h.Get("Access-Control-Max-Age") != "600" {
		t.Errorf("preflight = %d %v", w.Code, h)
	}
	w = e.do("OPTIONS", "/priority", "http://evil.example", "", "")
	if w.Code != 403 || w.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Errorf("evil preflight = %d %v", w.Code, w.Header())
	}
	if w := e.do("OPTIONS", "/go", "", "", ""); w.Code != 403 {
		t.Errorf("preflight without origin = %d", w.Code)
	}
}

func TestPostValidation(t *testing.T) {
	e := newEnv(t, "", sess("a", "/workspaces/x", session.Idle, 0))
	o := "http://127.0.0.1:47232"
	cases := []struct {
		name, ctype, body, path string
		want                    int
	}{
		{"text/plain", "text/plain", `{"id":"a","priority":1}`, "/priority", 415},
		{"no type", "", `{"id":"a","priority":1}`, "/priority", 415},
		{"json with charset", "application/json; charset=utf-8", `{"id":"a","priority":1}`, "/priority", 200},
		{"too big", "application/json", `{"id":"a","priority":1,"x":"` + strings.Repeat("y", MaxBody) + `"}`, "/priority", 413},
		{"malformed", "application/json", `{"id":`, "/priority", 400},
		{"priority 0", "application/json", `{"id":"a","priority":0}`, "/priority", 400},
		{"priority 10", "application/json", `{"id":"a","priority":10}`, "/priority", 400},
		{"priority missing", "application/json", `{"id":"a"}`, "/priority", 400},
		{"priority string", "application/json", `{"id":"a","priority":"1"}`, "/priority", 400},
		{"id missing", "application/json", `{"priority":1}`, "/priority", 400},
		{"unknown id", "application/json", `{"id":"zzz","priority":1}`, "/priority", 404},
		{"unknown id name", "application/json", `{"id":"zzz","name":"x"}`, "/name", 404},
		{"unknown id go", "application/json", `{"id":"zzz"}`, "/go", 404},
		{"unknown fields", "application/json", `{"id":"a","priority":2,"extra":true}`, "/priority", 200},
	}
	for _, c := range cases {
		w := e.do("POST", c.path, o, c.ctype, c.body)
		if w.Code != c.want {
			t.Errorf("%s: %d, want %d (%s)", c.name, w.Code, c.want, w.Body)
		}
	}
	if w := e.do("GET", "/priority", o, "", ""); w.Code != 405 {
		t.Errorf("GET /priority = %d", w.Code)
	}
}

func TestPriorityAndNameReturnState(t *testing.T) {
	e := newEnv(t, "", sess("a", "/workspaces/x", session.Idle, 0))
	var resp struct {
		OK    bool  `json:"ok"`
		State State `json:"state"`
	}
	w := e.post("/priority", `{"id":"a","priority":4}`)
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil || !resp.OK || resp.State.Groups[0].Sessions[0].Priority != 4 {
		t.Fatalf("priority: %s", w.Body)
	}
	if e.prio.Get("a") != 4 {
		t.Error("not stored")
	}
	w = e.post("/name", `{"id":"a","name":"  my\n task "}`)
	resp.State = State{}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil || !resp.OK || resp.State.Groups[0].Sessions[0].Name != "my task" {
		t.Fatalf("name: %s", w.Body)
	}
	if len(e.renamed) != 1 || e.renamed[0] != "c-a=my task" {
		t.Errorf("renamed = %v", e.renamed)
	}
	// Clearing removes the name; the window follows the default name (no
	// preset here: the repo's).
	e.post("/name", `{"id":"a","name":""}`)
	if e.names.Get("a") != "" || len(e.renamed) != 2 || e.renamed[1] != "c-a=x" {
		t.Errorf("clear: %q %v", e.names.Get("a"), e.renamed)
	}
}

func TestClearedNameFollowsPreset(t *testing.T) {
	e := newEnv(t, "shop ~/code/web-shop\nshop-2 ~/other/web-shop\n",
		sess("a", "/workspaces/web-shop", session.Idle, 0),
		sess("b", "/workspaces/web-shop", session.Idle, time.Minute))
	e.names.Set("a", "mine")
	e.post("/name", `{"id":"a","name":""}`)
	if len(e.renamed) != 1 || e.renamed[0] != "c-a=shop" {
		t.Errorf("renamed = %v", e.renamed)
	}
	// Claude's automatic names never show; the first preset in file order is
	// the default, for both sessions.
	for _, s := range e.state(t).Groups[0].Sessions {
		if s.Title != "shop" || s.Name != "" {
			t.Errorf("%s: title %q name %q", s.ID, s.Title, s.Name)
		}
	}
}

func TestAutomaticNamesNeverShow(t *testing.T) {
	auto := sess("a", "/workspaces/web-shop", session.Idle, 0)
	auto.Name = "web-shop-1d"
	own := sess("b", "/workspaces/web-shop", session.Idle, time.Minute)
	own.Name = "fix login"
	e := newEnv(t, "shop ~/code/web-shop\n", auto, own)
	got := map[string]string{}
	for _, s := range e.state(t).Groups[0].Sessions {
		got[s.ID] = s.Title
	}
	if got["a"] != "shop" || got["b"] != "fix login" {
		t.Errorf("titles = %v", got)
	}
}

func TestGo(t *testing.T) {
	e := newEnv(t, "", sess("a", "/workspaces/x", session.Idle, 0))
	w := e.post("/go", `{"id":"a"}`)
	if w.Code != 200 || strings.TrimSpace(w.Body.String()) != `{"ok":true}` || len(e.jumped) != 1 || e.jumped[0] != "c-a" {
		t.Errorf("go = %d %s %v", w.Code, w.Body, e.jumped)
	}
	e.jumpErr = errors.New("no tmux pane for this session")
	w = e.post("/go", `{"id":"a"}`)
	var r struct {
		OK     bool
		Reason string
	}
	json.Unmarshal(w.Body.Bytes(), &r)
	if w.Code != 200 || r.OK || r.Reason != "no tmux pane for this session" {
		t.Errorf("failed go = %d %s", w.Code, w.Body)
	}
	e.feedErr = errors.New("down")
	if w := e.post("/go", `{"id":"a"}`); w.Code != 503 {
		t.Errorf("go with feed down = %d", w.Code)
	}
}

func TestStatic(t *testing.T) {
	e := newEnv(t, "")
	for path, typ := range map[string]string{
		"/":                                 "text/html; charset=utf-8",
		"/index.html":                       "text/html; charset=utf-8",
		"/cockpit.js":                       "text/javascript; charset=utf-8",
		"/cockpit.css":                      "text/css; charset=utf-8",
		"/fonts/barlow-condensed-500.woff2": "font/woff2",
		"/fonts/barlow-condensed-700.woff2": "font/woff2",
	} {
		w := e.do("GET", path, "", "", "")
		if w.Code != 200 || w.Header().Get("Content-Type") != typ || w.Body.Len() == 0 {
			t.Errorf("%s = %d %q (%d bytes)", path, w.Code, w.Header().Get("Content-Type"), w.Body.Len())
		}
	}
	if w := e.do("GET", "/nope", "", "", ""); w.Code != 404 {
		t.Errorf("/nope = %d", w.Code)
	}
	if w := e.do("POST", "/", "", "", ""); w.Code != 405 {
		t.Errorf("POST / = %d", w.Code)
	}
	// Static GETs do not need an Origin and ignore a foreign one.
	if w := e.do("GET", "/", "http://evil.example", "", ""); w.Code != 200 || w.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Errorf("static with foreign origin = %d %v", w.Code, w.Header())
	}
	// A font is shared with an allowed origin (an embedding site), never with a foreign one.
	font := "/fonts/barlow-condensed-500.woff2"
	if w := e.do("GET", font, "http://evil.example", "", ""); w.Code != 200 || w.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Errorf("font with foreign origin = %d %v", w.Code, w.Header())
	}
	site := "http://127.0.0.1:8000" // the --origin of newEnv
	if w := e.do("GET", font, site, "", ""); w.Header().Get("Access-Control-Allow-Origin") != site {
		t.Errorf("font with allowed origin = %v", w.Header())
	}
}

func TestValidate(t *testing.T) {
	for _, a := range []string{"127.0.0.1:47232", "localhost:1", "[::1]:2", "127.0.0.2:3"} {
		if err := ValidateListen(a); err != nil {
			t.Errorf("listen %s: %v", a, err)
		}
	}
	for _, a := range []string{"0.0.0.0:1", ":47232", "192.168.1.5:1", "example.com:1", "127.0.0.1"} {
		if err := ValidateListen(a); err == nil {
			t.Errorf("listen %s accepted", a)
		}
	}
	for _, o := range []string{"http://127.0.0.1:8000", "https://docs.example", "http://localhost"} {
		if err := ValidateOrigin(o); err != nil {
			t.Errorf("origin %s: %v", o, err)
		}
	}
	for _, o := range []string{"http://127.0.0.1:8000/", "ftp://x", "http://Docs.example", "127.0.0.1:8000", "http://a b", "*"} {
		if err := ValidateOrigin(o); err == nil {
			t.Errorf("origin %s accepted", o)
		}
	}
}

// A preset without a name names its group by its label (folder base and
// options), never an empty name.
func TestGroupOfNamelessPreset(t *testing.T) {
	e := newEnv(t, "~/Projects/infra --yolo\n",
		sess("x1", "/workspaces/infra", session.Busy, time.Minute),
	)
	st := e.state(t)
	if len(st.Groups) != 1 || st.Groups[0].Name != "infra --yolo" || st.Groups[0].Auto {
		t.Fatalf("groups = %+v", st.Groups)
	}
}

// do2 is do with a Host.
func (e *env) do2(method, path, host, origin, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Host = host
	if origin != "" {
		r.Header.Set("Origin", origin)
	}
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	e.srv.ServeHTTP(w, r)
	return w
}

func TestCold(t *testing.T) {
	mk := func(id, status, model string, context, write1h int64) session.Session {
		s := sess(id, "/workspaces/infra", status, 50*time.Minute)
		s.Stats = &transcript.Stats{Model: model, Context: context, Usage: map[string]transcript.Usage{model: {CacheWrite1h: write1h}}}
		return s
	}
	const opus = "claude-opus-5-6"
	e := newEnv(t, "",
		mk("big", session.Idle, opus, 355_000, 1),
		mk("asks", session.Waiting, opus, 100_000, 1),
		mk("short", session.Idle, opus, 355_000, 0),
		mk("unpriced", session.Idle, "mystery", 355_000, 1),
		mk("small", session.Idle, opus, 99_999, 1),
		mk("busy", session.Busy, opus, 355_000, 1),
		mk("background", session.Background, opus, 355_000, 1),
		sess("nostats", "/workspaces/infra", session.Idle, time.Hour),
	)
	got := map[string]*ColdView{}
	for _, s := range e.state(t).Groups[0].Sessions {
		got[s.ID] = s.Cold
	}
	for _, id := range []string{"small", "busy", "background", "nostats"} {
		if got[id] != nil {
			t.Errorf("%s: %+v, want none", id, got[id])
		}
	}
	at := t0.Add(10 * time.Minute)
	if c := got["big"]; c == nil || !c.At.Equal(at) || c.Cost == nil || *c.Cost < 2.83 || *c.Cost > 2.85 {
		t.Errorf("big = %+v", c)
	}
	if c := got["asks"]; c == nil || !c.At.Equal(at) {
		t.Errorf("asks = %+v", c)
	}
	if c := got["short"]; c == nil || !c.At.Equal(t0.Add(-45*time.Minute)) {
		t.Errorf("short = %+v", c)
	}
	if c := got["unpriced"]; c == nil || c.Cost != nil {
		t.Errorf("unpriced = %+v", c)
	}
}

// The clock of the mark starts at the last answer, not at the last state
// change; a session that waits on a question has that answer not written yet.
func TestColdCountsFromTheLastAnswer(t *testing.T) {
	const opus = "claude-opus-5-6"
	mk := func(id, status string) session.Session {
		s := sess(id, "/workspaces/infra", status, time.Minute)
		s.Stats = &transcript.Stats{Model: opus, Context: 355_000, LastAnswer: t0.Add(-3 * time.Hour),
			Usage: map[string]transcript.Usage{opus: {CacheWrite1h: 1}}}
		return s
	}
	e := newEnv(t, "", mk("resumed", session.Idle), mk("asks", session.Waiting))
	got := map[string]*ColdView{}
	for _, s := range e.state(t).Groups[0].Sessions {
		got[s.ID] = s.Cold
	}
	if c := got["resumed"]; c == nil || !c.At.Equal(t0.Add(-2*time.Hour)) {
		t.Errorf("resumed without a prompt = %+v", c)
	}
	if c := got["asks"]; c == nil || !c.At.Equal(t0.Add(59*time.Minute)) {
		t.Errorf("asks = %+v", c)
	}
}

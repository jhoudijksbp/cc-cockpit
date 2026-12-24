package web

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"cc-cockpit/internal/session"
)

const ctxUnit = "---\nname: Shop checkout\nstatus: active\nrepos: [shop-web]\nsessions: [aaaa]\ntask_sessions: {aaaa: Fix the cart}\n" +
	"links:\n- {url: 'https://example.com/board', label: board, kind: link}\n---\n" +
	"# Shop checkout\n\nAnswer in Dutch.\n\n## Open tasks\n- [ ] (Jan) Fix the cart (due 2026-12-15)\n- [ ] Write notes\n\n## References\n\n- Slack #shop\n"

// ctxPage is the page a session gets of ctxUnit: its body, with the frontmatter link moved to References.
const ctxPage = "# Shop checkout\n\nAnswer in Dutch.\n\n## Open tasks\n- [ ] (Jan) Fix the cart (due 2026-12-15)\n- [ ] Write notes\n\n## References\n\n- Slack #shop\n- [board](https://example.com/board)\n"

func (u *unitEnvT) context(t *testing.T, id, cwd string) map[string]any {
	t.Helper()
	q := url.Values{"id": {id}}
	if cwd != "" {
		q.Set("cwd", cwd)
	}
	code, m := u.session("GET", "/session/context?"+q.Encode(), "host.docker.internal:47232", "", "")
	if code != 200 {
		t.Fatalf("GET /session/context = %d %v", code, m)
	}
	return m
}

func (u *unitEnvT) write(t *testing.T, rel, text string) {
	t.Helper()
	p := filepath.Join(u.dir, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(rel, "/") {
		u.srv.MigrateUnits() // a unit file with sessions and task_sessions: the server moves them into its state
	}
}

func asJSON(v any) string { b, _ := json.Marshal(v); return string(b) }

func TestSessionContextOfALiveSessionWithItsTask(t *testing.T) {
	u := unitEnv(t, sess("aaaa", "/workspaces/shop-web", session.Busy, 0))
	u.write(t, "shop.md", ctxUnit)
	m := u.context(t, "aaaa", "")
	want := `{"bytes":` + fmt.Sprint(len(ctxPage)) + `,"links":[{"kind":"link","label":"board","url":"https://example.com/board"}],"note":null,"ok":true,` +
		`"page":` + asJSON(ctxPage) + `,"slug":"shop","task":{"due":"2026-12-15","owner":"Jan","text":"Fix the cart","waiting":""},"unit":"Shop checkout"}`
	if got := asJSON(m); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	// Another session of the unit, not started for a task, gets the unit without a task.
	u.snap.Sessions = append(u.snap.Sessions, sess("bbbb", "/workspaces/shop-web", session.Busy, 0))
	if m := u.context(t, "bbbb", ""); m["unit"] != "Shop checkout" || m["task"] != nil {
		t.Fatalf("%v", m)
	}
}

// The page comes whole: no sections, no size cap.
func TestSessionContextHandsOverThePageWhole(t *testing.T) {
	u := unitEnv(t, sess("aaaa", "/workspaces/shop-web", session.Busy, 0))
	big := "# Shop checkout\n\n" + strings.Repeat("é", 100<<10) + "\n\n## Instructions\n\nin a code block:\n\n```md\n## References\n```\n"
	u.write(t, "shop.md", "---\nname: Shop checkout\nstatus: active\nrepos: [shop-web]\n---\n"+big)
	m := u.context(t, "aaaa", "")
	if m["page"] != big || m["bytes"] != float64(len(big)) {
		t.Fatalf("page %d bytes, bytes %v, want %d", len(m["page"].(string)), m["bytes"], len(big))
	}
	if m["links"] == nil || len(m["links"].([]any)) != 0 {
		t.Errorf("links without any must be []: %v", m["links"])
	}
	for _, k := range []string{"instructions", "references", "document"} {
		if _, has := m[k]; has {
			t.Errorf("%s is gone from the answer", k)
		}
	}
}

// A archived unit's page is a source, not instructions.
func TestSessionContextOfAnArchivedUnit(t *testing.T) {
	u := unitEnv(t, sess("aaaa", "/workspaces/shop-web", session.Busy, 0))
	u.write(t, "shop.md", strings.Replace(ctxUnit, "status: active", "status: archived", 1))
	m := u.context(t, "aaaa", "")
	if m["ok"] != true || m["unit"] != nil || m["note"] != "the context unit Shop checkout is archived" || m["page"] != nil {
		t.Fatalf("%v", m)
	}
	w := u.do2("GET", "/session/context?format=text&id=aaaa", "host.docker.internal:47232", "", "")
	if w.Body.String() != "" {
		t.Errorf("text for a archived unit: %q", w.Body.String())
	}
}

func TestSessionContextBeforeTheFeedListsTheSession(t *testing.T) {
	u := unitEnv(t, sess("old", "/workspaces/x", session.Idle, 0))
	task := `"task":{"line":1,"raw":"(Jan) Fix the cart (due 2026-12-15)"}`
	if m := u.body(t, u.post("/sessions/new", newBody(`,"unit":"shop",`+task))); m["ok"] != true {
		t.Fatalf("%v", m)
	}
	// The pending start kept the repo of its first folder (~/Projects/billing-api).
	u.srv.mu.Lock()
	if len(u.srv.pending) != 1 || u.srv.pending[0].repo != "billing-api" {
		t.Fatalf("pending %+v", u.srv.pending)
	}
	u.srv.mu.Unlock()
	m := u.context(t, "fresh", "/workspaces/billing-api")
	if m["unit"] != "Shop checkout" || m["task"] == nil || m["task"].(map[string]any)["text"] != "Fix the cart" {
		t.Fatalf("%v", m)
	}
	// Another repo: not this start. billing-api is in no unit, so the note says so.
	if m := u.context(t, "other", "/workspaces/other"); m["unit"] != nil || !strings.Contains(m["note"].(string), "the repo other is in no context unit") {
		t.Fatalf("%v", m)
	}
	// The start is fresh's now: fresh keeps getting it, another session in the same repo does not.
	if m := u.context(t, "fresh", "/workspaces/billing-api"); m["unit"] != "Shop checkout" || m["task"] == nil {
		t.Fatalf("again: %v", m)
	}
	if m := u.context(t, "stranger", "/workspaces/billing-api"); m["unit"] != nil {
		t.Fatalf("stranger got the start: %v", m)
	}
	// A second start for the same repo goes to the next session that asks, and only to it.
	if m := u.body(t, u.post("/sessions/new", newBody(`,"unit":"shop"`))); m["ok"] != true {
		t.Fatalf("%v", m)
	}
	if m := u.context(t, "second", "/workspaces/billing-api"); m["unit"] != "Shop checkout" || m["task"] != nil {
		t.Fatalf("second start: %v", m)
	}
	if m := u.context(t, "third", "/workspaces/billing-api"); m["unit"] != nil {
		t.Fatalf("third: %v", m)
	}
	if m := u.context(t, "fresh", "/workspaces/shop-web/.claude/worktrees/x"); m["unit"] != "Shop checkout" || m["task"] != nil {
		t.Fatalf("by repo: %v", m)
	}
}

func TestSessionContextOutsideAUnit(t *testing.T) {
	u := unitEnv(t, sess("tools-id", "/workspaces/tools", session.Busy, 0), sess("both-id", "/workspaces/shop-web", session.Busy, 0))
	u.write(t, "other.md", "---\nname: Other shop\nstatus: active\nrepos: [shop-web]\n---\n")
	for _, c := range []struct{ id, cwd, note string }{
		{"tools-id", "", "the repo tools is in no context unit: assign it to one on the cockpit page"},
		{"both-id", "", "the repo shop-web is in more than one context unit (Other shop, Shop checkout)"},
		{"nobody", "", "its folder is not a repo"},
		{"nobody", "relative/path", "its folder is not a repo"},
	} {
		m := u.context(t, c.id, c.cwd)
		if m["ok"] != true || m["unit"] != nil || !strings.Contains(m["note"].(string), c.note) {
			t.Errorf("%s %q: %v", c.id, c.cwd, m)
		}
	}
	if m := u.context(t, "", ""); m["ok"] != false {
		t.Errorf("no id: %v", m)
	}
}

func TestSessionContextRules(t *testing.T) {
	u := unitEnv(t, sess("aaaa", "/workspaces/shop-web", session.Busy, 0))
	if code, _ := u.session("GET", "/session/context?id=aaaa", host, "http://127.0.0.1:47232", ""); code != 403 {
		t.Errorf("with an Origin: %d", code)
	}
	if code, _ := u.session("GET", "/session/context?id=aaaa", "evil.example:47232", "", ""); code != 403 {
		t.Errorf("foreign host: %d", code)
	}
	// The feed being down does not stop a session from getting its unit by repo.
	u.feedErr = errorString("down")
	if m := u.context(t, "aaaa", "/workspaces/shop-web"); m["unit"] != "Shop checkout" {
		t.Errorf("feed down: %v", m)
	}
	u.feedErr = nil
	u.srv.cfg.UnitsDir = ""
	if code, _ := u.session("GET", "/session/context?id=aaaa", host, "", ""); code != 404 {
		t.Errorf("without units: %d", code)
	}
}

type errorString string

func (e errorString) Error() string { return string(e) }

const editBody = `{"id":"aaaa","edits":[{"old":"Answer in Dutch.","new":"Answer in English."}]}`

func TestSessionPageEditRules(t *testing.T) {
	u := unitEnv(t, sess("aaaa", "/workspaces/shop-web", session.Busy, 0))
	u.write(t, "shop.md", ctxUnit)
	const dockerHost = "host.docker.internal:47232"
	if code, _ := u.session("POST", "/session/page/edit", host, "http://127.0.0.1:47232", editBody); code != 403 {
		t.Errorf("with an Origin: %d", code)
	}
	if code, _ := u.session("POST", "/session/page/edit", "evil.example:47232", "", editBody); code != 403 {
		t.Errorf("foreign host: %d", code)
	}
	if code, _ := u.session("POST", "/session/page/edit", "host.docker.internal:9999", "", editBody); code != 403 {
		t.Errorf("another port: %d", code)
	}
	if code, _ := u.session("GET", "/session/page/edit", dockerHost, "", ""); code != 405 {
		t.Errorf("GET: %d", code)
	}
	if code, _ := u.session("POST", "/session/page/edit", dockerHost, "", `[]`); code != 400 && code != 200 {
		t.Errorf("not an object: %d", code)
	}
	if code, _ := u.session("POST", "/session/page/edit", dockerHost, "", `{"id":"aaaa","edits":[`+strings.Repeat(`{"old":"","new":"x"},`, 40000)+`{}]}`); code != 413 {
		t.Errorf("a body over the limit: %d", code)
	}
	if !strings.Contains(u.unitFile(t, "shop"), "Answer in Dutch.") {
		t.Fatal("a refused request changed the file")
	}
	u.srv.cfg.UnitsDir = ""
	if code, _ := u.session("POST", "/session/page/edit", host, "", editBody); code != 404 {
		t.Errorf("without units: %d", code)
	}
}

func TestSessionPageEdit(t *testing.T) {
	u := unitEnv(t, sess("aaaa", "/workspaces/shop-web", session.Busy, 0), sess("tools-id", "/workspaces/tools", session.Busy, 0))
	u.write(t, "shop.md", ctxUnit)
	front := u.unitFile(t, "shop")
	front = front[:strings.Index(front, "# Shop checkout")]
	post := func(body string) map[string]any {
		_, m := u.session("POST", "/session/page/edit", "host.docker.internal:47232", "", body)
		return m
	}
	m := post(editBody)
	wantPage := strings.Replace(ctxPage, "Answer in Dutch.", "Answer in English.", 1)
	if m["ok"] != true || m["page"] != wantPage || m["bytes"] != float64(len(wantPage)) {
		t.Fatalf("%v", m)
	}
	if got := u.unitFile(t, "shop"); got != front+wantPage {
		t.Fatalf("file:\n%s", got)
	}
	// The next /session/context gives the new page.
	if c := u.context(t, "aaaa", ""); c["page"] != wantPage {
		t.Errorf("context: %v", c["page"])
	}
	// A refusal names the edit and writes nothing.
	for _, c := range []struct{ body, want string }{
		{`{"id":"aaaa","edits":[{"old":"Answer in English.","new":"x"},{"old":"nope","new":"y"}]}`, "edit 2:"},
		{`{"id":"aaaa","edits":[{"old":"- [ ] Write notes","new":""}]}`, "tasks are changed with /session/tasks"},
		{`{"id":"aaaa","edits":[]}`, "1 to 20 edits"},
		{`{"id":"zzzz","edits":[{"old":"","new":"x"}]}`, "feed does not list"},
		{`{"id":"tools-id","edits":[{"old":"","new":"x"}]}`, "not in a context unit yet"},
		{`{"edits":[{"old":"","new":"x"}]}`, "'id' is missing"},
	} {
		if r := post(c.body); r["ok"] != false || !strings.Contains(r["reason"].(string), c.want) || r["page"] != nil {
			t.Errorf("%.60s: %v", c.body, r)
		}
	}
	if got := u.unitFile(t, "shop"); got != front+wantPage {
		t.Fatalf("a refusal changed the file:\n%s", got)
	}
	// The feed being down: no write for a session nobody can vouch for.
	u.feedErr = errorString("down")
	if r := post(editBody); r["ok"] != false || !strings.Contains(r["reason"].(string), "feed is unreachable") {
		t.Errorf("feed down: %v", r)
	}
}

func TestSessionContextAsText(t *testing.T) {
	u := unitEnv(t, sess("aaaa", "/workspaces/shop-web", session.Busy, 0), sess("tools-id", "/workspaces/tools", session.Busy, 0))
	u.write(t, "shop.md", strings.Replace(ctxUnit, "links:\n", "links:\n- {url: /Users/me/shop, label: repo, kind: path}\n", 1))
	text := func(id string) string {
		w := u.do2("GET", "/session/context?format=text&id="+id, "host.docker.internal:47232", "", "")
		if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/plain") {
			t.Fatalf("%d %s", w.Code, w.Header().Get("Content-Type"))
		}
		return w.Body.String()
	}
	got := text("aaaa")
	want := "# Context unit: Shop checkout\n\nThe task of this session: Fix the cart\n(owner: Jan, due: 2026-12-15)\n\n" +
		strings.Replace(ctxPage, "- [board]", "- [repo](/Users/me/shop)\n- [board]", 1) // the links are on the page, not listed again
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	if strings.Contains(got, "/session/docs/append") {
		t.Errorf("the old append instruction is still in the text:\n%s", got)
	}
	if got := text("tools-id"); got != "" { // outside a unit: nothing, also not a note
		t.Errorf("no unit: %q", got)
	}
	if got := text(""); got != "" {
		t.Errorf("refusal: %q", got)
	}
}

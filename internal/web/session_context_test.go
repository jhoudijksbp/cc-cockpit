package web

import (
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"cc-cockpit/internal/session"
)

const ctxUnit = "---\nname: Shop checkout\nstatus: active\nrepos: [shop-web]\nsessions: [aaaa]\ntask_sessions: {aaaa: Fix the cart}\n" +
	"links:\n- {url: 'https://example.com/board', label: board, kind: link}\n---\n" +
	"## Instructions\n\nAnswer in Dutch.\n\n## Open tasks\n- [ ] (Jan) Fix the cart (due 2026-12-15) [doc](shop/fix-the-cart.md)\n- [ ] Write notes\n\n## References\n\n- Slack #shop\n"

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
	u.write(t, "shop/fix-the-cart.md", "# Fix the cart\n\nTotals are off by one cent.\n")
	m := u.context(t, "aaaa", "")
	want := `{"instructions":"Answer in Dutch.","note":null,"ok":true,"references":{"links":[{"kind":"link","label":"board","url":"https://example.com/board"}],"text":"- Slack #shop"},` +
		`"slug":"shop","task":{"doc":"shop/fix-the-cart.md","document":"# Fix the cart\n\nTotals are off by one cent.\n","due":"2026-12-15","owner":"Jan","text":"Fix the cart","waiting":""},"unit":"Shop checkout"}`
	if got := asJSON(m); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	// Another session of the unit, not started for a task, gets the unit without a task.
	u.snap.Sessions = append(u.snap.Sessions, sess("bbbb", "/workspaces/shop-web", session.Busy, 0))
	if m := u.context(t, "bbbb", ""); m["unit"] != "Shop checkout" || m["task"] != nil {
		t.Fatalf("%v", m)
	}
}

func TestSessionContextIsCut(t *testing.T) {
	u := unitEnv(t, sess("aaaa", "/workspaces/shop-web", session.Busy, 0))
	u.write(t, "shop.md", strings.Replace(ctxUnit, "Answer in Dutch.", strings.Repeat("é", MaxInstructions), 1))
	u.write(t, "shop/fix-the-cart.md", strings.Repeat("x", 40<<10))
	m := u.context(t, "aaaa", "")
	ins := m["instructions"].(string)
	if len(ins) > MaxInstructions+200 || !strings.HasSuffix(ins, "[Cut at 8 KB: the full text is in "+filepath.Join(u.dir, "shop.md")+"]") || !strings.HasPrefix(ins, "éé") {
		t.Errorf("instructions: %d bytes, ends %q", len(ins), ins[len(ins)-80:])
	}
	doc := m["task"].(map[string]any)["document"].(string)
	if !strings.HasPrefix(doc, strings.Repeat("x", MaxTaskDocument)+"\n\n[Cut at 16 KB: the full text is in "+filepath.Join(u.dir, "shop/fix-the-cart.md")) {
		t.Errorf("document: %d bytes", len(doc))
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

func TestSessionDocumentsStayInTheirUnit(t *testing.T) {
	u := unitEnv(t, sess("aaaa", "/workspaces/shop-web", session.Busy, 0))
	u.write(t, "shop.md", strings.Replace(ctxUnit, "[doc](shop/fix-the-cart.md)", "[doc](other/secret.md)", 1))
	u.write(t, "other/secret.md", "not yours\n")
	m := u.context(t, "aaaa", "")
	if tv := m["task"].(map[string]any); tv["doc"] != nil || tv["document"] != nil {
		t.Errorf("read another unit's document: %v", tv)
	}
	_, r := u.session("POST", "/session/docs/append", "host.docker.internal:47232", "", `{"id":"aaaa","text":"x"}`)
	if r["ok"] != false || !strings.Contains(r["reason"].(string), "another unit's folder") {
		t.Errorf("append: %v", r)
	}
	if b, _ := os.ReadFile(filepath.Join(u.dir, "other", "secret.md")); string(b) != "not yours\n" {
		t.Errorf("other unit's document changed: %q", b)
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
	if code, _ := u.session("POST", "/session/docs/append", host, "http://127.0.0.1:47232", `{"id":"aaaa","text":"x"}`); code != 403 {
		t.Errorf("append with an Origin: %d", code)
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

func TestSessionDocAppend(t *testing.T) {
	u := unitEnv(t, sess("aaaa", "/workspaces/shop-web", session.Busy, 0), sess("bbbb", "/workspaces/shop-web", session.Busy, 0))
	u.write(t, "shop.md", strings.Replace(ctxUnit, " [doc](shop/fix-the-cart.md)", "", 1))
	post := func(body string) map[string]any {
		_, m := u.session("POST", "/session/docs/append", "host.docker.internal:47232", "", body)
		return m
	}
	if m := post(`{"id":"aaaa","text":"Totals are off by one cent."}`); m["ok"] != true {
		t.Fatalf("%v", m)
	}
	if !strings.Contains(u.unitFile(t, "shop"), "- [ ] (Jan) Fix the cart (due 2026-12-15) [doc](shop/fix-the-cart.md)\n") {
		t.Fatalf("task line:\n%s", u.unitFile(t, "shop"))
	}
	if m := post(`{"id":"aaaa","text":"Fixed in the rounding.\n"}`); m["ok"] != true {
		t.Fatalf("%v", m)
	}
	b, _ := os.ReadFile(filepath.Join(u.dir, "shop", "fix-the-cart.md"))
	want := "# Fix the cart\n\nContext unit: Shop checkout\n\n## Notes\n\nTotals are off by one cent.\n\nFixed in the rounding.\n"
	if string(b) != want {
		t.Fatalf("doc %q\nwant %q", b, want)
	}
	if m := u.context(t, "aaaa", ""); !strings.HasSuffix(m["task"].(map[string]any)["document"].(string), "Fixed in the rounding.\n") {
		t.Errorf("context: %v", m)
	}
	for _, c := range []struct{ body, want string }{
		{`{"id":"bbbb","text":"x"}`, "not started for a task"},
		{`{"id":"aaaa","text":"  "}`, "'text' must be"},
		{`{"id":"aaaa","text":"` + strings.Repeat("x", 16<<10+1) + `"}`, "'text' must be"},
		{`{"id":"zzzz","text":"x"}`, "feed does not list"},
	} {
		if m := post(c.body); m["ok"] != false || !strings.Contains(m["reason"].(string), c.want) {
			t.Errorf("%.40s: %v", c.body, m)
		}
	}
	// A document that went missing is not created behind the link's back.
	if err := os.Remove(filepath.Join(u.dir, "shop", "fix-the-cart.md")); err != nil {
		t.Fatal(err)
	}
	if m := post(`{"id":"aaaa","text":"x"}`); m["ok"] != false || !strings.Contains(m["reason"].(string), "document is missing") {
		t.Errorf("missing: %v", m)
	}
}

func TestSessionContextAsText(t *testing.T) {
	u := unitEnv(t, sess("aaaa", "/workspaces/shop-web", session.Busy, 0), sess("tools-id", "/workspaces/tools", session.Busy, 0))
	u.write(t, "shop.md", strings.Replace(ctxUnit, "links:\n", "links:\n- {url: /Users/me/shop, label: repo, kind: path}\n", 1))
	u.write(t, "shop/fix-the-cart.md", "# Fix the cart\n\nTotals are off.\n")
	text := func(id string) string {
		w := u.do2("GET", "/session/context?format=text&id="+id, "host.docker.internal:47232", "", "")
		if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/plain") {
			t.Fatalf("%d %s", w.Code, w.Header().Get("Content-Type"))
		}
		return w.Body.String()
	}
	got := text("aaaa")
	for _, want := range []string{
		"# Context unit: Shop checkout\n",
		"\n## Instructions\n\nAnswer in Dutch.\n",
		"\n## References\n\n- repo: /Users/me/shop (a folder or file on the user's Mac",
		"- board: https://example.com/board\n\n- Slack #shop\n",
		"\n## The task of this session\n\nFix the cart\n(owner: Jan, due: 2026-12-15)\n",
		"\n### Task document (shop/fix-the-cart.md)\n\n# Fix the cart\n\nTotals are off.\n",
		`POST http://host.docker.internal:47232/session/docs/append with JSON {"id": "aaaa", "text": "..."}`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if got := text("tools-id"); got != "" { // outside a unit: nothing, also not a note
		t.Errorf("no unit: %q", got)
	}
	if got := text(""); got != "" {
		t.Errorf("refusal: %q", got)
	}
}

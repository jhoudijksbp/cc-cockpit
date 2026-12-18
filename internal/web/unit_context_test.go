package web

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeUnit(t *testing.T, dir, slug, text string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, slug+".md"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func groupOf(t *testing.T, st State, key string) UnitGroup {
	t.Helper()
	for _, g := range st.Units.Groups {
		if g.Key == key {
			return g
		}
	}
	t.Fatalf("no group %s in %+v", key, st.Units.Groups)
	return UnitGroup{}
}

// A task line that ends in a link is just text; /state has no document or instructions for it.
func TestStateHasNoTaskDocumentsOrInstructions(t *testing.T) {
	e, dir := unitsEnv(t)
	writeUnit(t, dir, "shop", "---\nname: Shop\nrepos: [a]\n---\n\n## Instructions\n\nAnswer in Dutch.\n\n## Open tasks\n\n"+
		"- [ ] Fix it [doc](shop/fix-it.md)\n- [ ] Plain\n")
	g := groupOf(t, e.state(t), "shop")
	if len(g.Tasks) != 2 || g.Tasks[0].Text != "Fix it [doc](shop/fix-it.md)" || g.Tasks[1].Text != "Plain" {
		t.Fatalf("tasks: %+v", g.Tasks)
	}
	body := e.do("GET", "/state", "", "", "").Body.String()
	if strings.Contains(body, `"doc"`) || strings.Contains(body, `"instructions"`) {
		t.Fatalf("json: %s", body)
	}
	if code, out := e.unitsPost("/units/tasks/doc", map[string]any{"key": "shop", "line": 0, "raw": "x"}); code != 404 {
		t.Errorf("the route is gone: %d %s", code, out["reason"])
	}
}

func TestOpenPathLink(t *testing.T) {
	e, dir := unitsEnv(t)
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	outside, _ := filepath.EvalSymlinks(t.TempDir())
	for _, d := range []string{"git/shop", "Apps/Tool.app"} {
		if err := os.MkdirAll(filepath.Join(home, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(home, "notes.md"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(home, "out")); err != nil {
		t.Fatal(err)
	}
	f := &macFake{rules: [][2]string{{"open", ""}}, errs: map[string]error{}}
	e.srv.cfg.Runner, e.srv.cfg.Home = f, home
	links := ""
	for _, p := range []string{home + "/git/shop", home + "/Apps/Tool.app", home + "/notes.md", home + "/gone", home + "/out", outside} {
		links += "- {url: '" + p + "', label: x, kind: path}\n"
	}
	writeUnit(t, dir, "shop", "---\nname: Shop\nrepos: [a]\nlinks:\n"+links+"- {url: 'https://x.org/a', label: web, kind: link}\n---\n")
	open := func(url string) (int, string) {
		code, out := e.unitsPost("/units/links/open", map[string]any{"key": "shop", "url": url})
		if string(out["ok"]) == "true" {
			return code, ""
		}
		return code, string(out["reason"])
	}
	for _, c := range []struct{ url, reason, ran string }{
		{home + "/git/shop", "", "open " + home + "/git/shop"},
		{home + "/Apps/Tool.app", "", "open -R " + home + "/Apps/Tool.app"},
		{home + "/notes.md", "", "open -R " + home + "/notes.md"},
		{home + "/gone", `"that folder or file does not exist"`, ""},
		{home + "/out", `"only a folder or file inside your home folder can be opened"`, ""},
		{outside, `"only a folder or file inside your home folder can be opened"`, ""},
		{home + "/other", `"no such folder or file on this unit"`, ""},
		{"https://x.org/a", `"no such folder or file on this unit"`, ""},
	} {
		f.ran = nil
		code, reason := open(c.url)
		if code != 200 || reason != c.reason {
			t.Errorf("%s: %d %s", c.url, code, reason)
		}
		if got := strings.Join(f.ran, ";"); got != c.ran {
			t.Errorf("%s: ran %q, want %q", c.url, got, c.ran)
		}
	}
	if code, out := e.unitsPost("/units/links/open", map[string]any{"key": "nope", "url": home + "/git/shop"}); string(out["reason"]) != `"no such folder or file on this unit"` {
		t.Errorf("other unit: %d %s", code, out["reason"])
	}
	e.srv.cfg.UnitsDir = ""
	if w := e.post("/units/links/open", `{"key":"shop","url":"/x"}`); w.Code != 404 {
		t.Errorf("without units: %d", w.Code)
	}
}

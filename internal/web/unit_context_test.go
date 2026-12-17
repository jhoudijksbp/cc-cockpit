package web

import (
	"encoding/json"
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

func TestStateCarriesInstructionsAndTaskDocuments(t *testing.T) {
	e, dir := unitsEnv(t)
	writeUnit(t, dir, "shop", "---\nname: Shop\nrepos: [a]\n---\n\n## Instructions\n\nAnswer in Dutch.\n\n## Open tasks\n\n"+
		"- [ ] Fix it [doc](shop/fix-it.md)\n- [ ] Plain\n")
	g := groupOf(t, e.state(t), "shop")
	if g.Instructions != "Answer in Dutch." {
		t.Fatalf("instructions: %q", g.Instructions)
	}
	if len(g.Tasks) != 2 || g.Tasks[0].Doc == nil || *g.Tasks[0].Doc != "shop/fix-it.md" || g.Tasks[0].Text != "Fix it" || g.Tasks[1].Doc != nil {
		t.Fatalf("tasks: %+v", g.Tasks)
	}
	// JSON: null for a task without a document, "" for a unit without instructions
	w := e.do("GET", "/state", "", "", "")
	if !strings.Contains(w.Body.String(), `"doc":null`) || !strings.Contains(w.Body.String(), `"instructions":""`) {
		t.Fatalf("json: %s", w.Body.String())
	}
}

func TestTaskDocRoute(t *testing.T) {
	e, dir := unitsEnv(t)
	writeUnit(t, dir, "shop", "---\nname: Shop\nrepos: [a]\n---\n\n- [ ] Fix it\n")
	g := groupOf(t, e.state(t), "shop")
	body := map[string]any{"key": "shop", "line": g.Tasks[0].Line, "raw": g.Tasks[0].Raw}
	code, out := e.unitsPost("/units/tasks/doc", body)
	if code != 200 || string(out["ok"]) != "true" {
		t.Fatalf("%d %s", code, out["reason"])
	}
	var st State
	if err := json.Unmarshal(out["state"], &st); err != nil {
		t.Fatal(err)
	}
	if d := groupOf(t, st, "shop").Tasks[0].Doc; d == nil || *d != "shop/fix-it.md" {
		t.Fatalf("doc: %v", d)
	}
	if _, err := os.Stat(filepath.Join(dir, "shop", "fix-it.md")); err != nil {
		t.Fatal(err)
	}
	body["raw"] = "Fix it [doc](shop/fix-it.md)"
	if code, out = e.unitsPost("/units/tasks/doc", body); code != 200 || string(out["reason"]) != `"this task already has a document"` {
		t.Fatalf("again: %d %s", code, out["reason"])
	}
}

func TestDocTemplateFromConfig(t *testing.T) {
	e, dir := unitsEnv(t)
	tpl := filepath.Join(t.TempDir(), "doc.md")
	if err := os.WriteFile(tpl, []byte("# {{ task }} in {{ name }}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	e.srv.cfg.DocTemplate = tpl
	writeUnit(t, dir, "shop", "---\nname: Shop\nrepos: [a]\n---\n\n- [ ] Fix it\n")
	g := groupOf(t, e.state(t), "shop")
	if code, out := e.unitsPost("/units/tasks/doc", map[string]any{"key": "shop", "line": g.Tasks[0].Line, "raw": g.Tasks[0].Raw}); code != 200 || string(out["ok"]) != "true" {
		t.Fatalf("%d %s", code, out["reason"])
	}
	b, _ := os.ReadFile(filepath.Join(dir, "shop", "fix-it.md"))
	if string(b) != "# Fix it in Shop\n" {
		t.Fatalf("doc: %q", b)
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

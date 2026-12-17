package units

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSection(t *testing.T) {
	body := "# X\n\nIntro\n\n## Instructions\n\nAnswer in Dutch.\n\n### Detail\nKeep it short.\n\n" +
		"```md\n## Not a heading\n```\n\n## Open tasks\n\n- [ ] a\n\n## References\n\n- Slack #x\n"
	eq(t, "instructions", Section(body, "Instructions"), "Answer in Dutch.\n\n### Detail\nKeep it short.\n\n```md\n## Not a heading\n```")
	eq(t, "references (last section)", Section(body, "references"), "- Slack #x")
	eq(t, "missing", Section(body, "Nope"), "")
	eq(t, "level 3 is not a section", Section(body, "Detail"), "")
	eq(t, "h1 ends a section", Section("## Instructions\nA\n# Next\nB\n", "Instructions"), "A")
	eq(t, "CRLF", Section("## Instructions\r\nA\r\n## B\r\n", "Instructions"), "A")
}

func TestParseReadsInstructionsAndReferences(t *testing.T) {
	u, err := Parse("x", "---\nname: X\n---\n\n## Instructions\n\nAnswer in Dutch.\n\n## Open tasks\n\n- [ ] a\n")
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "instructions", u.Instructions, "Answer in Dutch.")
	eq(t, "references", u.References, "")
	eq(t, "tasks", len(u.Tasks), 1)
}

func TestParseTaskDocument(t *testing.T) {
	cases := []struct {
		in   string
		want Task
	}{
		{"Fix it [doc](shop/fix-it.md)", Task{Text: "Fix it", Doc: "shop/fix-it.md"}},
		{"(Jan) Fix it (waiting on Sam) (due 2026-12-20) [doc](shop/fix-it.md) ", Task{Text: "Fix it", Owner: "Jan", Waiting: "Sam", Due: "2026-12-20", Doc: "shop/fix-it.md"}},
		{"See [doc](shop/fix-it.md) first", Task{Text: "See [doc](shop/fix-it.md) first"}},
		{"Fix it [doc](../etc/passwd.md)", Task{Text: "Fix it [doc](../etc/passwd.md)"}},
		{"Fix it [doc](shop/sub/x.md)", Task{Text: "Fix it [doc](shop/sub/x.md)"}},
		{"Fix it [doc](https://example.com/x.md)", Task{Text: "Fix it [doc](https://example.com/x.md)"}},
	}
	for _, c := range cases {
		got := ParseTask(c.in, 0)
		got.Raw, got.Line = "", 0
		if got != c.want {
			t.Errorf("%q: got %+v, want %+v", c.in, got, c.want)
		}
	}
	eq(t, "withDoc replaces", withDoc("a [doc](x/old.md)", "x/new.md"), "a [doc](x/new.md)")
	eq(t, "withDoc drops", withDoc("a [doc](x/old.md)", ""), "a")
}

func TestPathLinks(t *testing.T) {
	f := newFx(t)
	f.raw("x", "---\nname: X\nstatus: active\nrepos: [a]\n---\n")
	f.ok("/units/links/add", m("key", "x", "url", " /Users/me/git/shop "))
	eq(t, "links", f.links("x"), []any{link("/Users/me/git/shop", "shop", "path")})
	for _, bad := range []string{"/", "/Users/me/../x", "/Users//me", "/Users/me/", "/Users/me/\x01"} {
		f.refused("/units/links/add", m("key", "x", "url", bad))
	}
	f.refused("/units/links/add", m("key", "x", "url", "Users/me"))
	f.ok("/units/links/rename", m("key", "x", "url", "/Users/me/git/shop", "label", "Shop repo"))
	u, err := Parse("x", f.text("x"))
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "read back", u.Links, []Link{{URL: "/Users/me/git/shop", Label: "Shop repo", Kind: "path"}})
	f.ok("/units/links/remove", m("key", "x", "url", "/Users/me/git/shop"))
	eq(t, "removed", f.links("x"), []any{})
}

func TestPathLinkReadOnlyWithKindPath(t *testing.T) {
	u, err := Parse("x", "---\nname: X\nlinks:\n- {url: /Users/me/a, label: A, kind: path}\n"+
		"- {url: /Users/me/b, label: B, kind: link}\n- {url: rel/c, label: C, kind: path}\n- {url: 'https://x.org', label: D, kind: path}\n---\n")
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "links", u.Links, []Link{{URL: "/Users/me/a", Label: "A", Kind: "path"}})
}

const docUnit = "---\nname: Web Shop\nstatus: active\nrepos: [a]\n---\n\n## Open tasks\n\n- [ ] (Jan) Fix the checkout! (due 2026-12-20)\n- [ ] Other\n"

func docTask(f *fx, i int) map[string]any {
	f.t.Helper()
	tk := f.group("x").Tasks[i]
	return m("key", "x", "line", float64(tk.Line), "raw", tk.Raw)
}

func TestTaskDocCreatedFromTheBuiltInBody(t *testing.T) {
	f := newFx(t)
	f.raw("x", docUnit)
	f.ok("/units/tasks/doc", docTask(f, 0))
	if !strings.Contains(f.text("x"), "- [ ] (Jan) Fix the checkout! (due 2026-12-20) [doc](x/fix-the-checkout.md)\n- [ ] Other\n") {
		t.Fatal(f.text("x"))
	}
	b, err := os.ReadFile(filepath.Join(f.dir, "x", "fix-the-checkout.md"))
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "doc", string(b), "# Fix the checkout!\n\nContext unit: Web Shop\n\n## Notes\n")
	tk := f.group("x").Tasks[0]
	eq(t, "task", [3]string{tk.Text, tk.Owner, tk.Doc}, [3]string{"Fix the checkout!", "Jan", "x/fix-the-checkout.md"})
	if r := f.refused("/units/tasks/doc", docTask(f, 0)); r != "this task already has a document" {
		t.Errorf("second: %q", r)
	}
	eq(t, "units folder", f.files(), []string{"x", "x.md"})
}

func TestTaskDocTemplateAndFreeName(t *testing.T) {
	f := newFx(t)
	if err := os.WriteFile(filepath.Join(f.root, "task.md"), []byte("---\nx: 1\n---\n# {{ task }} ({{ name }})\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	f.raw("x", "---\nname: X\nstatus: active\nrepos: [a]\n---\n\n- [ ] Same\n- [ ] Same\n- [ ] ???\n")
	if err := os.MkdirAll(filepath.Join(f.dir, "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(f.dir, "x", "same.md"), []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	f.ok("/units/tasks/doc", docTask(f, 0))
	f.ok("/units/tasks/doc", docTask(f, 1))
	f.ok("/units/tasks/doc", docTask(f, 2))
	ts := f.group("x").Tasks
	eq(t, "names", []string{ts[0].Doc, ts[1].Doc, ts[2].Doc}, []string{"x/same-2.md", "x/same-3.md", "x/task.md"})
	b, _ := os.ReadFile(filepath.Join(f.dir, "x", "same-2.md"))
	eq(t, "template", string(b), "# Same (X)\n")
	b, _ = os.ReadFile(filepath.Join(f.dir, "x", "same.md"))
	eq(t, "existing file untouched", string(b), "mine")
}

func TestTaskDocRefusals(t *testing.T) {
	f := newFx(t)
	f.raw("x", docUnit)
	b := docTask(f, 0)
	b["raw"] = "stale"
	if r := f.refused("/units/tasks/doc", b); r != "this task changed in the file; the page now shows the current list" {
		t.Errorf("stale: %q", r)
	}
	f.refused("/units/tasks/doc", m("key", "repo:b", "line", 0.0, "raw", "x"))
	if f.text("x") != docUnit {
		t.Fatal("file changed")
	}
	if _, err := os.Stat(filepath.Join(f.dir, "x")); err == nil {
		t.Fatal("document folder made for a refused write")
	}
}

func TestTaskDocFolderSymlinkedOutsideIsRefused(t *testing.T) {
	f := newFx(t)
	f.raw("x", docUnit)
	out := t.TempDir()
	if err := os.Symlink(out, filepath.Join(f.dir, "x")); err != nil {
		t.Fatal(err)
	}
	f.refused("/units/tasks/doc", docTask(f, 0))
	if es, _ := os.ReadDir(out); len(es) != 0 {
		t.Fatalf("wrote outside: %v", es)
	}
	if f.text("x") != docUnit {
		t.Fatal("task line changed although the document was not written")
	}
}

func TestDocumentStaysWithItsTask(t *testing.T) {
	f := newFx(t)
	f.raw("x", "---\nname: X\nstatus: active\nrepos: [a]\n---\n\n- [ ] a [doc](x/a.md)\n- [ ] b\n")
	a := docTask(f, 0)
	f.ok("/units/tasks/update", m("key", "x", "changes", []any{
		m("line", a["line"], "raw", a["raw"], "action", "edit", "task", m("text", "a2", "owner", "Jan")),
	}))
	if !strings.HasSuffix(f.text("x"), "- [ ] (Jan) a2 [doc](x/a.md)\n- [ ] b\n") {
		t.Fatal(f.text("x"))
	}
	// A link typed into the new text does not replace the task's document.
	a = docTask(f, 0)
	f.ok("/units/tasks/update", m("key", "x", "changes", []any{
		m("line", a["line"], "raw", a["raw"], "action", "edit", "task", "a3 [doc](x/other.md)"),
	}))
	b := docTask(f, 1)
	f.ok("/units/tasks/update", m("key", "x", "changes", []any{
		m("line", b["line"], "raw", b["raw"], "action", "edit", "task", "b2 [doc](x/sneaky.md)"),
	}))
	if !strings.HasSuffix(f.text("x"), "- [ ] a3 [doc](x/a.md)\n- [ ] b2\n") {
		t.Fatal(f.text("x"))
	}
	f.ok("/units/tasks/order", m("key", "x", "order", refs(f, "x", "b2", "a3")))
	f.ok("/units/tasks/done", docTask(f, 1))
	if !strings.HasSuffix(f.text("x"), "- [ ] b2\n- [x] a3 [doc](x/a.md)\n") {
		t.Fatal(f.text("x"))
	}
}

func TestDocName(t *testing.T) {
	eq(t, "plain", docName("Fix the checkout (now)"), "fix-the-checkout-now")
	eq(t, "accents", docName("Café über"), "cafe-uber")
	eq(t, "empty", docName("日本語"), "task")
	eq(t, "unit kept", docName("Unit"), "unit")
	eq(t, "long", len(docName(strings.Repeat("abcdefghij ", 10))) <= MaxDocName, true)
}

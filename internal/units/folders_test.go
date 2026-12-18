package units

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeAt(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func exists(p string) bool { _, err := os.Lstat(p); return err == nil }

const unitText = "---\nname: %s\n---\n# %s\n"

func unitDoc(name string) string { return strings.ReplaceAll(unitText, "%s", name) }

func TestLoadReadsBothLayouts(t *testing.T) {
	dir := t.TempDir()
	writeAt(t, filepath.Join(dir, "folder", "index.md"), unitDoc("Folder"))
	writeAt(t, filepath.Join(dir, "legacy.md"), unitDoc("Legacy"))
	us, errs, err := Load(dir, nil)
	if err != nil || len(errs) != 0 {
		t.Fatal(err, errs)
	}
	if len(us) != 2 || us[0].Slug != "folder" || us[1].Slug != "legacy" {
		t.Fatalf("%+v", us)
	}
}

func TestFolderWinsOverLegacyFileWithAnError(t *testing.T) {
	dir := t.TempDir()
	writeAt(t, filepath.Join(dir, "shop", "index.md"), unitDoc("Folder shop"))
	writeAt(t, filepath.Join(dir, "shop.md"), unitDoc("Old shop"))
	us, errs, err := Load(dir, nil)
	if err != nil || len(us) != 1 || us[0].Name != "Folder shop" {
		t.Fatalf("%v %+v", err, us)
	}
	if len(errs) != 1 || !strings.HasPrefix(errs[0], "shop.md: ") {
		t.Fatalf("errs %v", errs)
	}
}

func TestOtherPagesInAFolderAreNotUnits(t *testing.T) {
	dir := t.TempDir()
	writeAt(t, filepath.Join(dir, "shop", "index.md"), unitDoc("Shop"))
	writeAt(t, filepath.Join(dir, "shop", "notes.md"), unitDoc("Notes"))
	writeAt(t, filepath.Join(dir, "shop", "sub", "index.md"), unitDoc("Sub"))
	writeAt(t, filepath.Join(dir, "empty", "readme.md"), unitDoc("No index"))
	writeAt(t, filepath.Join(dir, "index", "index.md"), unitDoc("Reserved folder"))
	writeAt(t, filepath.Join(dir, "ambiguous", "index.md"), unitDoc("Reserved folder"))
	writeAt(t, filepath.Join(dir, "index.md"), unitDoc("Top index"))
	writeAt(t, filepath.Join(dir, ".pages"), "nav: []\n")
	us, errs, err := Load(dir, nil)
	if err != nil || len(errs) != 0 || len(us) != 1 || us[0].Slug != "shop" {
		t.Fatalf("%v %v %+v", err, errs, us)
	}
	docs, err := loadDocs(dir)
	if err != nil || len(docs) != 1 {
		t.Fatal(err, docs)
	}
}

func TestFileFieldOfBothLayouts(t *testing.T) {
	dir := t.TempDir()
	writeAt(t, filepath.Join(dir, "folder", "index.md"), unitDoc("Folder"))
	writeAt(t, filepath.Join(dir, "legacy.md"), unitDoc("Legacy"))
	us, _, _ := Load(dir, nil)
	got := map[string]string{}
	for _, u := range BuildView(dir, us).Units {
		got[u.Slug] = u.File
	}
	if got["folder"] != filepath.Join(dir, "folder", "index.md") || got["legacy"] != filepath.Join(dir, "legacy.md") {
		t.Fatalf("%v", got)
	}
}

func TestNewUnitIsAFolderAndCollisionsSeeBothLayouts(t *testing.T) {
	f := newFx(t)
	f.raw("foo", unitDoc("Foo"))                                        // legacy foo.md
	writeAt(t, filepath.Join(f.dir, "foo-2", "notes.md"), "no index\n") // a folder that is no unit
	f.ok("/units/new", m("name", "Foo"))
	if !f.isFolder("foo-3") || exists(filepath.Join(f.dir, "foo-3.md")) {
		t.Fatalf("files %v", f.files())
	}
	fi, err := os.Stat(filepath.Join(f.dir, "foo-3"))
	if err != nil || fi.Mode().Perm() != 0o755 {
		t.Fatal(err, fi)
	}
}

func TestMaterialiseMakesAFolder(t *testing.T) {
	f := newFx(t)
	f.ok("/units/rename", m("key", "repo:a", "name", "Alpha"))
	if !f.isFolder("alpha") {
		t.Fatalf("files %v", f.files())
	}
}

func TestEditsWriteWhereThePageLives(t *testing.T) {
	f := newFx(t)
	f.raw("old", "---\nname: Old\npriority: 1\nstatus: active\nrepos: [zzz]\n---\nBody\n")
	writeAt(t, filepath.Join(f.dir, "new", "index.md"), "---\nname: New\npriority: 2\nstatus: active\nrepos: [yyy]\n---\nBody\n")
	writeAt(t, filepath.Join(f.dir, "new", "notes.md"), "my notes\n")
	f.ok("/units/park", m("key", "old"))
	f.ok("/units/park", m("key", "new"))
	if f.isFolder("old") || !strings.Contains(f.text("old"), "status: parked") {
		t.Fatalf("legacy: %v", f.files())
	}
	if !strings.Contains(f.text("new"), "status: parked") {
		t.Fatal(f.text("new"))
	}
	if b, _ := os.ReadFile(filepath.Join(f.dir, "new", "notes.md")); string(b) != "my notes\n" {
		t.Fatal("the other page changed")
	}
}

func TestMergeWithFolders(t *testing.T) {
	f := newFx(t)
	writeAt(t, filepath.Join(f.dir, "src", "index.md"), "---\nname: Src\npriority: 1\nstatus: active\nrepos: [x]\n---\nBody\n")
	writeAt(t, filepath.Join(f.dir, "dst", "index.md"), "---\nname: Dst\npriority: 2\nstatus: active\nrepos: [y]\n---\nBody\n")
	writeAt(t, filepath.Join(f.dir, "src", "notes.md"), "kept\n")
	f.ok("/units/merge", m("from", "src", "into", "dst"))
	eq(t, "src status", f.val("src", "status"), "archived")
	eq(t, "dst repos", f.val("dst", "repos"), []any{"y", "x"})
	if !exists(filepath.Join(f.dir, "src", "notes.md")) {
		t.Fatal("merge removed a page")
	}
}

func TestDeleteRemovesTheFolderWithEverythingInIt(t *testing.T) {
	f := newFx(t)
	writeAt(t, filepath.Join(f.dir, "gone", "index.md"), "---\nname: Gone\npriority: 1\nstatus: active\nrepos: [zzz]\n---\n")
	writeAt(t, filepath.Join(f.dir, "gone", "notes.md"), "x\n")
	writeAt(t, filepath.Join(f.dir, "gone", "sub", "deep.md"), "x\n")
	writeAt(t, filepath.Join(f.dir, "stay", "index.md"), unitDoc("Stay"))
	f.ok("/units/delete", m("key", "gone"))
	if exists(filepath.Join(f.dir, "gone")) || !f.isFolder("stay") {
		t.Fatalf("files %v", f.files())
	}
}

func TestDeleteRemovesALegacyFileAndAStrayOneBesideTheFolder(t *testing.T) {
	f := newFx(t)
	f.raw("old", "---\nname: Old\npriority: 1\nstatus: active\nrepos: [zzz]\n---\n")
	f.ok("/units/delete", m("key", "old"))
	if exists(filepath.Join(f.dir, "old.md")) {
		t.Fatal("legacy file stays")
	}
	writeAt(t, filepath.Join(f.dir, "both", "index.md"), "---\nname: Both\npriority: 1\nstatus: active\nrepos: [zzz]\n---\n")
	f.raw("both", unitDoc("Both old"))
	f.ok("/units/delete", m("key", "both"))
	if exists(filepath.Join(f.dir, "both")) || exists(filepath.Join(f.dir, "both.md")) {
		t.Fatalf("files %v", f.files())
	}
}

func TestDeleteWithRunningSessionsIsRefusedForAFolder(t *testing.T) {
	f := newFx(t)
	writeAt(t, filepath.Join(f.dir, "busy", "index.md"), "---\nname: Busy\npriority: 1\nstatus: active\nrepos: [a]\n---\n")
	f.refused("/units/delete", m("key", "busy"))
	if !f.isFolder("busy") {
		t.Fatal("the folder went")
	}
}

func TestPageEditWritesIntoTheFolderPage(t *testing.T) {
	f := newFx(t)
	writeAt(t, filepath.Join(f.dir, "shop", "index.md"), "---\nname: Shop\npriority: 1\nstatus: active\nrepos: [a]\n---\n# Shop\n")
	f.ok("/session/page/edit", m("id", "s1", "edits", []any{map[string]any{"old": "", "new": "More."}}))
	if got := f.text("shop"); !strings.HasSuffix(got, "# Shop\n\nMore.\n") || !strings.HasPrefix(got, "---\nname: Shop\n") {
		t.Fatalf("%q", got)
	}
}

func TestMigrateFoldersMovesAndIsIdempotent(t *testing.T) {
	dir := t.TempDir()
	s := NewStore(dir, "")
	raw := "---\nname: Shop\n---\n# Shop\n\nSee [doc](docs/a.md).\n"
	writeAt(t, filepath.Join(dir, "shop.md"), raw)
	writeAt(t, filepath.Join(dir, "done", "index.md"), unitDoc("Done"))
	writeAt(t, filepath.Join(dir, "done.md"), unitDoc("Stray"))
	writeAt(t, filepath.Join(dir, "broken.md"), "no frontmatter\n")
	n, err := s.MigrateFolders()
	if n != 1 || err == nil || !strings.Contains(err.Error(), "broken.md") {
		t.Fatalf("n=%d err=%v", n, err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "shop", "index.md"))
	want := "---\nname: Shop\n---\n# Shop\n\nSee [doc](../docs/a.md).\n"
	if string(b) != want {
		t.Fatalf("%q", b)
	}
	if exists(filepath.Join(dir, "shop.md")) {
		t.Fatal("old file stays")
	}
	if !exists(filepath.Join(dir, "done.md")) || !exists(filepath.Join(dir, "broken.md")) {
		t.Fatal("a file that was not to move is gone")
	}
	n, _ = s.MigrateFolders()
	if n != 0 {
		t.Fatalf("second run moved %d", n)
	}
	us, _, _ := Load(dir, nil)
	if len(us) != 2 {
		t.Fatalf("%+v", us)
	}
}

func TestMigrateFoldersFailureLeavesTheOldFile(t *testing.T) {
	dir := t.TempDir()
	s := NewStore(dir, "")
	writeAt(t, filepath.Join(dir, "shop.md"), unitDoc("Shop"))
	writeAt(t, filepath.Join(dir, "fine.md"), unitDoc("Fine"))
	// a read-only units folder cannot make the folder
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0o755)
	if os.Geteuid() == 0 {
		t.Skip("root writes anywhere")
	}
	n, err := s.MigrateFolders()
	if n != 0 || err == nil {
		t.Fatalf("n=%d err=%v", n, err)
	}
	if !exists(filepath.Join(dir, "shop.md")) || !exists(filepath.Join(dir, "fine.md")) || exists(filepath.Join(dir, "shop")) {
		t.Fatal("state after the failure")
	}
}

func TestMigrateFoldersFailureWhenTheFolderNameIsAFile(t *testing.T) {
	dir := t.TempDir()
	s := NewStore(dir, "")
	writeAt(t, filepath.Join(dir, "shop.md"), unitDoc("Shop"))
	writeAt(t, filepath.Join(dir, "shop"), "a file in the way\n")
	n, err := s.MigrateFolders()
	if n != 0 || err == nil {
		t.Fatalf("n=%d err=%v", n, err)
	}
	if !exists(filepath.Join(dir, "shop.md")) {
		t.Fatal("the old file is gone")
	}
	var _ = errors.Join
}

func TestMigrateFoldersKeepsTheFileMode(t *testing.T) {
	dir := t.TempDir()
	writeAt(t, filepath.Join(dir, "shop.md"), unitDoc("Shop"))
	if err := os.Chmod(filepath.Join(dir, "shop.md"), 0o600); err != nil {
		t.Fatal(err)
	}
	if n, err := NewStore(dir, "").MigrateFolders(); n != 1 || err != nil {
		t.Fatal(n, err)
	}
	fi, _ := os.Stat(filepath.Join(dir, "shop", "index.md"))
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("%v", fi.Mode())
	}
}

func TestRewriteLinks(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"inline", "[a](b.md) and [c](./d/e.md)", "[a](../b.md) and [c](.././d/e.md)"},
		{"image", "![alt](img/x.png \"t\")", "![alt](../img/x.png \"t\")"},
		{"angle", "[a](<my file.md>)", "[a](<../my file.md>)"},
		{"refdef", "[x]: notes/a.md\n  [y]: <b c.md> \"T\"\n", "[x]: ../notes/a.md\n  [y]: <../b c.md> \"T\"\n"},
		{"untouched", "[a](https://x.y/z) [b](mailto:a@b.c) [c](/abs) [d](#frag) [e](//cdn/x) [f]()", "[a](https://x.y/z) [b](mailto:a@b.c) [c](/abs) [d](#frag) [e](//cdn/x) [f]()"},
		{"untouched refdef", "[x]: https://x.y\n[y]: /abs\n[z]: #f\n", "[x]: https://x.y\n[y]: /abs\n[z]: #f\n"},
		{"code span", "`[a](b.md)` and [c](d.md) and ``x ` [e](f.md)``", "`[a](b.md)` and [c](../d.md) and ``x ` [e](f.md)``"},
		{"code in text", "[`x`](d.md)", "[`x`](../d.md)"},
		{"fence", "```\n[a](b.md)\n[x]: y.md\n```\n[c](d.md)\n~~~md\n[e](f.md)\n~~~\n", "```\n[a](b.md)\n[x]: y.md\n```\n[c](../d.md)\n~~~md\n[e](f.md)\n~~~\n"},
		{"longer fence", "````\n```\n[a](b.md)\n````\n[c](d.md)", "````\n```\n[a](b.md)\n````\n[c](../d.md)"},
		{"parens", "[a](b_(1).md) [c](d.md#h)", "[a](../b_(1).md) [c](../d.md#h)"},
		{"crlf", "[a](b.md)\r\n[c](d.md)\r\n", "[a](../b.md)\r\n[c](../d.md)\r\n"},
		{"no newline at end", "[a](b.md)", "[a](../b.md)"},
	}
	for _, c := range cases {
		if got := RewriteLinks(c.in); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestRewriteLinksLeavesFrontmatterAlone(t *testing.T) {
	dir := t.TempDir()
	writeAt(t, filepath.Join(dir, "a.md"), "---\nname: A\nlinks:\n- {url: \"[x](y.md)\", label: l}\n---\n[x](y.md)\n")
	if n, err := NewStore(dir, "").MigrateFolders(); n != 1 || err != nil {
		t.Fatal(n, err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "a", "index.md"))
	if !strings.Contains(string(b), `url: "[x](y.md)"`) || !strings.HasSuffix(string(b), "[x](../y.md)\n") {
		t.Fatalf("%q", b)
	}
}

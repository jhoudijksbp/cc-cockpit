package units

import (
	"strings"
	"testing"
)

func TestParseKeepsTheBodyWhole(t *testing.T) {
	body := "\n# X\n\n## Instructions\n\nAnswer in Dutch.\n\n```md\n## Not a heading\n```\n\n## Open tasks\n\n- [ ] a\n"
	u, err := Parse("x", "---\nname: X\n---\n"+body)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "body", u.Body, body)
	eq(t, "tasks", len(u.Tasks), 1)
	u, _ = Parse("x", "---\r\nname: X\r\n---\r\nA\r\nB\r\n")
	eq(t, "CRLF read as LF", u.Body, "A\nB\n")
}

// A document link at the end of a task line is text now.
func TestTaskLinkIsText(t *testing.T) {
	got := ParseTask("(Jan) Fix it (due 2026-12-20) [doc](shop/fix-it.md)", 0)
	eq(t, "text", got.Text, "Fix it [doc](shop/fix-it.md)")
	eq(t, "owner", got.Owner, "Jan")
	eq(t, "due", got.Due, "2026-12-20")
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
	eq(t, "read back", u.Links, []Link{{URL: "/Users/me/git/shop", Label: "Shop repo", Kind: "path", Editable: true}})
	f.ok("/units/links/remove", m("key", "x", "url", "/Users/me/git/shop"))
	eq(t, "removed", f.links("x"), []any{})
}

func TestRepos(t *testing.T) {
	f := newFx(t)
	f.raw("x", "---\nname: X\nstatus: active\nrepos: [a]\n---\n\nBody\n")
	f.raw("y", "---\nname: Y\nstatus: active\nrepos: []\n---\n")
	repos := func(slug string) []string {
		u, err := Parse(slug, f.text(slug))
		if err != nil {
			t.Fatal(err)
		}
		return u.Repos
	}
	f.ok("/units/repos/add", m("key", "x", "repo", " b "))
	eq(t, "added", repos("x"), []string{"a", "b"})
	eq(t, "sessions land in the unit", f.group("x").Sessions, []string{"s3", "s1", "s2"})
	f.refused("/units/repos/add", m("key", "x", "repo", "b"))
	f.ok("/units/repos/add", m("key", "x", "repo", "/Users/me/git/shop/"))
	eq(t, "a path gives its folder", repos("x"), []string{"a", "b", "shop"})
	for _, bad := range []any{"", " ", "/", "..", "~", "~/", "a\nb", strings.Repeat("x", 81), 5.0, nil} {
		f.refused("/units/repos/add", m("key", "x", "repo", bad))
	}
	f.refused("/units/repos/add", m("key", "nope", "repo", "b"))

	// Two units may list a repo: its sessions wait under "Which unit?".
	f.ok("/units/repos/add", m("key", "y", "repo", "b"))
	eq(t, "ambiguous", f.group(Ambiguous).Sessions, []string{"s3", "s2"})
	f.ok("/units/repos/remove", m("key", "y", "repo", "b"))

	// A session the owner placed stays when its repo goes; the other leaves.
	f.ok("/sessions/move", m("id", "s2", "to", "x"))
	f.ok("/units/repos/remove", m("key", "x", "repo", "b"))
	eq(t, "removed", repos("x"), []string{"a", "shop"})
	eq(t, "placed stays", f.group("x").Sessions, []string{"s1", "s2"})
	eq(t, "the other is in its repo's group", f.group("repo:b").Sessions, []string{"s3"})
	f.refused("/units/repos/remove", m("key", "x", "repo", "b"))
	eq(t, "body untouched", strings.HasSuffix(f.text("x"), "\nBody\n"), true)
}

func TestReposOfAnAutoGroupAreRefused(t *testing.T) {
	f := newFx(t)
	for _, r := range []string{"/units/repos/add", "/units/repos/remove"} {
		if why := f.refused(r, m("key", "repo:a", "repo", "a")); !strings.Contains(why, "rename or merge") {
			t.Errorf("%s: %q", r, why)
		}
	}
	eq(t, "no file", f.files(), []string{})
}

func TestPathLinkReadOnlyWithKindPath(t *testing.T) {
	u, err := Parse("x", "---\nname: X\nlinks:\n- {url: /Users/me/a, label: A, kind: path}\n"+
		"- {url: /Users/me/b, label: B, kind: link}\n- {url: rel/c, label: C, kind: path}\n- {url: 'https://x.org', label: D, kind: path}\n---\n")
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "links", u.Links, []Link{{URL: "/Users/me/a", Label: "A", Kind: "path", Editable: true}})
}

package units

import "testing"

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

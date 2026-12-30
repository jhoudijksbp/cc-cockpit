package units

import (
	"strings"
	"testing"
)

const refPage = `
# X

See [the docs](https://example.com/docs).

## References

- Team place: the [shop](https://github.com/acme/shop) repo.
- [Channel](https://acme.slack.com/archives/C0123ABCDEF)
* [Notes \[old\]](</Users/me/My (old) notes>)
- ![image](https://example.com/a.png)
- ` + "`[code](https://example.com/code)`" + `
- [relative](decisions.md) and [insecure](http://example.com/x)
- [With more](https://example.com/more)
  text under it
- [Nested parent](https://example.com/parent)
  - [Nested](https://example.com/nested)

<!-- [comment](https://example.com/comment) -->

` + "```" + `
- [fenced](https://example.com/fenced)
## Not a heading
` + "```" + `

### Deeper

1. [Wiki](https://en.example.org/wiki/Shop_(retail) "A title")

## Later

- [outside](https://example.com/outside)
`

func TestReferenceLinksOfAPage(t *testing.T) {
	eq(t, "links", pageLinks(refPage), []Link{
		{"https://github.com/acme/shop", "shop", "github-repo", false},
		{"https://acme.slack.com/archives/C0123ABCDEF", "Channel", "slack-channel", true},
		{"/Users/me/My (old) notes", "Notes [old]", "path", true},
		{"https://example.com/more", "With more", "link", false},
		{"https://example.com/parent", "Nested parent", "link", false},
		{"https://example.com/nested", "Nested", "link", true},
		{"https://en.example.org/wiki/Shop_(retail)", "Wiki", "link", true},
	})
	eq(t, "no section", pageLinks("# X\n\n- [a](https://example.com/a)\n"), []Link{})
}

func TestLinksAreWrittenUnderReferences(t *testing.T) {
	item := "- [L](https://example.com/l)"
	for _, c := range []struct{ name, body, want string }{
		{"no section", "\n# X\n\nBody\n", "\n# X\n\nBody\n\n## References\n\n" + item + "\n"},
		{"empty page", "\n", "\n## References\n\n" + item + "\n"},
		{"empty section", "## References\n\n## Next\n", "## References\n\n" + item + "\n\n## Next\n"},
		{"heading last, no newline", "## References", "## References\n\n" + item + "\n"},
		{"after a list", "## References\n\n- a\n\n## Next\n", "## References\n\n- a\n" + item + "\n\n## Next\n"},
		{"after a wrapped item", "## References\n\n- a\n  b\n", "## References\n\n- a\n  b\n" + item + "\n"},
		{"after text", "## References\n\nText.\n", "## References\n\nText.\n\n" + item + "\n"},
		{"next heading at once", "## References\n- a\n## Next\n", "## References\n- a\n" + item + "\n\n## Next\n"},
	} {
		got, ok := addPageLink(c.body, "https://example.com/l", "L")
		if !ok || got != c.want {
			t.Errorf("%s: %v\n got %q\nwant %q", c.name, ok, got, c.want)
		}
	}
	if got, ok := addPageLink("# X\n\n```\nopen\n", "https://example.com/l", "L"); ok || got != "# X\n\n```\nopen\n" {
		t.Errorf("a page that ends in open code: %v %q", ok, got)
	}
}

func TestLinkRoutesTouchOnlyTheLinksOwnLines(t *testing.T) {
	f := newFx(t)
	front := "---\n# my own comment\nname:   X\nrepos: [a]\n---\n"
	page := "\n## References\n\n- See [PR](https://github.com/acme/shop/pull/1), open.\n- [Board](https://example.com/b)\n\n## Open tasks\n\n- [ ] one\n"
	f.raw("x", front+page)
	f.ok("/units/links/add", m("key", "x", "url", "https://example.com/c", "label", "C *new*"))
	eq(t, "added", f.text("x"), front+strings.Replace(page, "example.com/b)\n", "example.com/b)\n- [C \\*new\\*](https://example.com/c)\n", 1))
	f.ok("/units/links/remove", m("key", "x", "url", "https://example.com/c"))
	eq(t, "removed", f.text("x"), front+page)
	f.ok("/units/links/rename", m("key", "x", "url", "https://example.com/b", "label", "The board"))
	eq(t, "renamed", f.text("x"), front+strings.Replace(page, "[Board]", "[The board]", 1))

	before := f.text("x")
	for _, r := range []string{"remove", "rename"} {
		if why := f.refused("/units/links/"+r, m("key", "x", "url", "https://github.com/acme/shop/pull/1", "label", "L")); !strings.Contains(why, "in a sentence") {
			t.Errorf("%s: %q", r, why)
		}
	}
	if why := f.refused("/units/links/add", m("key", "x", "url", "https://github.com/acme/shop/pull/1")); why != "that link is already on this unit" {
		t.Errorf("add: %q", why)
	}
	eq(t, "a refusal writes nothing", f.text("x"), before)
}

const oldLinks = "---\nname: X\nrepos: [a]\nlinks:\n- {url: 'https://github.com/acme/shop/pull/1', label: 'shop#1', kind: github-pr}\n" +
	"- {url: 'https://example.com/there', label: There, kind: link}\n- {url: /Users/me/my notes, label: Notes, kind: path}\n" +
	"- {url: 'https://example.com/n', label: '', kind: link}\nkind: task\n---\n"

func TestMigrateLinks(t *testing.T) {
	f := newFx(t)
	body := "\n# X\n\n## References\n\n- It is [there](https://example.com/there) already.\n\n## Open tasks\n\n- [ ] one\n"
	f.raw("x", oldLinks+body)
	f.raw("odd", "---\nname: Odd\nlinks:\n- {url: 'http://example.com', label: Plain}\n- {url: 'https://example.com/ok', label: OK}\n- text\n---\n")
	f.raw("none", "---\nname:  None\n---\nBody\n")
	run := func(want int) {
		t.Helper()
		n, err := f.store.MigrateLinks()
		if err != nil || n != want {
			t.Fatalf("%d files, %v; want %d", n, err, want)
		}
	}
	before, _ := Parse("x", f.text("x"))
	run(2)
	after, _ := Parse("x", f.text("x"))
	eq(t, "same addresses", len(after.Links), len(before.Links))
	eq(t, "file", f.text("x"), "---\n"+fmComment+"name: X\nrepos: [a]\nkind: task\n---\n"+strings.Replace(body, "already.\n",
		"already.\n- [shop#1](https://github.com/acme/shop/pull/1)\n- [Notes](</Users/me/my notes>)\n- [example.com](https://example.com/n)\n", 1))
	if s := f.text("odd"); !strings.Contains(s, "http://example.com") || !strings.Contains(s, "- text\n") || !strings.Contains(s, "- [OK](https://example.com/ok)") {
		t.Errorf("what is no link stays in the frontmatter: %s", s)
	}
	eq(t, "untouched", f.text("none"), "---\nname:  None\n---\nBody\n")
	run(0)
}

// A file that still has frontmatter links (brought in by a sync, say) shows
// them, and a change to one moves them all.
func TestFrontmatterLinksWorkUntilMoved(t *testing.T) {
	f := newFx(t)
	f.raw("x", oldLinks+"\nBody\n")
	u, _ := Parse("x", f.text("x"))
	eq(t, "shown", len(u.Links), 4)
	f.ok("/units/links/remove", m("key", "x", "url", "https://example.com/there"))
	eq(t, "links", f.links("x"), []any{link("https://github.com/acme/shop/pull/1", "shop#1", "github-pr"),
		link("/Users/me/my notes", "Notes", "path"), link("https://example.com/n", "example.com", "link")})
}

func FuzzAddedLinkReadsBack(f *testing.F) {
	for _, s := range []string{refPage, "", "## References\n- a", "# x\n```\n", "## References\r\n", "<!-- \n## References\n"} {
		f.Add(s, "https://example.com/a(b", "L `x` [y] <!-- \\")
	}
	f.Add("## References\n\n- a\n", "/Users/me/<a> \\b", "p")
	f.Fuzz(func(t *testing.T, body, url, label string) {
		body = normalizeNewlines(body)
		label, err := cleanName(label, "label")
		if err != nil {
			return
		}
		label = strings.Join(strings.Fields(label), " ")
		if label == "" {
			return
		}
		if _, err := cleanURL(url); err != nil && !validPath(url) {
			return
		}
		url = strings.TrimSpace(url)
		for _, l := range pageLinks(body) {
			if l.URL == url {
				return
			}
		}
		next, ok := addPageLink(body, url, label)
		if !ok {
			if next != body {
				t.Fatal("a refused link changed the page")
			}
			return
		}
		if before, after := pageLinks(body), pageLinks(next); len(after) != len(before)+1 {
			t.Fatalf("other links changed: %v -> %v\n%q\n%q", before, after, body, next)
		}
		if !sameLines(taskLines(body), taskLines(next)) {
			t.Fatalf("tasks changed: %q", next)
		}
		gone, found := changePageLink(next, url, nil)
		if !found || len(pageLinks(gone)) != len(pageLinks(body)) {
			t.Fatalf("not removed: %q", gone)
		}
	})
}

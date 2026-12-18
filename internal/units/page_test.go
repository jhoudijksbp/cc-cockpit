package units

import (
	"strings"
	"testing"
)

// A hand-written unit file: its frontmatter must survive a page edit byte for byte.
const pageUnit = "---\nname:   Web Shop\n# my own comment\nstatus: active\nrepos: [a]\n---\n\n# Web Shop\n\nWhat it is.\n\n## Open tasks\n\n- [ ] one\n- [x] done\n\n## Notes\n\nOld note.\nSame line.\nSame line.\n"

func edits(pairs ...string) map[string]any {
	var l []any
	for i := 0; i < len(pairs); i += 2 {
		l = append(l, map[string]any{"old": pairs[i], "new": pairs[i+1]})
	}
	return map[string]any{"id": "s1", "edits": l}
}

func pageFx(t *testing.T) *fx {
	f := newFx(t)
	f.raw("web-shop", pageUnit)
	return f
}

func TestPageEditAppliesInOrderAndKeepsTheFrontmatter(t *testing.T) {
	f := pageFx(t)
	f.put("web-shop", "repos", []string{"a"})
	f.raw("web-shop", pageUnit)
	front := pageUnit[:strings.Index(pageUnit, "\n\n# Web Shop")]
	var page string
	body := edits("What it is.", "A web shop.", "A web shop.", "A web shop, in Dutch.", "Old note.\n", "", "", "A new note.")
	body["out"] = &page
	f.ok("/session/page/edit", body)
	got := f.text("web-shop")
	if !strings.HasPrefix(got, front+"\n") {
		t.Fatalf("frontmatter changed:\n%s", got)
	}
	want := "\n# Web Shop\n\nA web shop, in Dutch.\n\n## Open tasks\n\n- [ ] one\n- [x] done\n\n## Notes\n\nSame line.\nSame line.\n\nA new note.\n"
	if got != front+"\n"+want || page != want {
		t.Errorf("file:\n%q\npage:\n%q", got, page)
	}
}

func TestPageEditRefusals(t *testing.T) {
	f := pageFx(t)
	long := strings.Repeat("x", MaxEditText+1)
	for _, c := range []struct {
		name string
		body map[string]any
		want string
	}{
		{"missing", edits("nope", "x"), "edit 1: 'old' is not in the page"},
		{"second one missing", edits("What it is.", "x", "gone", "y"), "edit 2: 'old' is not in the page"},
		{"twice", edits("Same line.", "x"), "edit 1: 'old' occurs more than once"},
		{"same", edits("Old note.", "Old note."), "edit 1: 'old' and 'new' are the same"},
		{"both empty", edits("", ""), "the same"},
		{"no edits", map[string]any{"id": "s1", "edits": []any{}}, "1 to 20 edits"},
		{"not text", map[string]any{"id": "s1", "edits": []any{map[string]any{"old": 1, "new": "x"}}}, "edit 1:"},
		{"21 edits", edits(strings.Split(strings.Repeat("a,b,", 21), ",")[:42]...), "1 to 20 edits"},
		{"old too long", edits(long, "x"), "at most"},
		{"new too long", edits("Old note.", long), "at most"},
		{"control", edits("Old note.", "x\x00"), "control characters"},
		{"escape", edits("Old note.", "x\x1b[2J"), "control characters"},
		{"task line in new", edits("Old note.", "Old note.\n- [ ] sneaky"), "tasks are changed with /session/tasks"},
		{"done task line in new", edits("", "- [x] sneaky"), "tasks are changed with /session/tasks"},
		{"task line in old", edits("- [ ] one\n", ""), "tasks are changed with /session/tasks"},
		{"cut through a task", edits("one\n- [x] done", "one"), "tasks are changed with /session/tasks"},
		{"part of a task line", edits("] one", "] two"), "tasks are changed with /session/tasks"},
		{"frontmatter", edits("status: active", "status: archived"), "not in the page"},
	} {
		got := f.refused("/session/page/edit", c.body)
		if !strings.Contains(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
		if f.text("web-shop") != pageUnit {
			t.Fatalf("%s: the file changed", c.name)
		}
	}
	// All or nothing: the first edit is fine, the second is not.
	f.refused("/session/page/edit", edits("What it is.", "Changed.", "gone", "x"))
	eq(t, "unchanged", f.text("web-shop"), pageUnit)
}

func TestPageEditTooBig(t *testing.T) {
	f := pageFx(t)
	var l []any
	chunk := strings.Repeat("y", MaxEditText-8)
	for i := 0; i < MaxPageEdits; i++ {
		l = append(l, map[string]any{"old": "", "new": chunk + string(rune('a'+i)) + "\n"})
	}
	got := f.refused("/session/page/edit", map[string]any{"id": "s1", "edits": l})
	if !strings.Contains(got, "over 256 KB") {
		t.Errorf("%q", got)
	}
}

func TestPageEditNormalisesCRLFAndKeepsTabs(t *testing.T) {
	f := pageFx(t)
	f.ok("/session/page/edit", edits("Old note.", "Line one\r\n\tindented"))
	if !strings.Contains(f.text("web-shop"), "Line one\n\tindented\nSame line.") {
		t.Errorf("%q", f.text("web-shop"))
	}
	f.refused("/session/page/edit", edits("Same line.\nSame line.", "a\rb")) // a lone CR is a control character
}

func TestPageEditAppendsOnAnEmptyBodyWithoutALeadingBlankLine(t *testing.T) {
	f := newFx(t)
	f.raw("web-shop", "---\nname: Web Shop\nrepos: [a]\n---\n")
	f.ok("/session/page/edit", edits("", "Hello"))
	eq(t, "file", f.text("web-shop"), "---\nname: Web Shop\nrepos: [a]\n---\nHello\n")
}

func TestPageEditWhoMay(t *testing.T) {
	f := pageFx(t)
	if got := f.refused("/session/page/edit", map[string]any{"edits": []any{}}); !strings.Contains(got, "'id' is missing") {
		t.Errorf("no id: %q", got)
	}
	b := edits("Old note.", "x")
	b["id"] = "nope"
	if got := f.refused("/session/page/edit", b); !strings.Contains(got, "feed does not list") {
		t.Errorf("unknown session: %q", got)
	}
	b["id"] = "s2" // repo b: no unit
	if got := f.refused("/session/page/edit", b); !strings.Contains(got, "not in a context unit yet") {
		t.Errorf("no unit: %q", got)
	}
	f.feedOK = false
	if got := f.refused("/session/page/edit", edits("Old note.", "x")); !strings.Contains(got, "feed is unreachable") {
		t.Errorf("feed down: %q", got)
	}
	f.feedOK = true
	eq(t, "unchanged", f.text("web-shop"), pageUnit)
}

func TestPageEditRefusesAnArchivedUnit(t *testing.T) {
	f := newFx(t)
	// An archived unit that still has a session pinned is a group; its page is no longer the session's.
	f.put("web-shop", "status", "archived", "repos", []string{"a"}, "sessions", []string{"s1"})
	before := f.text("web-shop")
	if got := f.refused("/session/page/edit", edits("Old note.", "x")); !strings.Contains(got, "is archived") {
		t.Errorf("%q", got)
	}
	eq(t, "unchanged", f.text("web-shop"), before)
}

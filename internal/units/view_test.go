package units

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeUnits(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestViewOrderRanksAndArchived(t *testing.T) {
	dir := writeUnits(t, map[string]string{
		"second.md":  "---\nname: Second\nkind: task\npriority: 2\nstatus: active\nrepos: [a, b]\n---\n# Second\n\nThe second one.\n\n- [ ] (Ann) Do y (due 2026-12-20)\n- [x] done\n- [ ] (waiting on Bo) Wait\n",
		"first.md":   "---\nname: First\npriority: 1\nstatus: active\n---\n# First\n\nThe first.\n",
		"area.md":    "---\nname: Area\nstatus: active\nongoing: true\n---\n# Area\n\nAn area.\n",
		"parked.md":  "---\nname: Parked\npriority: 3\nstatus: parked\n---\n# Parked\n\nLater.\n",
		"old.md":     "---\nname: Old\nstatus: archived\n---\n# Old\n",
		"third.md":   "---\nname: Third\npriority: 3\nstatus: active\n---\n# Third\n",
		"README.txt": "not a unit",
	})
	us, errs, err := Load(dir, nil)
	if err != nil || len(errs) != 0 {
		t.Fatal(err, errs)
	}
	v := BuildView(dir, us)
	var got []string
	ranks := map[string]string{}
	for _, u := range v.Units {
		got = append(got, u.Slug)
		r := "null"
		if u.Rank != nil {
			r = string(rune('0' + *u.Rank))
		}
		ranks[u.Slug] = r
	}
	if strings.Join(got, ",") != "area,first,second,third,parked" {
		t.Fatalf("order %v", got)
	}
	want := map[string]string{"area": "null", "first": "1", "second": "2", "third": "3", "parked": "null"}
	for k, r := range want {
		if ranks[k] != r {
			t.Errorf("rank of %s = %s, want %s", k, ranks[k], r)
		}
	}
	b, _ := json.Marshal(v.Units[2])
	wantJSON := `{"slug":"second","name":"Second","kind":"task","status":"active","ongoing":false,"rank":2,"repos":["a","b"],"file":` +
		mustJSON(filepath.Join(dir, "second.md")) + `,"summary":"The second one.","tasks":[{"text":"Do y","owner":"Ann","waiting":"","due":"2026-12-20"},{"text":"Wait","owner":"","waiting":"Bo","due":null}]}`
	if string(b) != wantJSON {
		t.Fatalf("got  %s\nwant %s", b, wantJSON)
	}
	if v.Version != 1 {
		t.Errorf("version %d", v.Version)
	}
	// Without kind, repos and tasks: "" and empty lists, never null.
	b, _ = json.Marshal(v.Units[1])
	for _, s := range []string{`"kind":""`, `"repos":[]`, `"tasks":[]`} {
		if !strings.Contains(string(b), s) {
			t.Errorf("%s lacks %s", b, s)
		}
	}
}

func mustJSON(s string) string { b, _ := json.Marshal(s); return string(b) }

func TestViewOfAnEmptyFolder(t *testing.T) {
	b, _ := json.Marshal(BuildView(t.TempDir(), nil))
	if string(b) != `{"version":1,"units":[]}` {
		t.Fatal(string(b))
	}
}

func TestSummary(t *testing.T) {
	long := strings.Repeat("word ", 100)
	for _, c := range []struct{ name, body, want string }{
		{"first paragraph", "# X\n\nOne two\nthree.\n\nNext.\n", "One two three."},
		{"comments and blanks", "# X\n\n<!-- a -->\n<!--\nmulti\nline\n-->\n\nReal text.\n", "Real text."},
		{"comment before text on a line", "# X\n<!-- c --> After it.\n", "After it."},
		{"placeholders", "# X\n\nTo fill in: what this is.\n\nWhat this is, in a few lines.\n\nActual.\n", "Actual."},
		{"stops at h2", "# X\n\n## Open tasks\n\nNot a summary.\n", ""},
		{"none", "# X\n", ""},
		{"no heading", "Plain start.\n\nMore.\n", "Plain start."},
		{"markdown to text", "# X\n\nSee [the **board**](https://x.example) and `code`.\n", "See the board and code."},
		{"crlf", "# X\r\n\r\nWith CRLF.\r\n", "With CRLF."},
	} {
		if got := Summary(c.body); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	got := Summary("# X\n\n" + long)
	if !strings.HasSuffix(got, "…") || len([]rune(got)) > SummaryMax+1 || strings.Contains(got, "wor…") {
		t.Errorf("long summary %q (%d)", got, len([]rune(got)))
	}
	if !strings.HasSuffix(strings.TrimSuffix(got, "…"), "word") {
		t.Errorf("not cut at a word: %q", got[len(got)-10:])
	}
}

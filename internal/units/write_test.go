package units

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"cc-cockpit/internal/session"
)

const tplText = "---\nname:\nkind: customer   # customer | task\ntags: [context-unit]\npriority: 99\n---\n\n# {{ name }}\n\n## Open tasks\n\n- [ ] \n\n## References\n"

// fx is a units folder with a store and three live sessions: s1 in repo a,
// s2 and s3 (waiting) in repo b.
type fx struct {
	t      *testing.T
	root   string
	dir    string
	store  *Store
	live   []Live
	feedOK bool
}

func newFx(t *testing.T) *fx {
	t.Helper()
	root := t.TempDir()
	tpl := filepath.Join(root, "unit.md")
	if err := os.WriteFile(tpl, []byte(tplText), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "units")
	base := time.Date(2026, 12, 7, 20, 0, 0, 0, time.UTC)
	store := NewStore(dir, tpl)
	store.StatePath = filepath.Join(t.TempDir(), "state", "unit-state.json")
	store.Logf = func(string, ...any) {}
	return &fx{t: t, root: root, dir: dir, store: store, feedOK: true, live: []Live{
		{ID: "s1", Repo: "a", Status: session.Busy, Since: base},
		{ID: "s2", Repo: "b", Status: session.Busy, Since: base},
		{ID: "s3", Repo: "b", Status: session.Waiting, Since: base},
	}}
}

const unitTail = "\nBody\n- [ ] one\n- [x] done\n  - [ ] two\n"

// runtimeKeys are the keys of a unit that live in the unit state, not in the file.
var runtimeKeys = map[string]bool{"sessions": true, "task_sessions": true}

// put writes a unit file like the helper's tests do: default frontmatter
// with the given keys replaced or added (JSON values), and a small body. The
// keys `sessions` and `task_sessions` go to the unit state instead.
func (f *fx) put(slug string, kv ...any) {
	f.t.Helper()
	keys := []string{"name", "kind", "priority", "status", "repos"}
	vals := map[string]any{"name": "U", "kind": "customer", "priority": 5, "status": "active", "repos": []string{}}
	for i := 0; i < len(kv); i += 2 {
		k := kv[i].(string)
		if runtimeKeys[k] {
			st := readState(f.store.StatePath).State
			u := st.entry(slug)
			if k == "sessions" {
				u.Sessions = kv[i+1].([]string)
			} else {
				u.TaskSessions = kv[i+1].(map[string]string)
			}
			f.writeState(st)
			continue
		}
		if _, ok := vals[k]; !ok {
			keys = append(keys, k)
		}
		vals[k] = kv[i+1]
	}
	var b strings.Builder
	b.WriteString("---\n")
	for _, k := range keys {
		j, _ := json.Marshal(vals[k])
		b.WriteString(k + ": " + string(j) + "\n")
	}
	b.WriteString("---\n" + unitTail)
	f.raw(slug, b.String())
}

func (f *fx) writeState(st *State) {
	f.t.Helper()
	if err := writeFileAtomic(f.store.StatePath, st.marshal(), 0o600); err != nil {
		f.t.Fatal(err)
	}
}

// unitState is the state of a unit as it is on disk.
func (f *fx) unitState(slug string) UnitState {
	if u := readState(f.store.StatePath).State.Units[slug]; u != nil {
		return *u
	}
	return UnitState{}
}

func (f *fx) raw(slug, text string) {
	f.t.Helper()
	if err := os.MkdirAll(f.dir, 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(f.dir, slug+".md"), []byte(text), 0o644); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fx) text(slug string) string {
	f.t.Helper()
	b, err := os.ReadFile(pageFile(f.dir, slug))
	if err != nil {
		f.t.Fatal(err)
	}
	return string(b)
}

// files lists the units folder: a unit shows as "<slug>.md" in either layout.
func (f *fx) files() []string {
	es, _ := os.ReadDir(f.dir)
	out := []string{}
	for _, e := range es {
		n := e.Name()
		if e.IsDir() {
			if _, err := os.Stat(filepath.Join(f.dir, n, pageName)); err == nil {
				n += ".md"
			}
		}
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// isFolder says whether a unit is in the folder layout.
func (f *fx) isFolder(slug string) bool {
	_, err := os.Stat(filepath.Join(f.dir, slug, pageName))
	return err == nil
}

// fm is the parsed frontmatter of a unit file.
func (f *fx) fm(slug string) *Map {
	f.t.Helper()
	d, err := parseDoc(slug, f.text(slug))
	if err != nil {
		f.t.Fatal(err)
	}
	return d.Meta
}

// val is a frontmatter value as plain Go values (Int -> int, list -> []any).
// For `sessions` and `task_sessions` it is the value in the unit state.
func (f *fx) val(slug, key string) any {
	switch key {
	case "sessions":
		out := []any{}
		for _, id := range f.unitState(slug).Sessions {
			out = append(out, id)
		}
		return out
	case "task_sessions":
		out := map[string]any{}
		for id, t := range f.unitState(slug).TaskSessions {
			out[id] = t
		}
		return out
	}
	return toGo(f.fm(slug).Val(key))
}

func (f *fx) has(slug, key string) bool {
	switch key {
	case "sessions":
		return len(f.unitState(slug).Sessions) > 0
	case "task_sessions":
		return len(f.unitState(slug).TaskSessions) > 0
	}
	return f.fm(slug).Has(key)
}

func (f *fx) input() Input { return Input{Live: f.live, FeedOK: f.feedOK} }

func (f *fx) do(route string, body map[string]any) error {
	_, err := f.store.Apply(route, body, f.input())
	return err
}

func (f *fx) ok(route string, body map[string]any) WriteResult {
	f.t.Helper()
	res, err := f.store.Apply(route, body, f.input())
	if err != nil {
		f.t.Fatalf("%s %v: %v", route, body, err)
	}
	return res
}

// refused asserts the write is rejected and returns the reason.
func (f *fx) refused(route string, body map[string]any) string {
	f.t.Helper()
	err := f.do(route, body)
	var rj *Reject
	if !errors.As(err, &rj) {
		f.t.Fatalf("%s %v: want a Reject, got %v", route, body, err)
	}
	return rj.Msg
}

func (f *fx) result() Result {
	us, _, _ := f.store.Load()
	return Compute(us, f.live)
}

func (f *fx) keys() []string {
	out := []string{}
	for _, g := range f.result().Groups {
		out = append(out, g.Key)
	}
	return out
}

func (f *fx) group(key string) Group {
	f.t.Helper()
	for _, g := range f.result().Groups {
		if g.Key == key {
			return g
		}
	}
	f.t.Fatalf("no group %s in %v", key, f.keys())
	return Group{}
}

func m(kv ...any) map[string]any {
	out := map[string]any{}
	for i := 0; i < len(kv); i += 2 {
		out[kv[i].(string)] = kv[i+1]
	}
	return out
}

func list(ss ...string) []any {
	out := []any{}
	for _, s := range ss {
		out = append(out, s)
	}
	return out
}

func eq(t *testing.T, what string, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%s: got %#v, want %#v", what, got, want)
	}
}

func TestRoutesAndUnknownRoute(t *testing.T) {
	f := newFx(t)
	if _, err := f.store.Apply("/units/explode", m(), f.input()); !errors.Is(err, ErrNoRoute) {
		t.Fatalf("want ErrNoRoute, got %v", err)
	}
	for _, r := range []string{"/units/order", "/units/rename", "/units/merge", "/units/park", "/units/unpark", "/units/delete",
		"/units/new", "/units/ongoing", "/units/links/add", "/units/links/remove", "/units/links/rename", "/units/tasks/add",
		"/units/tasks/done", "/units/tasks/reopen", "/units/tasks/update", "/units/tasks/order", "/sessions/move", "/sessions/task"} {
		if Routes[r] == 0 || ops[r] == nil {
			t.Errorf("route %s is not wired", r)
		}
	}
	if Routes["/units/tasks/update"] != 65536 || Routes["/units/tasks/order"] != 131072 || Routes["/units/order"] != 4096 {
		t.Errorf("body limits: %v", Routes)
	}
}

// Ordering gives an auto group a file only when the owner put it above a unit;
// the groups below the last unit keep their place without a file.
func TestOrderMakesAutoGroupsAboveAUnitFilesAndCreatesDir(t *testing.T) {
	f := newFx(t)
	eq(t, "no dir yet", f.keys(), []string{"repo:a", "repo:b"})
	f.ok("/units/order", m("order", list("repo:b", "repo:a")))
	eq(t, "auto groups only: nothing to rank", f.files(), []string{})
	f.put("x", "name", "X", "priority", 1, "repos", []string{"nobody"})
	f.ok("/units/order", m("order", list("repo:b", "x", "repo:a")))
	eq(t, "files", f.files(), []string{"b.md", "x.md"})
	eq(t, "priorities", []any{f.val("b", "priority"), f.val("x", "priority")}, []any{1, 2})
	eq(t, "repos", f.val("b", "repos"), []any{"b"})
	eq(t, "name", f.val("b", "name"), "b")
	eq(t, "keys", f.keys(), []string{"b", "x", "repo:a"})
	body := f.text("b")
	if !strings.Contains(body, "# b\n") || strings.Contains(body, "{{") || strings.Contains(body, "- [ ]") {
		t.Fatalf("template not filled or empty task kept: %q", body)
	}
	if !strings.HasPrefix(body, "---\n"+fmComment+"name: b\nparents: []\npriority: 1\nstatus: active\nrepos: [b]\nkind: customer\ntags: [context-unit]\n---\n") {
		t.Fatalf("frontmatter: %q", body)
	}
}

func TestOrderRewritesPrioritiesAndLeavesUnchangedFilesAlone(t *testing.T) {
	f := newFx(t)
	f.put("x", "name", "X", "priority", 4, "repos", []string{"a"})
	f.put("y", "name", "Y", "priority", 9, "repos", []string{"b"})
	f.put("z", "name", "Z", "priority", 2)
	before := f.text("z")
	f.ok("/units/order", m("order", list("x", "y", "z")))
	eq(t, "priorities", []any{f.val("x", "priority"), f.val("y", "priority"), f.val("z", "priority")}, []any{1, 2, 3})
	f.ok("/units/order", m("order", list("x", "y", "z"))) // rewrites into the helper's format
	fi, _ := os.Stat(filepath.Join(f.dir, "x.md"))
	past := fi.ModTime().Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(f.dir, "x.md"), past, past); err != nil {
		t.Fatal(err)
	}
	f.ok("/units/order", m("order", list("x", "y", "z")))
	fi2, _ := os.Stat(filepath.Join(f.dir, "x.md"))
	if !fi2.ModTime().Equal(past) {
		t.Fatal("an unchanged unit was written again")
	}
	if f.text("z") == before {
		t.Fatal("z should now be in the helper's format")
	}
}

func TestOrderAppendsShownUnitsMissingFromList(t *testing.T) {
	f := newFx(t)
	f.put("x", "name", "X", "priority", 1, "repos", []string{"a"})
	f.put("y", "name", "Y", "priority", 2, "repos", []string{"b"})
	f.ok("/units/order", m("order", list("y")))
	eq(t, "priorities", []any{f.val("y", "priority"), f.val("x", "priority")}, []any{1, 2})
}

func TestOrderRejectsBadLists(t *testing.T) {
	f := newFx(t)
	f.put("x", "name", "X", "repos", []string{"a"})
	for _, bad := range []any{list("nope"), list("x", "x"), "x", nil, []any{1.0}, list("ambiguous"), list("../x"), list("repo:zzz"), list("repo:")} {
		if reason := f.refused("/units/order", m("order", bad)); reason == "" {
			t.Errorf("%v: empty reason", bad)
		}
	}
	if reason := f.refused("/units/order", m()); !strings.Contains(reason, "unique keys") {
		t.Errorf("missing order: %q", reason)
	}
	eq(t, "files", f.files(), []string{"x.md"})
}

func TestRenameKeepsSlugBodyAndKeyOrder(t *testing.T) {
	f := newFx(t)
	f.raw("x", "---\nname: Old\nkind: task\npriority: 3\nstatus: active\nrepos: [a]\n---\n\n# Old\n\nKeep me.\n- [ ] t\n")
	f.ok("/units/rename", m("key", "x", "name", "  New name  "))
	eq(t, "files", f.files(), []string{"x.md"})
	text := f.text("x")
	eq(t, "name", f.val("x", "name"), "New name")
	if !strings.HasSuffix(text, "\n\n# Old\n\nKeep me.\n- [ ] t\n") {
		t.Fatalf("body: %q", text)
	}
	eq(t, "key order", f.fm("x").Keys[:3], []any{"name", "kind", "priority"})
	if g := f.group("x"); len(g.Tasks) != 1 {
		t.Fatalf("tasks: %v", g.Tasks)
	}
}

func TestRenameAutoGroupBecomesFileAndRekeys(t *testing.T) {
	f := newFx(t)
	res := f.ok("/units/rename", m("key", "repo:a", "name", "Klant Één / platform"))
	eq(t, "files", f.files(), []string{"klant-een-platform.md"})
	eq(t, "repos", f.val("klant-een-platform", "repos"), []any{"a"})
	eq(t, "name", f.keys()[0], "klant-een-platform")
	eq(t, "rekeys", res.Rekeys, []Rekey{{"repo:a", "klant-een-platform"}})
	if res := f.ok("/units/rename", m("key", "klant-een-platform", "name", "Other")); len(res.Rekeys) != 0 {
		t.Fatalf("renaming a unit rekeys nothing: %v", res.Rekeys)
	}
}

func TestSlugCollisionGetsSuffixAndReservedSlugIsAvoided(t *testing.T) {
	f := newFx(t)
	f.put("foo", "name", "Foo", "priority", 1)
	f.ok("/units/rename", m("key", "repo:a", "name", "Foo"))
	f.ok("/units/rename", m("key", "repo:b", "name", "foo!"))
	eq(t, "files", f.files(), []string{"foo-2.md", "foo-3.md", "foo.md"})
	eq(t, "foo untouched", f.val("foo", "priority"), 1)

	g := newFx(t)
	g.ok("/units/rename", m("key", "repo:a", "name", "Ambiguous"))
	eq(t, "files", g.files(), []string{"ambiguous-2.md"})
}

func TestMergeMovesReposAndSessionsAndArchivesSource(t *testing.T) {
	f := newFx(t)
	f.put("src", "name", "Src", "priority", 1, "repos", []string{"a"}, "sessions", []string{"s9"})
	f.put("dst", "name", "Dst", "priority", 2, "repos", []string{"b"}, "sessions", []string{"s2"})
	res := f.ok("/units/merge", m("from", "src", "into", "dst"))
	eq(t, "dst repos", f.val("dst", "repos"), []any{"b", "a"})
	eq(t, "dst sessions", f.val("dst", "sessions"), []any{"s2", "s9"})
	eq(t, "dst status", f.val("dst", "status"), "active")
	eq(t, "src", []any{f.val("src", "status"), f.val("src", "repos"), f.val("src", "sessions")}, []any{"archived", []any{}, []any{}})
	eq(t, "files", f.files(), []string{"dst.md", "src.md"})
	eq(t, "keys", f.keys(), []string{"dst"})
	eq(t, "sessions", f.group("dst").Sessions, []string{"s3", "s1", "s2"})
	eq(t, "rekeys", res.Rekeys, []Rekey{{"src", "dst"}})
}

func TestMergeAutoGroupIntoUnitOnlyMovesRepo(t *testing.T) {
	f := newFx(t)
	f.put("dst", "name", "Dst", "repos", []string{"b"})
	res := f.ok("/units/merge", m("from", "repo:a", "into", "dst"))
	eq(t, "files", f.files(), []string{"dst.md"})
	eq(t, "repos", f.val("dst", "repos"), []any{"b", "a"})
	eq(t, "keys", f.keys(), []string{"dst"})
	eq(t, "rekeys", res.Rekeys, []Rekey{{"repo:a", "dst"}})
}

func TestMergeUnitIntoAutoGroupMaterialisesTarget(t *testing.T) {
	f := newFx(t)
	f.put("src", "name", "Src", "repos", []string{"x"})
	res := f.ok("/units/merge", m("from", "src", "into", "repo:a"))
	eq(t, "repos", f.val("a", "repos"), []any{"a", "x"})
	eq(t, "src status", f.val("src", "status"), "archived")
	eq(t, "rekeys", res.Rekeys, []Rekey{{"src", "a"}, {"repo:a", "a"}})
}

func TestMergeRejections(t *testing.T) {
	f := newFx(t)
	f.put("x", "name", "X", "repos", []string{"a"})
	f.put("p", "name", "P", "status", "parked", "sessions", []string{"s2"})
	want := []struct {
		body   map[string]any
		reason string
	}{
		{m("from", "x", "into", "x"), "itself"},
		{m("from", "x", "into", "nope"), "unknown unit"},
		{m("from", "nope", "into", "x"), "unknown unit"},
		{m("from", "x"), "unknown unit"},
		{m("from", "x", "into", "p"), "unknown unit"},
		{m("from", "x", "into", "ambiguous"), "unknown unit"},
	}
	for _, c := range want {
		if r := f.refused("/units/merge", c.body); !strings.Contains(r, c.reason) {
			t.Errorf("%v: %q, want %q", c.body, r, c.reason)
		}
	}
	f.put("c", "name", "C", "status", "archived", "sessions", []string{"s1"}) // archived with a live session is shown, but not active
	if r := f.refused("/units/merge", m("from", "x", "into", "c")); r != "the target unit is not active" {
		t.Errorf("archived target: %q", r)
	}
	eq(t, "x status", f.val("x", "status"), "active")
}

func TestPark(t *testing.T) {
	f := newFx(t)
	f.put("x", "name", "X", "repos", []string{"a"})
	f.ok("/units/park", m("key", "x"))
	eq(t, "status", f.val("x", "status"), "parked")
	eq(t, "pinned", f.val("x", "sessions"), []any{"s1"})
	// "not now": it leaves the groups, its live session stays under the parked unit
	eq(t, "keys", f.keys(), []string{"repo:b"})
	r := f.result()
	if len(r.Parked) != 1 || r.Parked[0].Key != "x" || !reflect.DeepEqual(r.Parked[0].Sessions, []string{"s1"}) {
		t.Fatalf("parked: %+v", r.Parked)
	}
}

func TestParkAutoGroupAndTemporaryIDsAreNotPinned(t *testing.T) {
	f := newFx(t)
	f.put("idle", "name", "Idle", "repos", []string{"nobody"})
	f.ok("/units/park", m("key", "idle"))
	f.ok("/units/park", m("key", "repo:b"))
	eq(t, "status", f.val("b", "status"), "parked")
	got := f.val("b", "sessions").([]any)
	sort.Slice(got, func(i, j int) bool { return got[i].(string) < got[j].(string) })
	eq(t, "pinned", got, []any{"s2", "s3"})

	g := newFx(t)
	g.live = append(g.live, Live{ID: "pid:0dbccc62239c:1181", Repo: "a", Status: session.Busy})
	g.put("u", "name", "U", "priority", 1, "repos", []string{"a"})
	g.ok("/units/park", m("key", "u"))
	eq(t, "no temporary ids", g.val("u", "sessions"), []any{"s1"})
}

func TestMoveToExistingUnitRemovesFromOthers(t *testing.T) {
	f := newFx(t)
	f.put("x", "name", "X", "priority", 1, "repos", []string{"a"})
	f.put("y", "name", "Y", "priority", 2, "sessions", []string{"s1"})
	f.put("w", "name", "W", "priority", 3, "sessions", []string{"s1", "s2"})
	f.ok("/sessions/move", m("id", "s1", "to", "x"))
	eq(t, "x", f.val("x", "sessions"), []any{"s1"})
	eq(t, "y", f.val("y", "sessions"), []any{})
	eq(t, "w", f.val("w", "sessions"), []any{"s2"})
}

// A move to an auto group is no choice to make a unit: no file, no pin; the
// session's repo puts it there once it is out of its unit.
func TestMoveToAutoGroupOfItsRepoMakesNoFile(t *testing.T) {
	f := newFx(t)
	f.put("x", "name", "X", "priority", 1, "repos", []string{"nobody"}, "sessions", []string{"s2"}, "task_sessions", map[string]string{"s2": "one"})
	eq(t, "before", f.group("x").Sessions, []string{"s2"})
	f.ok("/sessions/move", m("id", "s2", "to", "repo:b"))
	eq(t, "files", f.files(), []string{"x.md"})
	eq(t, "pin gone", f.val("x", "sessions"), []any{})
	if f.has("x", "task_sessions") {
		t.Errorf("task link stays: %v", f.unitState("x"))
	}
	eq(t, "group", f.group("repo:b").Sessions, []string{"s3", "s2"})
	eq(t, "x", f.group("x").Sessions, []string{})
	// A session that is in the group already: nothing changes.
	f.ok("/sessions/move", m("id", "s3", "to", "repo:b"))
	eq(t, "files", f.files(), []string{"x.md"})
}

func TestMoveToAutoGroupOfAnotherRepoIsRefused(t *testing.T) {
	f := newFx(t)
	r := f.refused("/sessions/move", m("id", "s1", "to", "repo:b"))
	if !strings.Contains(r, "give the group a name first to make it a context unit") {
		t.Errorf("reason: %q", r)
	}
	eq(t, "files", f.files(), []string{})
	// Naming a unit is the choice: toNew still makes a file.
	f.ok("/sessions/move", m("id", "s1", "toNew", "Mine"))
	eq(t, "files", f.files(), []string{"mine.md"})
}

func TestMoveToNewUnitGoesToBottom(t *testing.T) {
	f := newFx(t)
	f.put("x", "name", "X", "priority", 4, "repos", []string{"a"})
	f.ok("/sessions/move", m("id", "s2", "toNew", "Side project"))
	want := "---\n" + fmComment + "name: Side project\nparents: []\npriority: 5\nstatus: active\nrepos: []\nkind: customer\ntags: [context-unit]\n---\n"
	if !strings.HasPrefix(f.text("side-project"), want) {
		t.Fatalf("new unit: %q", f.text("side-project"))
	}
	eq(t, "keys", f.keys()[:2], []string{"x", "side-project"})
}

func TestMoveResolvesAmbiguousGroup(t *testing.T) {
	f := newFx(t)
	f.put("x", "name", "X", "priority", 1, "repos", []string{"a"})
	f.put("y", "name", "Y", "priority", 2, "repos", []string{"a"})
	eq(t, "before", f.keys()[0], "ambiguous")
	f.ok("/sessions/move", m("id", "s1", "to", "y"))
	for _, k := range f.keys() {
		if k == "ambiguous" {
			t.Fatal("still ambiguous")
		}
	}
	eq(t, "sessions", f.val("y", "sessions"), []any{"s1"})
}

func TestMoveRejections(t *testing.T) {
	f := newFx(t)
	f.put("x", "name", "X", "repos", []string{"a"})
	bad := []map[string]any{
		m("id", "nope", "to", "x"), m("id", "s1", "to", "nope"), m("id", "s1"), m("id", "s1", "to", "x", "toNew", "N"),
		m("to", "x"), m("id", 5.0, "to", "x"), m("id", "s1", "to", "ambiguous"), m("id", "s1", "toNew", ""),
		m("id", "s1", "toNew", "a\nb"), m("id", "s1", "toNew", strings.Repeat("x", 81)), m("id", "s1", "toNew", "a\x00b"),
		m("id", "s1", "toNew", list("n")),
	}
	for _, b := range bad {
		f.refused("/sessions/move", b)
	}
	eq(t, "files", f.files(), []string{"x.md"})
	if f.has("x", "sessions") {
		eq(t, "sessions", f.val("x", "sessions"), []any{})
	}
	if r := f.refused("/sessions/move", m("id", "s1", "to", "x", "toNew", "N")); r != "give either 'to' or 'toNew'" {
		t.Errorf("both: %q", r)
	}
	if r := f.refused("/sessions/move", m("to", "x")); r != "'id' is missing" {
		t.Errorf("no id: %q", r)
	}
}

func TestMoveWithFeedDownIsRejectedAndTemporaryIDsRefused(t *testing.T) {
	f := newFx(t)
	f.feedOK, f.live = false, nil
	if r := f.refused("/sessions/move", m("id", "s1", "toNew", "N")); r != "the feed is unreachable" {
		t.Errorf("feed down: %q", r)
	}
	eq(t, "files", f.files(), []string{})

	g := newFx(t)
	g.live = append(g.live, Live{ID: "pid:0dbccc62239c:1181", Repo: "a"})
	g.put("u", "name", "U", "priority", 1, "repos", []string{"b"})
	if r := g.refused("/sessions/move", m("id", "pid:0dbccc62239c:1181", "to", "u")); !strings.Contains(r, "not tracked") {
		t.Errorf("temporary id: %q", r)
	}
	eq(t, "sessions", g.val("u", "sessions"), []any{})
}

func TestMoveIntoParkedUnitUnparksItAtTheBottom(t *testing.T) {
	f := newFx(t)
	f.put("x", "name", "X", "priority", 1, "repos", []string{"a"})
	f.put("p", "name", "P", "priority", 2, "status", "parked", "sessions", []string{"gone"})
	f.put("y", "name", "Y", "priority", 3, "repos", []string{"b"})
	f.ok("/sessions/move", m("id", "s1", "to", "p"))
	eq(t, "status", f.val("p", "status"), "active")
	eq(t, "priority", f.val("p", "priority"), 4)
	eq(t, "sessions", f.val("p", "sessions"), []any{"gone", "s1"})
	eq(t, "keys", f.keys(), []string{"x", "y", "p"})
	eq(t, "p sessions", f.group("p").Sessions, []string{"s1"})
	eq(t, "no parked", len(f.result().Parked), 0)
}

func TestMoveToArchivedOrUnknownStillRejected(t *testing.T) {
	f := newFx(t)
	f.put("c", "name", "C", "status", "archived")
	for _, to := range []string{"c", "nope", "../c"} {
		f.refused("/sessions/move", m("id", "s1", "to", to))
	}
	eq(t, "status", f.val("c", "status"), "archived")
}

func TestBadNamesAndKeys(t *testing.T) {
	f := newFx(t)
	f.put("x", "name", "X", "repos", []string{"a"})
	for _, name := range []any{"", "   ", "a\nb", "a\rb", "tab\there", "bell\x07", strings.Repeat("x", 81), "line sep", nil, 3.0} {
		f.refused("/units/rename", m("key", "x", "name", name))
		f.refused("/units/new", m("name", name))
	}
	eq(t, "name", f.val("x", "name"), "X")
	for _, key := range []any{"../x", "../../etc/passwd", "x/../x", "/etc/passwd", "x.md", "repo:../../evil", "repo:", "", nil, 5.0, list("x"), "ambiguous", "X", "x\n"} {
		f.refused("/units/rename", m("key", key, "name", "N"))
		f.refused("/units/park", m("key", key))
		f.refused("/units/merge", m("from", key, "into", "x"))
		f.refused("/sessions/move", m("id", "s1", "to", key))
	}
	eq(t, "files", f.files(), []string{"x.md"})
	if r := f.refused("/units/rename", m("key", "x", "name", "")); r != "the name must be 1 to 80 characters" {
		t.Errorf("reason: %q", r)
	}
	if r := f.refused("/units/rename", m("key", "x", "name", "a\nb")); r != "the name must not contain newlines or control characters" {
		t.Errorf("reason: %q", r)
	}
	if r := f.refused("/units/rename", m("key", "x", "name", 3.0)); r != "the name must be text" {
		t.Errorf("reason: %q", r)
	}
	if r := f.refused("/units/rename", m("key", "repo:", "name", "N")); r != "sessions outside /workspaces cannot be grouped; move them to a unit" && r != "unknown unit" {
		t.Errorf("reason: %q", r)
	}
}

func TestTraversalInNewNamesStaysInsideUnitsDir(t *testing.T) {
	f := newFx(t)
	f.ok("/sessions/move", m("id", "s1", "toNew", "../../evil"))
	eq(t, "files", f.files(), []string{"evil.md"})
	f.ok("/units/rename", m("key", "repo:b", "name", "../../../etc/passwd"))
	eq(t, "files", f.files(), []string{"etc-passwd.md", "evil.md"})
	es, _ := os.ReadDir(f.root)
	var names []string
	for _, e := range es {
		names = append(names, e.Name())
	}
	eq(t, "root", names, []string{"unit.md", "units"})
}

func TestRepoNameWithOddCharactersAndNoTemplate(t *testing.T) {
	f := newFx(t)
	f.store.Template = filepath.Join(f.root, "missing.md")
	f.live = []Live{{ID: "s1", Repo: "..weird name"}}
	f.ok("/units/rename", m("key", "repo:..weird name", "name", "..weird name"))
	eq(t, "files", f.files(), []string{"weird-name.md"})
	if !strings.HasSuffix(f.text("weird-name"), "---\n\n# ..weird name\n\n## Open tasks\n") {
		t.Fatalf("fallback body: %q", f.text("weird-name"))
	}
}

func TestSymlinkedUnitFileIsNotFollowedOutside(t *testing.T) {
	f := newFx(t)
	f.put("other", "name", "O", "repos", []string{"zz"})
	outside := filepath.Join(f.root, "outside.md")
	if err := os.WriteFile(outside, []byte("---\nname: Out\nstatus: active\nrepos: [a]\n---\nbody\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(f.dir, "link.md")); err != nil {
		t.Fatal(err)
	}
	if r := f.refused("/units/park", m("key", "link")); r != "invalid unit name" {
		t.Errorf("reason: %q", r)
	}
	b, _ := os.ReadFile(outside)
	if strings.Contains(string(b), "parked") {
		t.Fatal("the file outside was written")
	}
}

func TestBodyPreservedExactlyOnRewrite(t *testing.T) {
	f := newFx(t)
	body := "\n# X\n\nÜmlaut  and trailing spaces  \n\n```\n---\ncode\n```\n- [ ] a\n- [x] b\n\n\n"
	f.raw("x", "---\nname: X\npriority: 8\nstatus: active\nrepos: [a]\ntags: [context-unit]\n---"+body)
	f.ok("/units/order", m("order", list("x")))
	if !strings.HasSuffix(f.text("x"), "---"+body) {
		t.Fatalf("body changed: %q", f.text("x"))
	}
	eq(t, "priority", f.val("x", "priority"), 1)
	eq(t, "tags", f.val("x", "tags"), []any{"context-unit"})
}

func TestNoTempFilesLeftBehindAndFileMode(t *testing.T) {
	f := newFx(t)
	f.put("x", "name", "X", "priority", 9, "repos", []string{"nobody"})
	f.ok("/units/order", m("order", list("repo:a", "x", "repo:b")))
	_ = filepath.WalkDir(f.dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && strings.HasPrefix(d.Name(), ".") {
			t.Fatalf("leftover %s", p)
		}
		return nil
	})
	fi, _ := os.Stat(filepath.Join(f.dir, "a", "index.md"))
	if fi.Mode().Perm() != 0o644 {
		t.Fatalf("mode %v", fi.Mode())
	}
}

func TestUnpark(t *testing.T) {
	f := newFx(t)
	f.put("x", "name", "X", "priority", 1, "repos", []string{"a"})
	f.put("idle", "name", "Idle", "priority", 2, "repos", []string{"nobody"})
	f.put("y", "name", "Y", "priority", 3, "repos", []string{"b"})
	f.ok("/units/park", m("key", "idle"))
	r := f.result()
	if len(r.Parked) != 1 || r.Parked[0].Key != "idle" {
		t.Fatalf("parked: %+v", r.Parked)
	}
	f.ok("/units/unpark", m("key", "idle"))
	eq(t, "status", f.val("idle", "status"), "active")
	eq(t, "priority", f.val("idle", "priority"), 4)
	eq(t, "keys", f.keys(), []string{"x", "y", "idle"})
}

func TestUnparkRejections(t *testing.T) {
	f := newFx(t)
	f.put("x", "name", "X", "repos", []string{"a"})
	f.put("c", "name", "C", "status", "archived")
	for _, key := range []any{"x", "c", "nope", "../x", "repo:a", "", nil, 3.0} {
		if r := f.refused("/units/unpark", m("key", key)); r != "unknown parked unit" {
			t.Errorf("%v: %q", key, r)
		}
	}
	eq(t, "archived", f.val("c", "status"), "archived")
}

func TestNewUnitCreatedAtBottomAndShownWhileEmpty(t *testing.T) {
	f := newFx(t)
	f.put("x", "name", "X", "priority", 3, "repos", []string{"a"})
	f.ok("/units/new", m("name", "  Presales ACME "))
	eq(t, "files", f.files(), []string{"presales-acme.md", "x.md"})
	want := "---\n" + fmComment + "name: Presales ACME\nparents: []\npriority: 4\nstatus: active\nrepos: []\nkind: customer\ntags: [context-unit]\n---\n\n# Presales ACME\n"
	if !strings.HasPrefix(f.text("presales-acme"), want) {
		t.Fatalf("new unit: %q", f.text("presales-acme"))
	}
	eq(t, "keys", f.keys(), []string{"x", "presales-acme", "repo:b"})
	f.ok("/sessions/move", m("id", "s2", "to", "presales-acme")) // a session can be moved into the empty unit
}

func TestNewUnitSlugCollision(t *testing.T) {
	f := newFx(t)
	f.ok("/units/new", m("name", "Foo"))
	f.ok("/units/new", m("name", "Foo"))
	eq(t, "files", f.files(), []string{"foo-2.md", "foo.md"})
	eq(t, "priorities", []any{f.val("foo", "priority"), f.val("foo-2", "priority")}, []any{1, 2})
}

func TestDeleteRemovesTheFileAndSessionsFallBack(t *testing.T) {
	f := newFx(t)
	f.put("keep", "name", "Keep", "priority", 1, "repos", []string{"other"})
	f.put("gone", "name", "Gone", "priority", 2, "repos", []string{"a"})
	f.put("quiet", "name", "Quiet", "priority", 3, "repos", []string{"nobody"})
	f.ok("/units/delete", m("key", "quiet"))
	// The sessions of a unit are ended or moved first.
	r := f.refused("/units/delete", m("key", "gone"))
	if r != "this context unit has running sessions: end them or move them to another unit first" {
		t.Errorf("reason: %q", r)
	}
	f.ok("/sessions/move", m("id", "s1", "to", "keep"))
	f.ok("/units/delete", m("key", "gone"))
	eq(t, "files", f.files(), []string{"keep.md"})
	eq(t, "keys", f.keys(), []string{"keep", "repo:b"})
	for _, key := range []any{"repo:a", "ambiguous", "nope", "../keep", nil, 5.0} {
		f.refused("/units/delete", m("key", key))
	}
	eq(t, "files", f.files(), []string{"keep.md"})
}

func TestMergeIsAllowedForAUnitWithSessions(t *testing.T) {
	f := newFx(t)
	f.put("src", "name", "Src", "priority", 1, "repos", []string{"a"})
	f.put("dst", "name", "Dst", "priority", 2, "repos", []string{"zz"})
	if r := f.refused("/units/delete", m("key", "src")); !strings.Contains(r, "has running sessions") {
		t.Errorf("%q", r)
	}
	eq(t, "files", f.files(), []string{"dst.md", "src.md"})
	f.ok("/units/merge", m("from", "src", "into", "dst"))
	eq(t, "moved", f.group("dst").Sessions, []string{"s1"})
}

func TestMergeAutoGroupDropsItsStateEntry(t *testing.T) {
	f := newFx(t)
	if _, _, err := f.store.PrepareStart(f.input(), "repo:a", nil, &Launch{Folders: []string{"/workspaces/a"}, Flags: []string{}}); err != nil {
		t.Fatal(err)
	}
	f.put("dst", "name", "Dst", "repos", []string{"b"})
	f.ok("/units/merge", m("from", "repo:a", "into", "dst"))
	if f.store.LaunchOf("repo:a") != nil {
		t.Error("the merged group keeps a state entry")
	}
}

func TestOngoing(t *testing.T) {
	f := newFx(t)
	f.put("x", "name", "X", "priority", 1, "repos", []string{"a"})
	f.put("y", "name", "Y", "priority", 2, "repos", []string{"b"})
	f.ok("/units/ongoing", m("key", "x", "ongoing", true))
	eq(t, "ongoing", f.val("x", "ongoing"), true)
	g := f.result().Groups
	if g[0].Key != "x" || g[0].Priority != nil || g[1].Key != "y" || *g[1].Priority != 1 {
		t.Fatalf("groups: %+v", g)
	}
	f.ok("/units/ongoing", m("key", "x", "ongoing", false))
	if f.has("x", "ongoing") {
		t.Fatal("ongoing key stays")
	}
	eq(t, "priority", f.val("x", "priority"), 3) // back at the bottom
	eq(t, "keys", f.keys()[:2], []string{"y", "x"})
	for _, bad := range []map[string]any{m("key", "x", "ongoing", "yes"), m("key", "x"), m("key", "nope", "ongoing", true)} {
		f.refused("/units/ongoing", bad)
	}
	// ongoing keeps its place on top when reordering
	f.ok("/units/ongoing", m("key", "x", "ongoing", true))
	f.ok("/units/order", m("order", list("x", "y")))
	g = f.result().Groups
	if g[0].Key != "x" || g[0].Priority != nil || *g[1].Priority != 1 {
		t.Fatalf("after order: %+v", g)
	}
}

func TestStoredTemporarySessionIDsAreCleanedOnTheNextWrite(t *testing.T) {
	f := newFx(t)
	f.put("u", "name", "U", "priority", 1, "repos", []string{"a"})
	f.put("v", "name", "V", "priority", 2, "repos", []string{"zz"})
	if err := os.MkdirAll(filepath.Dir(f.store.StatePath), 0o700); err != nil {
		t.Fatal(err)
	}
	raw := `{"version": 1, "units": {"u": {"sessions": ["keep-me", "pid:192e7502c3e4:1180", "tty:/dev/ttys004"]}}}`
	if err := os.WriteFile(f.store.StatePath, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	eq(t, "read", f.val("u", "sessions"), []any{"keep-me"}) // never read as a session
	f.ok("/units/rename", m("key", "v", "name", "V2"))      // any write cleans the state
	b, _ := os.ReadFile(f.store.StatePath)
	if strings.Contains(string(b), "pid:") || strings.Contains(string(b), "tty:") {
		t.Fatalf("state: %s", b)
	}
}

func TestWrittenFrontmatterStartsWithTheCockpitCommentAndHandWrittenGetsIt(t *testing.T) {
	f := newFx(t)
	f.raw("x", "---\nname: X   # shown\nkind: task\npriority: 5\nstatus: active\nrepos: [a]\ntags:\n  - context-unit\n---\nbody\n")
	f.ok("/units/order", m("order", list("x")))
	want := "---\n" + fmComment + "name: X\nkind: task\npriority: 1\nstatus: active\nrepos: [a]\ntags: [context-unit]\n---\nbody\n"
	if f.text("x") != want {
		t.Fatalf("got %q\nwant %q", f.text("x"), want)
	}
}

func TestUnknownKeysAndLaunchSurviveInOrder(t *testing.T) {
	f := newFx(t)
	f.raw("x", "---\nname: X\nzeta: 1\nlaunch:\n  folders: [/workspaces/x]\n  flags: [--yolo]\nkind: task\nrepos: [a]\nextra: {a: [1, 2], b: 'yes'}\n---\n")
	f.ok("/units/rename", m("key", "x", "name", "Y: z"))
	want := "---\n" + fmComment + "name: 'Y: z'\nzeta: 1\nlaunch:\n  folders: [/workspaces/x]\n  flags: [--yolo]\nkind: task\nrepos: [a]\nextra:\n  a: [1, 2]\n  b: 'yes'\n---\n"
	if f.text("x") != want {
		t.Fatalf("got %q\nwant %q", f.text("x"), want)
	}
}

// --- links ---------------------------------------------------------------------

const slack = "https://acme.slack.com/archives/"

func (f *fx) addLink(kv ...any) error {
	body := m("key", "x", "url", "https://example.com/a")
	for i := 0; i < len(kv); i += 2 {
		body[kv[i].(string)] = kv[i+1]
	}
	return f.do("/units/links/add", body)
}

func (f *fx) links(slug string) []any {
	f.t.Helper()
	if f.has(slug, "links") {
		f.t.Fatalf("%s has links in its frontmatter", slug)
	}
	u, err := Parse(slug, f.text(slug))
	if err != nil {
		f.t.Fatal(err)
	}
	out := []any{}
	for _, l := range u.Links {
		out = append(out, link(l.URL, l.Label, l.Kind))
	}
	return out
}

func link(url, label, kind string) any {
	return map[string]any{"url": url, "label": label, "kind": kind}
}

func TestLinkKindsAndDefaultLabels(t *testing.T) {
	const gh, gl, gls = "https://github.com/", "https://gitlab.com/", "https://gitlab.example.net/"
	cases := []struct{ url, kind, label string }{
		{slack + "C0123ABCDEF", "slack-channel", "Slack channel"},
		{slack + "C0123ABCDEF/", "slack-channel", "Slack channel"},
		{slack + "D0123ABCDEF", "slack-dm", "Slack DM"},
		{slack + "G0123ABCDEF", "slack-group", "Slack group DM"},
		{slack + "C0123ABCDEF/p1733650000123456", "slack-thread", "Slack thread"},
		{slack + "D0123ABCDEF/p1733650000123456", "slack-thread", "Slack thread"},
		{slack + "C0123ABCDEF/p1733650000123456?thread_ts=1733640000.123456&cid=C0123ABCDEF", "slack-thread", "Slack thread"},
		{"https://my-team.slack.com/archives/C0123ABCDEF?foo=bar#x", "slack-channel", "Slack channel"},
		{"https://Example.COM/some/path?q=1", "link", "example.com"},
		{"https://example.com:8443/a", "link", "example.com"},
		{"https://acme.slack.com/team/U0123ABCDEF", "link", "acme.slack.com"},
		{"https://acme.slack.com/archives/X0123ABCDEF", "link", "acme.slack.com"},
		{"https://evil.example/archives/C0123ABCDEF", "link", "evil.example"},
		{"https://slack.com.evil.example/archives/C0123ABCDEF", "link", "slack.com.evil.example"},
		{"https://app.slack.com/client/T01/C0123ABCDEF", "link", "app.slack.com"},
		{gh + "acme/widgets", "github-repo", "acme/widgets"},
		{gh + "acme/widgets.git", "github-repo", "acme/widgets"},
		{gh + "acme/widgets/tree/main/src", "github-repo", "acme/widgets"},
		{gh + "acme/widgets/pull/42", "github-pr", "widgets#42"},
		{gh + "acme/widgets/pull/42/files?x=1#y", "github-pr", "widgets#42"},
		{gh + "acme/widgets/issues/7", "github-issue", "widgets#7"},
		{gh + "acme/widgets/issues/new", "github-repo", "acme/widgets"},
		{gh + "acme/widgets/pull/x", "github-repo", "acme/widgets"},
		{gh + "acme", "link", "github.com"},
		{gh + "settings/profile", "link", "github.com"},
		{gh + "orgs/acme/people", "link", "github.com"},
		{gh + "ac%20me/widgets", "link", "github.com"},
		{"https://Github.COM/a/b/pull/1", "github-pr", "b#1"},
		{gl + "group/project", "gitlab-repo", "project"},
		{gl + "group/project.git", "gitlab-repo", "project"},
		{gl + "group/project?ref=main#readme", "gitlab-repo", "project"},
		{gl + "group/project/-/tree/main/src", "gitlab-repo", "project"},
		{gl + "group/project/-/merge_requests", "gitlab-repo", "project"},
		{gl + "group/project/-/merge_requests/12", "gitlab-mr", "project!12"},
		{gl + "group/project/-/merge_requests/12/diffs?view=inline#note_1", "gitlab-mr", "project!12"},
		{gl + "group/project/-/issues/3#note_9", "gitlab-issue", "project#3"},
		{gl + "group/project/-/issues/new", "gitlab-repo", "project"},
		{gl + "g1/g2/g3/project", "gitlab-repo", "project"},
		{gl + "g1/g2/g3/project/-/merge_requests/5", "gitlab-mr", "project!5"},
		{gls + "team/app", "gitlab-repo", "app"},
		{gls + "mce/team/infra/-/merge_requests/101", "gitlab-mr", "infra!101"},
		{"https://gitlab.internal/a/b", "link", "gitlab.internal"},
		{gl + "group", "link", "gitlab.com"},
		{gl, "link", "gitlab.com"},
		{gl + "-/profile", "link", "gitlab.com"},
		{"https://github.com.evil.example/acme/widgets", "link", "github.com.evil.example"},
		{"https://notgithub.com/acme/widgets", "link", "notgithub.com"},
		{"https://www.github.com/acme/widgets", "link", "www.github.com"},
		{"https://evil.example/github.com/acme/widgets", "link", "evil.example"},
		{"https://notgitlab.example/group/project", "link", "notgitlab.example"},
		{"https://gitlab-clone.example.com/group/project", "link", "gitlab-clone.example.com"},
		{"https://GitLab.com/a/b", "gitlab-repo", "b"},
		{"https://gitlab.com.evil.example/g/p", "gitlab-repo", "p"}, // an accepted limit: any `gitlab` label counts
	}
	for _, c := range cases {
		f := newFx(t)
		f.put("x", "name", "X", "repos", []string{"a"})
		if err := f.addLink("url", c.url); err != nil {
			t.Errorf("%s: %v", c.url, err)
			continue
		}
		eq(t, c.url, f.links("x"), []any{link(c.url, c.label, c.kind)})
	}
}

func TestLinkWithALabelAndSurroundingWhitespace(t *testing.T) {
	f := newFx(t)
	f.put("x", "name", "X", "repos", []string{"a"})
	f.ok("/units/links/add", m("key", "x", "url", "  https://example.com/a\n", "label", "  Runbook "))
	eq(t, "links", f.links("x"), []any{link("https://example.com/a", "Runbook", "link")})
	for i, blank := range []any{nil, "", "   "} {
		if err := f.addLink("url", "https://example.com/b"+string(rune('0'+i)), "label", blank); err != nil {
			t.Fatal(err)
		}
	}
	if got := f.links("x"); len(got) != 4 || got[1].(map[string]any)["label"] != "example.com" || got[3].(map[string]any)["label"] != "example.com" {
		t.Fatalf("links: %v", got)
	}
	// a typed label wins over a derived one; blank: derived
	f.ok("/units/links/add", m("key", "x", "url", "https://github.com/acme/widgets/pull/42", "label", "The big PR"))
	f.ok("/units/links/add", m("key", "x", "url", "https://github.com/acme/other/issues/2", "label", "   "))
	got := f.links("x")
	eq(t, "labels", []any{got[4].(map[string]any)["label"], got[5].(map[string]any)["label"]}, []any{"The big PR", "other#2"})
}

func TestLinkRejectedInputsChangeNothing(t *testing.T) {
	f := newFx(t)
	f.put("x", "name", "X", "repos", []string{"a"})
	before := f.text("x")
	bad := []any{
		"http://example.com/a", "HTTP://example.com", "javascript:alert(1)", "data:text/html,<b>x</b>", "file:///etc/passwd",
		"ftp://example.com", "//example.com/a", "example.com/a", "https:/example.com", "https:example.com", "https://",
		"https:///a", "https://user:pw@example.com/a", "https://slack.com@evil.example/a", "https://exa mple.com/a",
		"https://example.com/a b", "https://example.com/a\nb", "https://example.com/a\rb", "https://example.com/a\tb",
		"https://example.com/a\x00b", "https://example.com/a\x1bb", "https://example.com/a\x7fb", "https://example.com/ x",
		"https://example.com/é", "https://éxample.com", "https://example.com/\"onclick=", "https://example.com/<script>",
		"https://example.com/a\\b", "https://example.com/`x`", "https://exa_mple.com/a", "https://example.com:99999/a",
		"https://example.com:abc/a", "https://-example.com/", "https://[::1]/a", "https://example.com/" + strings.Repeat("a", 1981),
		"", "   ", nil, 5.0, list("https://example.com"), map[string]any{"url": "https://example.com"},
	}
	for _, u := range bad {
		if r := f.refused("/units/links/add", m("key", "x", "url", u)); r == "" {
			t.Errorf("%v: no reason", u)
		}
	}
	if f.text("x") != before {
		t.Fatal("a rejected link changed the file")
	}
	eq(t, "files", f.files(), []string{"x.md"})
	if r := f.refused("/units/links/add", m("key", "x", "url", "http://example.com")); r != "the link must start with https://" {
		t.Errorf("reason: %q", r)
	}
	if r := f.refused("/units/links/add", m("key", "x", "url", "https://user:pw@example.com/a")); r != "that is not a valid link" {
		t.Errorf("reason: %q", r)
	}
}

func TestLinkURLLengthLimitIs2000AndLabelsAreChecked(t *testing.T) {
	f := newFx(t)
	f.put("x", "name", "X", "repos", []string{"a"})
	ok := "https://example.com/" + strings.Repeat("a", 1980)
	if err := f.addLink("url", ok); err != nil {
		t.Fatal(err)
	}
	f.refused("/units/links/add", m("key", "x", "url", ok+"a"))
	for _, label := range []any{strings.Repeat("x", 81), "a\nb", "a\x00b", "a b", 5.0, list("a"), true} {
		r := f.refused("/units/links/add", m("key", "x", "url", "https://example.com/l", "label", label))
		if !strings.Contains(r, "label") {
			t.Errorf("%v: %q", label, r)
		}
	}
	eq(t, "count", len(f.links("x")), 1)
}

func TestDuplicateLinkAndTheCap(t *testing.T) {
	f := newFx(t)
	f.put("x", "name", "X", "repos", []string{"a"})
	f.ok("/units/links/add", m("key", "x", "url", "https://example.com/a"))
	if r := f.refused("/units/links/add", m("key", "x", "url", "https://example.com/a")); r != "that link is already on this unit" {
		t.Errorf("dup: %q", r)
	}
	for i := 0; i < 49; i++ {
		if err := f.addLink("url", "https://example.com/n"+strings.Repeat("a", i)); err != nil {
			t.Fatal(err)
		}
	}
	eq(t, "count", len(f.links("x")), 50)
	if r := f.refused("/units/links/add", m("key", "x", "url", "https://example.com/one-more")); r != "a unit can have at most 50 links" {
		t.Errorf("cap: %q", r)
	}
}

func TestAddLinkToAutoGroupNewAndParkedUnits(t *testing.T) {
	f := newFx(t)
	if r := f.refused("/units/links/add", m("key", "repo:a", "url", slack+"C0123ABCDEF")); !strings.Contains(r, "rename or merge") {
		t.Errorf("auto group: %q", r)
	}
	eq(t, "no file", f.files(), []string{})
	f.ok("/units/rename", m("key", "repo:a", "name", "a"))
	f.ok("/units/links/add", m("key", "a", "url", slack+"C0123ABCDEF", "label", "#team"))
	eq(t, "files", f.files(), []string{"a.md"})
	eq(t, "repos", f.val("a", "repos"), []any{"a"})
	eq(t, "links", f.links("a"), []any{link(slack+"C0123ABCDEF", "#team", "slack-channel")})
	eq(t, "keys", f.keys(), []string{"a", "repo:b"})

	f.ok("/units/new", m("name", "Presales"))
	f.ok("/units/links/add", m("key", "presales", "url", slack+"D0123ABCDEF"))

	f.put("x", "name", "X", "repos", []string{"nobody"})
	f.ok("/units/park", m("key", "x"))
	f.refused("/units/links/add", m("key", "x", "url", "https://example.com/a")) // not on the page: unpark it first
	f.ok("/units/unpark", m("key", "x"))
	f.ok("/units/links/add", m("key", "x", "url", "https://example.com/a"))

	for _, key := range []any{"nope", "../x", "ambiguous", "", nil, 5.0, list("x"), "repo:", "repo:zzz"} {
		f.refused("/units/links/add", m("key", key, "url", "https://example.com/z"))
	}
}

func TestRenameAndRemoveALink(t *testing.T) {
	f := newFx(t)
	f.put("x", "name", "X", "repos", []string{"a"})
	for _, i := range []string{"1", "2", "3"} {
		f.ok("/units/links/add", m("key", "x", "url", "https://example.com/"+i))
	}
	f.ok("/units/links/rename", m("key", "x", "url", "https://example.com/1", "label", "  One  "))
	eq(t, "label", f.links("x")[0].(map[string]any)["label"], "One")
	f.ok("/units/links/remove", m("key", "x", "url", " https://example.com/2 "))
	eq(t, "urls", []any{f.links("x")[0].(map[string]any)["url"], f.links("x")[1].(map[string]any)["url"]},
		[]any{"https://example.com/1", "https://example.com/3"})
	if r := f.refused("/units/links/remove", m("key", "x", "url", "https://example.com/2")); r != "no such link" {
		t.Errorf("gone: %q", r)
	}
	f.ok("/units/links/remove", m("key", "x", "url", "https://example.com/1"))
	f.ok("/units/links/remove", m("key", "x", "url", "https://example.com/3"))
	eq(t, "links", f.links("x"), []any{})
	if !strings.HasSuffix(f.text("x"), "\n## References\n\n") {
		t.Fatalf("the heading stays: %q", f.text("x"))
	}
}

func TestLinkRenameAndRemoveRejections(t *testing.T) {
	f := newFx(t)
	f.put("x", "name", "X", "repos", []string{"a"})
	f.ok("/units/links/add", m("key", "x", "url", "https://example.com/1", "label", "One"))
	before := f.text("x")
	u := "https://example.com/1"
	for _, body := range []map[string]any{
		m("key", "x", "url", "https://example.com/zzz", "label", "L"), m("key", "nope", "url", u, "label", "L"),
		m("key", "repo:b", "url", u, "label", "L"), m("key", "x", "url", u, "label", ""),
		m("key", "x", "url", u, "label", strings.Repeat("x", 81)), m("key", "x", "url", u),
		m("key", "x", "url", u, "label", "a\nb"), m("key", "x", "label", "L"), m("key", "x", "url", 5.0, "label", "L"),
		m("key", 5.0, "url", u, "label", "L"), m("key", "../x", "url", u, "label", "L"),
	} {
		f.refused("/units/links/rename", body)
	}
	for _, body := range []map[string]any{
		m("key", "x", "url", "https://example.com/zzz"), m("key", "repo:b", "url", u), m("key", "nope", "url", "x"),
		m("key", "x"), m("key", nil, "url", nil), m("key", "x", "url", list("u")),
	} {
		f.refused("/units/links/remove", body)
	}
	if f.text("x") != before {
		t.Fatal("a rejected change wrote the file")
	}
	eq(t, "files", f.files(), []string{"x.md"})
}

func TestLinksSurviveOtherRewrites(t *testing.T) {
	f := newFx(t)
	f.put("x", "name", "X", "priority", 3, "repos", []string{"a"})
	url := slack + "C0123ABCDEF/p1733650000123456?thread_ts=1733640000.123456&cid=C0123ABCDEF"
	f.ok("/units/links/add", m("key", "x", "url", url, "label", "Thread: 'quotes', colon: yes"))
	f.ok("/units/links/add", m("key", "x", "url", "https://example.com/runbook#top", "label", "Runbook"))
	want := []any{link(url, "Thread: 'quotes', colon: yes", "slack-thread"), link("https://example.com/runbook#top", "Runbook", "link")}
	eq(t, "links", f.links("x"), want)
	text := f.text("x")
	f.ok("/units/order", m("order", list("x")))
	f.ok("/units/rename", m("key", "x", "name", "Y"))
	eq(t, "links after", f.links("x"), want)
	f.ok("/units/park", m("key", "x"))
	eq(t, "links after park", f.links("x"), want)
	if strings.SplitN(text, "---\n", 3)[2] != strings.SplitN(f.text("x"), "---\n", 3)[2] {
		t.Fatal("body changed")
	}
}

// --- tasks ---------------------------------------------------------------------

func taskText(f *fx, slug string) string {
	f.t.Helper()
	return strings.SplitN(f.text(slug), "---\n", 3)[2]
}

func TestTaskAddGoesToEndOfOpenTasks(t *testing.T) {
	f := newFx(t)
	f.raw("x", "---\nname: X\nstatus: active\nrepos: [a]\n---\n\n# X\n\n## Open tasks\n\n- [ ] first\n\n## References\n\nnotes\n")
	f.ok("/units/tasks/add", m("key", "x", "text", "(Jan) Send list (due 2026-12-15)"))
	want := "\n# X\n\n## Open tasks\n\n- [ ] first\n- [ ] (Jan) Send list (due 2026-12-15)\n\n## References\n\nnotes\n"
	if got := taskText(f, "x"); got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
	if g := f.group("x"); g.Tasks[1].Owner != "Jan" {
		t.Fatalf("tasks: %+v", g.Tasks)
	}
}

func TestTaskAddToEmptySectionAndMissingSection(t *testing.T) {
	f := newFx(t)
	f.raw("x", "---\nname: X\nstatus: active\nrepos: [a]\n---\n\n## Open tasks\n\n## References\n")
	f.raw("y", "---\nname: Y\nstatus: active\nrepos: [b]\n---\n\n# Y\n")
	f.ok("/units/tasks/add", m("key", "x", "text", "one"))
	f.ok("/units/tasks/add", m("key", "y", "text", "two"))
	if !strings.HasSuffix(f.text("x"), "## Open tasks\n\n- [ ] one\n\n## References\n") {
		t.Fatalf("x: %q", f.text("x"))
	}
	if !strings.HasSuffix(f.text("y"), "# Y\n\n## Open tasks\n\n- [ ] two\n") {
		t.Fatalf("y: %q", f.text("y"))
	}
}

func TestTaskAddRejectsBadInput(t *testing.T) {
	f := newFx(t)
	f.put("x", "name", "X", "repos", []string{"a"})
	before := f.text("x")
	for _, bad := range []any{"", "a\nb", strings.Repeat("x", 301), "Send (due 2026-13-40)", "(Jan)", nil, 5.0} {
		if r := f.refused("/units/tasks/add", m("key", "x", "text", bad)); r == "" {
			t.Errorf("%v: no reason", bad)
		}
	}
	f.refused("/units/tasks/add", m("key", "repo:zzz", "text", "t"))
	f.refused("/units/tasks/add", m("key", "repo:a", "text", "t"))
	eq(t, "no file made", f.files(), []string{"x.md"})
	if f.text("x") != before {
		t.Fatal("file changed")
	}
	for text, want := range map[string]string{
		"Send (due 2026-13-40)": "write the deadline as (due YYYY-MM-DD)",
		"(Jan)":                 "the task needs a description",
		"a\nb":                  "the task must not contain newlines or control characters",
		"":                      "the task must be 1 to 300 characters",
	} {
		if r := f.refused("/units/tasks/add", m("key", "x", "text", text)); r != want {
			t.Errorf("%q: %q, want %q", text, r, want)
		}
	}
	if r := f.refused("/units/tasks/add", m("key", "repo:b", "text", "t")); r != "tasks belong to a context unit; rename or merge this group first" {
		t.Errorf("auto: %q", r)
	}
}

func TestTaskAddFromFields(t *testing.T) {
	f := newFx(t)
	f.put("x", "name", "X", "repos", []string{"a"})
	f.ok("/units/tasks/add", m("key", "x", "text", "Send list", "owner", "Jan", "due", "2026-12-15"))
	if !strings.Contains(f.text("x"), "- [ ] (Jan) Send list (due 2026-12-15)\n") {
		t.Fatal(f.text("x"))
	}
	f.ok("/units/tasks/add", m("key", "x", "text", "Mine", "owner", "me"))
	if !strings.Contains(f.text("x"), "- [ ] Mine\n") {
		t.Fatal(f.text("x"))
	}
	f.ok("/units/tasks/add", m("key", "x", "text", "Complete setup", "waiting", "Sam"))
	if !strings.Contains(f.text("x"), "- [ ] Complete setup (waiting on Sam)\n") {
		t.Fatal(f.text("x"))
	}
	for _, bad := range []map[string]any{
		{"owner": "J(an)"}, {"due": "15-12-2026"}, {"due": 5.0}, {"text": "(Piet) x", "owner": "Jan"}, {"waiting": "a(b"},
	} {
		body := m("key", "x", "text", "t")
		for k, v := range bad {
			body[k] = v
		}
		f.refused("/units/tasks/add", body)
	}
	if r := f.refused("/units/tasks/add", m("key", "x", "text", "t", "owner", "Jan", "waiting", "Sam", "due", "2026-1-1")); r != "the deadline must be a date (YYYY-MM-DD)" {
		t.Errorf("date: %q", r)
	}
	if r := f.refused("/units/tasks/add", m("key", "x", "text", "(Piet) x", "owner", "Jan")); r != "give owner, waiting on and deadline either in the fields or in the text, not both" {
		t.Errorf("both: %q", r)
	}
}

func TestTaskDoneTicksTheLineAndRefusesAChangedLine(t *testing.T) {
	f := newFx(t)
	f.raw("x", "---\nname: X\nstatus: active\nrepos: [a]\n---\n\n## Open tasks\n\n- [ ] a\n- [ ] b\n")
	tk := f.group("x").Tasks[1]
	f.ok("/units/tasks/done", m("key", "x", "line", float64(tk.Line), "raw", tk.Raw))
	if !strings.HasSuffix(f.text("x"), "- [ ] a\n- [x] b\n") {
		t.Fatal(f.text("x"))
	}
	f.raw("y", "---\nname: Y\nstatus: active\nrepos: [b]\n---\n\n- [ ] other\n")
	for _, body := range []map[string]any{
		{"line": float64(tk.Line), "raw": tk.Raw}, {"line": 99.0, "raw": "a"}, {"line": "1", "raw": "a"}, {"line": 1.5, "raw": "a"},
		{"line": -1.0, "raw": "a"},
	} {
		b := m("key", "y")
		for k, v := range body {
			b[k] = v
		}
		if r := f.refused("/units/tasks/done", b); r != "this task changed in the file; the page now shows the current list" {
			t.Errorf("%v: %q", body, r)
		}
	}
	if !strings.HasSuffix(f.text("y"), "- [ ] other\n") {
		t.Fatal("y changed")
	}
}

const orderUnit = "---\nname: X\nstatus: active\nrepos: [a]\n---\n\n## Open tasks\n\n- [ ] a\n- [x] done\n- [ ] b\n- [ ] c\n\nText\n"

func refs(f *fx, slug string, texts ...string) []any {
	f.t.Helper()
	by := map[string]Task{}
	for _, tk := range f.group(slug).Tasks {
		by[tk.Text] = tk.Task
	}
	out := []any{}
	for _, tx := range texts {
		out = append(out, map[string]any{"line": float64(by[tx].Line), "raw": by[tx].Raw})
	}
	return out
}

func TestTaskOrderRewritesOpenLinesOnly(t *testing.T) {
	f := newFx(t)
	f.raw("x", orderUnit)
	f.ok("/units/tasks/order", m("key", "x", "order", refs(f, "x", "c", "a", "b")))
	if !strings.HasSuffix(f.text("x"), "- [ ] c\n- [x] done\n- [ ] a\n- [ ] b\n\nText\n") {
		t.Fatal(f.text("x"))
	}
}

func TestTaskOrderRefusesAStaleOrPartialList(t *testing.T) {
	f := newFx(t)
	f.raw("x", orderUnit)
	full := refs(f, "x", "a", "b", "c")
	stale := append([]any{map[string]any{"line": full[0].(map[string]any)["line"], "raw": "stale"}}, full[1:]...)
	for _, bad := range []any{full[:2], append(append([]any{}, full...), full[0]), []any{full[0], full[0], full[2]}, stale, "x", nil} {
		if r := f.refused("/units/tasks/order", m("key", "x", "order", bad)); r != "the task list changed; the page now shows the current list" {
			t.Errorf("%v: %q", bad, r)
		}
	}
	if f.text("x") != orderUnit {
		t.Fatal("file changed")
	}
}

func TestTaskUpdateFromThePage(t *testing.T) {
	f := newFx(t)
	f.raw("x", orderUnit)
	a, b := refs(f, "x", "a")[0].(map[string]any), refs(f, "x", "b")[0].(map[string]any)
	f.ok("/units/tasks/update", m("key", "x", "changes", []any{
		m("line", a["line"], "raw", "a", "action", "edit", "task", m("text", "a2", "owner", "", "waiting", "Sam", "due", "2026-12-20")),
		m("line", b["line"], "raw", "b", "action", "remove"),
	}))
	if !strings.HasSuffix(f.text("x"), "- [ ] a2 (waiting on Sam) (due 2026-12-20)\n- [x] done\n- [ ] c\n\nText\n") {
		t.Fatal(f.text("x"))
	}
	f.refused("/units/tasks/update", m("key", "repo:b", "changes", []any{}))
}

const updateUnit = "---\nname: A\nstatus: active\nrepos: [a]\n---\n\n## Open tasks\n\n" +
	"- [ ] Check if Sam replied (due 2026-12-09)\n- [ ] Complete the AWS account setup, waiting for Sam\n- [ ] Duplicate\n- [ ] Keep me\n\n## References\n"

func TestTaskUpdateAppliesAllChangesAndIsAllOrNothing(t *testing.T) {
	f := newFx(t)
	f.raw("a", updateUnit)
	ref := func(text string) (any, any) {
		r := refs(f, "a", text)[0].(map[string]any)
		return r["line"], r["raw"]
	}
	l1, r1 := ref("Check if Sam replied")
	l2, r2 := ref("Complete the AWS account setup, waiting for Sam")
	l3, r3 := ref("Duplicate")
	good := []any{
		m("line", l1, "raw", r1, "action", "done"),
		m("line", l2, "raw", r2, "action", "edit", "task", m("text", "Complete the AWS account setup", "waiting", "Sam")),
		m("line", l3, "raw", r3, "action", "remove"),
	}
	ok := m("line", l1, "raw", r1, "action", "done")
	for _, bad := range []map[string]any{
		m("line", l2, "raw", "stale", "action", "done"), m("line", l2, "raw", r2, "action", "explode"),
		m("line", l2, "raw", r2, "action", "edit", "task", "a\nb"), m("line", l1, "raw", r1, "action", "remove"),
		m("line", 0.0, "raw", "x", "action", "done"),
	} {
		r := f.refused("/units/tasks/update", m("key", "a", "changes", []any{ok, bad}))
		if !strings.HasPrefix(r, "change 2") {
			t.Errorf("%v: %q", bad, r)
		}
	}
	big := make([]any, 51)
	for i := range big {
		big[i] = ok
	}
	for _, changes := range []any{[]any{}, "x", big} {
		if r := f.refused("/units/tasks/update", m("key", "a", "changes", changes)); r != "'changes' must be a list of 1 to 50 changes" {
			t.Errorf("%v: %q", changes, r)
		}
	}
	if f.text("a") != updateUnit {
		t.Fatal("a refused update changed the file")
	}
	f.ok("/units/tasks/update", m("key", "a", "changes", good))
	want := "## Open tasks\n\n- [x] Check if Sam replied (due 2026-12-09)\n- [ ] Complete the AWS account setup (waiting on Sam)\n- [ ] Keep me\n\n## References\n"
	if !strings.HasSuffix(f.text("a"), want) {
		t.Fatal(f.text("a"))
	}
}

func TestTaskCap(t *testing.T) {
	f := newFx(t)
	var b strings.Builder
	b.WriteString("---\nname: X\nstatus: active\nrepos: [a]\n---\n\n## Open tasks\n\n")
	for i := 0; i < MaxTasks; i++ {
		b.WriteString("- [ ] t\n")
	}
	f.raw("x", b.String())
	if r := f.refused("/units/tasks/add", m("key", "x", "text", "one more")); r != "a unit can have at most 200 open tasks" {
		t.Errorf("cap: %q", r)
	}
}

// --- sessions and tasks ---------------------------------------------------------

func (f *fx) taskRef(slug, text string) map[string]any {
	return refs(f, slug, text)[0].(map[string]any)
}

func (f *fx) linksOf(slug string) any {
	if !f.has(slug, "task_sessions") {
		return nil
	}
	return f.val(slug, "task_sessions")
}

func TestLinkASessionToATaskPinsItAndRelinks(t *testing.T) {
	f := newFx(t)
	f.put("u", "name", "U", "priority", 1, "repos", []string{"b"}) // s2 and s3 are in u by repo
	f.ok("/sessions/task", m("id", "s2", "task", f.taskRef("u", "one")))
	eq(t, "links", f.linksOf("u"), map[string]any{"s2": "one"})
	eq(t, "sessions", f.val("u", "sessions"), []any{"s2"})
	f.ok("/sessions/task", m("id", "s2", "task", f.taskRef("u", "two"))) // a session has one task
	eq(t, "links", f.linksOf("u"), map[string]any{"s2": "two"})
	g := f.group("u")
	eq(t, "task sessions", []any{g.Tasks[0].Sessions, g.Tasks[1].Sessions}, []any{[]string{}, []string{"s2"}})
	f.ok("/sessions/task", m("id", "s2", "task", nil)) // unlink
	if f.has("u", "task_sessions") {
		t.Fatal("task_sessions stays")
	}
}

func TestLinkSessionRejects(t *testing.T) {
	f := newFx(t)
	f.put("u", "name", "U", "priority", 1, "repos", []string{"b"})
	before := f.text("u")
	for _, c := range []struct {
		body   map[string]any
		reason string
	}{
		{m("id", "s1", "task", m("line", 2.0, "raw", "one")), "context unit"}, // s1 is in the auto group repo:a
		{m("id", "nope", "task", m("line", 2.0, "raw", "one")), "does not list"},
		{m("id", "tty:/dev/ttys004", "task", nil), "not tracked"},
		{m("id", "s2", "task", m("line", 2.0, "raw", "changed")), "changed"},
		{m("id", "s2", "task", "one"), "unknown task"},
		{m("task", nil), "'id' is missing"},
	} {
		if r := f.refused("/sessions/task", c.body); !strings.Contains(r, c.reason) {
			t.Errorf("%v: %q, want %q", c.body, r, c.reason)
		}
	}
	f.feedOK = false
	if r := f.refused("/sessions/task", m("id", "s2", "task", nil)); r != "the feed is unreachable" {
		t.Errorf("feed: %q", r)
	}
	if f.text("u") != before {
		t.Fatal("a refused write changed the file")
	}
}

func TestLinkFromATaskSide(t *testing.T) {
	f := newFx(t)
	f.put("u", "name", "U", "priority", 1, "repos", []string{"b"})
	f.put("v", "name", "V", "priority", 2, "repos", []string{"a"}) // s1 is in v by repo
	f.ok("/sessions/task", m("id", "s1", "unit", "u", "task", f.taskRef("u", "one")))
	eq(t, "links", f.linksOf("u"), map[string]any{"s1": "one"})
	eq(t, "sessions", f.val("u", "sessions"), []any{"s1"})
	if contains(f.group("v").Sessions, "s1") || !contains(f.group("u").Sessions, "s1") {
		t.Fatalf("s1 should have moved to u: u=%v v=%v", f.group("u").Sessions, f.group("v").Sessions)
	}
	// the link is found in any unit when unlinking from another unit's side
	f.put("w", "name", "W", "priority", 3)
	f.ok("/sessions/task", m("id", "s1", "unit", "w", "task", nil))
	if f.has("u", "task_sessions") {
		t.Fatal("link stays")
	}
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

func TestLinkFromATaskTakesASessionOutOfAnAutoGroupAndRejectsUnknownUnits(t *testing.T) {
	f := newFx(t)
	f.put("u", "name", "U", "priority", 1, "repos", []string{"b"}) // s1 is in the auto group repo:a
	f.ok("/sessions/task", m("id", "s1", "unit", "u", "task", f.taskRef("u", "two")))
	eq(t, "links", f.linksOf("u"), map[string]any{"s1": "two"})
	f.ok("/sessions/task", m("id", "s1", "unit", "u", "task", nil))
	if f.has("u", "task_sessions") {
		t.Fatal("link stays")
	}
	eq(t, "sessions", f.val("u", "sessions"), []any{"s1"})
	before := f.text("u")
	for _, key := range []any{"repo:a", "nope", 5.0, nil, "ambiguous"} {
		if r := f.refused("/sessions/task", m("id", "s2", "unit", key, "task", m("line", 2.0, "raw", "one"))); r != "unknown unit" {
			t.Errorf("%v: %q", key, r)
		}
	}
	if f.text("u") != before {
		t.Fatal("file changed")
	}
}

func startedFor(t *testing.T) *fx {
	t.Helper()
	f := newFx(t)
	f.put("y", "name", "Y", "priority", 2, "sessions", []string{"s9"}, "task_sessions", map[string]string{"s9": "one"})
	f.live = append(f.live, Live{ID: "s9", Repo: "q", Status: session.Busy})
	return f
}

// A task ticked by mistake is unticked on the page: the same line goes back to open.
func TestTaskReopenUnticksTheSameLine(t *testing.T) {
	f := newFx(t)
	f.raw("x", "---\nname: X\nstatus: active\nrepos: [a]\n---\n\n## Open tasks\n\n- [ ] a\n- [ ] b\n")
	tk := f.group("x").Tasks[1]
	f.ok("/units/tasks/done", m("key", "x", "line", float64(tk.Line), "raw", tk.Raw))
	f.ok("/units/tasks/reopen", m("key", "x", "line", float64(tk.Line), "raw", tk.Raw))
	if !strings.HasSuffix(f.text("x"), "- [ ] a\n- [ ] b\n") {
		t.Fatal(f.text("x"))
	}
	// an open line, another text, or a line out of range: refused
	for _, body := range []map[string]any{
		{"line": float64(tk.Line), "raw": tk.Raw}, {"line": float64(tk.Line), "raw": "other"}, {"line": 99.0, "raw": "b"},
	} {
		b := m("key", "x")
		for k, v := range body {
			b[k] = v
		}
		if r := f.refused("/units/tasks/reopen", b); r != "this task changed in the file; the page now shows the current list" {
			t.Errorf("%v: %q", body, r)
		}
	}
}

func TestTickingRemovingAndEditingATaskMovesItsLink(t *testing.T) {
	f := startedFor(t)
	f.ok("/units/tasks/done", m("key", "y", "line", f.taskRef("y", "one")["line"], "raw", "one"))
	if f.has("y", "task_sessions") {
		t.Fatal("tick: link stays")
	}
	eq(t, "sessions", f.val("y", "sessions"), []any{"s9"})

	g := startedFor(t)
	g.ok("/units/tasks/update", m("key", "y", "changes", []any{m("line", g.taskRef("y", "one")["line"], "raw", "one", "action", "remove")}))
	if g.has("y", "task_sessions") {
		t.Fatal("remove: link stays")
	}

	h := startedFor(t)
	one, two := h.taskRef("y", "one"), h.taskRef("y", "two")
	// "one" -> "two" and "two" -> "three" in one batch: the link follows "one" only
	h.ok("/units/tasks/update", m("key", "y", "changes", []any{
		m("line", one["line"], "raw", "one", "action", "edit", "task", "two (due 2026-12-20)"),
		m("line", two["line"], "raw", "two", "action", "edit", "task", "three"),
	}))
	eq(t, "links", h.linksOf("y"), map[string]any{"s9": "two"}) // the text, without the deadline
	gr := h.group("y")
	eq(t, "task sessions", []any{gr.Tasks[0].Text, gr.Tasks[0].Sessions, gr.Tasks[1].Text, gr.Tasks[1].Sessions},
		[]any{"two", []string{"s9"}, "three", []string{}})
}

func TestMovingASessionDropsItsTaskLink(t *testing.T) {
	f := startedFor(t)
	f.put("z", "name", "Z", "priority", 3)
	f.ok("/sessions/move", m("id", "s9", "to", "z"))
	if f.has("y", "task_sessions") {
		t.Fatal("link stays in y")
	}
	eq(t, "z sessions", f.val("z", "sessions"), []any{"s9"})
	eq(t, "y sessions", f.val("y", "sessions"), []any{})
}

func TestTaskLinksAreAddedToTheStateAndTheFileStaysUntouched(t *testing.T) {
	f := newFx(t)
	f.put("u", "name", "U", "priority", 1, "repos", []string{"b"}, "task_sessions", map[string]string{"zz": "two", "aa": "one"})
	before := f.text("u")
	f.ok("/sessions/task", m("id", "s2", "task", f.taskRef("u", "one")))
	eq(t, "links", f.val("u", "task_sessions"), map[string]any{"aa": "one", "zz": "two", "s2": "one"})
	if f.text("u") != before {
		t.Fatalf("the unit file changed:\n%s", f.text("u"))
	}
}

func TestReadFailureAndWriteFailureReasons(t *testing.T) {
	f := newFx(t)
	f.put("x", "name", "X", "repos", []string{"a"})
	if err := os.Chmod(f.dir, 0o500); err != nil {
		t.Skip(err)
	}
	defer os.Chmod(f.dir, 0o755)
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	err := f.do("/units/park", m("key", "x"))
	var we *WriteError
	if !errors.As(err, &we) || !strings.HasPrefix(we.Reason, "could not write the unit file: Permission denied") {
		t.Fatalf("got %v", err)
	}
}

func TestParseTaskLineEdgeCases(t *testing.T) {
	// The first "(due ...)" decides; an invalid date stays in the text.
	tk := ParseTask("Send (due 2026-13-40) (due 2026-12-01)", 0)
	if tk.Due != "" {
		t.Fatalf("due: %q", tk.Due)
	}
	if got := newUnitBody("---\nname:\n---\n\n# {{ name }}\n\n- [ ] \n\ntext\n", "N"); got != "\n# N\n\ntext\n" {
		t.Fatalf("template: %q", got)
	}
	if got := newUnitBody("", "N"); got != "\n# N\n\n## Open tasks\n" {
		t.Fatalf("fallback: %q", got)
	}
	if kebab("Klant Één / platform") != "klant-een-platform" || kebab("日本") != "unit" || kebab("  --A--b ") != "a-b" {
		t.Fatalf("kebab: %q %q", kebab("Klant Één / platform"), kebab("日本"))
	}
}

func TestArchive(t *testing.T) {
	f := newFx(t)
	f.put("x", "name", "X", "priority", 1, "repos", []string{"a"})
	f.put("idle", "name", "Idle", "priority", 2, "repos", []string{"nobody"})
	f.put("p", "name", "P", "priority", 3, "status", "parked", "repos", []string{"nobody2"})
	f.ok("/units/archive", m("key", "idle"))
	eq(t, "status", f.val("idle", "status"), "archived")
	f.ok("/units/archive", m("key", "p"))
	eq(t, "parked status", f.val("p", "status"), "archived")
	eq(t, "keys", f.keys(), []string{"x", "repo:b"})
	eq(t, "no parked", len(f.result().Parked), 0)
}

func TestArchiveRefusals(t *testing.T) {
	f := newFx(t)
	f.put("x", "name", "X", "repos", []string{"a"}) // s1 runs here
	f.put("done", "name", "Done", "status", "archived")
	want := []struct {
		key    any
		reason string
	}{
		{"x", "this context unit has running sessions: end them or move them to another unit first"},
		{"repo:b", "give the group a name first"},
		{"done", "this context unit is already archived"},
		{"nope", "unknown unit"},
		{nil, "unknown unit"},
	}
	for _, c := range want {
		if r := f.refused("/units/archive", m("key", c.key)); !strings.Contains(r, c.reason) {
			t.Errorf("%v: %q, want %q", c.key, r, c.reason)
		}
	}
	eq(t, "x", f.val("x", "status"), "active")
	eq(t, "files", f.files(), []string{"done.md", "x.md"})
}

func TestUnarchiveGoesToTheBottom(t *testing.T) {
	f := newFx(t)
	f.put("x", "name", "X", "priority", 1, "repos", []string{"a"})
	f.put("old", "name", "Old", "priority", 2, "repos", []string{"nobody"})
	f.put("y", "name", "Y", "priority", 3, "repos", []string{"b"})
	f.ok("/units/archive", m("key", "old"))
	f.ok("/units/unarchive", m("key", "old"))
	eq(t, "status", f.val("old", "status"), "active")
	eq(t, "priority", f.val("old", "priority"), 4)
	eq(t, "keys", f.keys(), []string{"x", "y", "old"})
}

func TestUnarchiveRejections(t *testing.T) {
	f := newFx(t)
	f.put("x", "name", "X", "repos", []string{"a"})
	f.put("p", "name", "P", "status", "parked")
	for _, key := range []any{"x", "p", "nope", "../x", "repo:a", "", nil, 3.0} {
		if r := f.refused("/units/unarchive", m("key", key)); r != "unknown archived unit" {
			t.Errorf("%v: %q", key, r)
		}
	}
	eq(t, "parked", f.val("p", "status"), "parked")
}

func (f *fx) newWithTemplate(tpl string) string {
	f.t.Helper()
	p := filepath.Join(f.root, "other.md")
	if err := os.WriteFile(p, []byte(tpl), 0o644); err != nil {
		f.t.Fatal(err)
	}
	f.store.Template = p
	f.ok("/units/new", m("name", "Fresh"))
	return f.text("fresh")
}

func TestNewUnitTakesKindTagsAndExtraKeysFromTheTemplate(t *testing.T) {
	f := newFx(t)
	got := f.newWithTemplate("---\nname: ignored\nkind: task   # customer | task\ntags: [context-unit, x]\nowner: me\nsummary: 'a: b'\n---\n\n# {{ name }}\n")
	want := "---\n" + fmComment + "name: Fresh\nparents: []\npriority: 1\nstatus: active\nrepos: []\nkind: task\ntags: [context-unit, x]\nowner: me\nsummary: 'a: b'\n---\n\n# Fresh\n"
	if got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

func TestNewUnitIgnoresOwnedKeysOfTheTemplate(t *testing.T) {
	f := newFx(t)
	f.put("x", "name", "X", "priority", 4, "repos", []string{"a"})
	got := f.newWithTemplate("---\nname: T\nparents: [x]\npriority: 1\nstatus: parked\nrepos: [a]\nongoing: true\nlinks: [{url: u}]\nsessions: [s1]\ntask_sessions: {s1: t}\nlaunch: {flags: x}\nkind: k\n---\nbody\n")
	want := "---\n" + fmComment + "name: Fresh\nparents: []\npriority: 5\nstatus: active\nrepos: []\nkind: k\n---\nbody\n"
	if got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

func TestNewUnitWithoutTemplateOrTemplateFrontmatterHasNoKindOrTags(t *testing.T) {
	for name, tpl := range map[string]string{"none": "", "no frontmatter": "# {{ name }}\n", "broken": "---\nkind: [\n---\nbody\n"} {
		f := newFx(t)
		var got string
		if name == "none" {
			f.store.Template = ""
			f.ok("/units/new", m("name", "Fresh"))
			got = f.text("fresh")
		} else {
			got = f.newWithTemplate(tpl)
		}
		if strings.Contains(got, "kind") || strings.Contains(got, "tags") {
			t.Errorf("%s: %q", name, got)
		}
		if !strings.HasPrefix(got, "---\n"+fmComment+"name: Fresh\nparents: []\npriority: 1\nstatus: active\nrepos: []\n---\n") {
			t.Errorf("%s: %q", name, got)
		}
	}
}

func TestUnitFilesWithTheOldCommentOrNoneAreRead(t *testing.T) {
	f := newFx(t)
	f.raw("old", "---\n# Written by the cockpit helper; edit the body below, not this block.\nname: Old\nkind: task\nrepos: [a]\n---\nbody\n")
	f.raw("none", "---\nname: None\nrepos: [b]\n---\nbody\n")
	f.raw("new", "---\n"+fmComment+"name: New\n---\nbody\n")
	for slug, name := range map[string]string{"old": "Old", "none": "None", "new": "New"} {
		eq(t, slug, f.val(slug, "name"), name)
	}
	f.ok("/units/rename", m("key", "old", "name", "Old2"))
	if !strings.HasPrefix(f.text("old"), "---\n"+fmComment+"name: Old2\n") || strings.Contains(f.text("old"), "helper") {
		t.Fatalf("rewritten: %q", f.text("old"))
	}
}

func TestExampleTemplateMakesAUnit(t *testing.T) {
	b, err := os.ReadFile("../../examples/unit.md")
	if err != nil {
		t.Fatal(err)
	}
	got := newFx(t).newWithTemplate(string(b))
	for _, w := range []string{"kind: task\ntags: [context-unit]\n---\n", "# Fresh\n", "Team place:", "## Open tasks\n", "## References\n"} {
		if !strings.Contains(got, w) {
			t.Errorf("missing %q in %q", w, got)
		}
	}
	if strings.Contains(got, "- [ ]") || strings.Contains(got, "{{") {
		t.Errorf("not filled: %q", got)
	}
}

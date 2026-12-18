package units

import (
	"reflect"
	"strings"
	"testing"
)

func TestParsePresetsAndLaunch(t *testing.T) {
	u, err := Parse("shop", "---\nname: Shop checkout\npresets: [web, \"billing --gh\", 3]\nlaunch:\n  folders: [/home/me/shop-web, /home/me/shared]\n  flags: [--gh]\n---\n")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(u.Presets, "|") != "web|billing --gh" {
		t.Errorf("presets %v", u.Presets)
	}
	if u.Launch == nil || len(u.Launch.Folders) != 2 || u.Launch.Flags[0] != "--gh" {
		t.Errorf("launch %+v", u.Launch)
	}
	// The older shape: cwd and args.
	u, _ = Parse("shop", "---\nname: S\nlaunch:\n  cwd: /home/me/shop-web\n  args: [--gh, ../shared, ., /home/me/shop-web]\n---\n")
	if u.Launch == nil || strings.Join(u.Launch.Folders, "|") != "/home/me/shared|/home/me/shop-web" || u.Launch.Flags[0] != "--gh" {
		t.Errorf("old launch %+v", u.Launch)
	}
	for _, bad := range []string{"launch: 5", "launch: {folders: [], flags: []}", "launch: {folders: [1], flags: []}", "launch: {cwd: x}"} {
		u, _ = Parse("shop", "---\nname: S\n"+bad+"\n---\n")
		if u.Launch != nil {
			t.Errorf("%s -> %+v", bad, u.Launch)
		}
	}
}

// The last launch of an auto group is kept in the state under its key, and
// moves to the new slug when the owner gives the group a page.
func TestStartInAutoGroupKeepsItsLaunchInTheStateUntilItBecomesAUnit(t *testing.T) {
	f := newFx(t)
	launch := &Launch{Folders: []string{"/workspaces/b", "/workspaces/shared"}, Flags: []string{"--gh"}}
	info, _, err := f.store.PrepareStart(f.input(), "repo:b", nil, launch)
	if err != nil || info.Slug != "" {
		t.Fatalf("%+v %v", info, err)
	}
	eq(t, "files", f.files(), []string{})
	if got := f.store.LaunchOf("repo:b"); !reflect.DeepEqual(got, launch) {
		t.Fatalf("launch of the group: %+v", got)
	}
	if st := readState(f.store.StatePath); st.Status != StateOK || st.State.Units["repo:b"] == nil {
		t.Fatalf("state does not keep the group's entry: %+v", st)
	}
	// Another write keeps it, an unrelated group has none.
	f.ok("/units/new", m("name", "Other"))
	if got := f.store.LaunchOf("repo:b"); !reflect.DeepEqual(got, launch) {
		t.Fatalf("launch after a write: %+v", got)
	}
	if f.store.LaunchOf("repo:a") != nil {
		t.Error("launch for a group that never started")
	}
	// The owner names the group: the launch follows to the new slug.
	f.ok("/units/rename", m("key", "repo:b", "name", "Billing"))
	if f.store.LaunchOf("repo:b") != nil {
		t.Error("the group's key keeps its launch")
	}
	if got := f.store.LaunchOf("billing"); !reflect.DeepEqual(got, launch) {
		t.Fatalf("launch of the unit: %+v", got)
	}
	us, _, _ := f.store.Load()
	var found bool
	for _, u := range us {
		if u.Slug == "billing" {
			found = reflect.DeepEqual(u.Launch, launch)
		}
	}
	if !found {
		t.Error("the unit does not suggest the launch")
	}
}

// Every other way an auto group gets a file keeps working, and the sessions
// shown in the group stay in it.
func TestOwnersChoicesStillMakeAnAutoGroupAFile(t *testing.T) {
	for name, c := range map[string]struct {
		route string
		body  map[string]any
	}{
		"rename":  {"/units/rename", m("key", "repo:a", "name", "Alpha")},
		"link":    {"/units/links/add", m("key", "repo:a", "url", "https://example.com/x")},
		"park":    {"/units/park", m("key", "repo:a")},
		"ongoing": {"/units/ongoing", m("key", "repo:a", "ongoing", true)},
		"merge":   {"/units/merge", m("from", "repo:b", "into", "repo:a")},
	} {
		f := newFx(t)
		f.ok(c.route, c.body)
		if got := f.files(); len(got) != 1 {
			t.Errorf("%s: files %v", name, got)
		}
	}
	f := newFx(t)
	if r := f.refused("/units/tasks/add", m("key", "repo:a", "text", "x")); !strings.Contains(r, "rename or merge") {
		t.Errorf("task: %q", r)
	}
	eq(t, "task refusal makes no file", f.files(), []string{})
	if _, err := f.store.AddPreset(f.input(), "repo:a", "web"); err != nil {
		t.Fatal(err)
	}
	eq(t, "preset", f.files(), []string{"a.md"})
}

func TestSessionTaskRoutes(t *testing.T) {
	f := newFx(t)
	f.put("a-unit", "repos", []string{"a"})
	f.put("parked-unit", "status", "parked", "sessions", []string{"s2"})

	// The unit of s1 (repo a), its open tasks are one and two.
	f.ok("/session/tasks/add", map[string]any{"id": "s1", "tasks": []any{"Check the cart", map[string]any{"text": "Ask Sam", "owner": "Sam", "due": "2026-12-20"}}})
	text := f.text("a-unit")
	if !strings.Contains(text, "- [ ] Check the cart") || !strings.Contains(text, "- [ ] (Sam) Ask Sam (due 2026-12-20)") {
		t.Fatalf("not added:\n%s", text)
	}
	f.ok("/session/tasks/done", map[string]any{"id": "s1", "line": 2, "raw": "one"})
	if !strings.Contains(f.text("a-unit"), "- [x] one") {
		t.Fatalf("not ticked:\n%s", f.text("a-unit"))
	}
	f.ok("/session/tasks/update", map[string]any{"id": "s1", "changes": []any{
		map[string]any{"line": 4, "raw": "two", "action": "edit", "task": "Two, reworded"},
	}})
	if !strings.Contains(f.text("a-unit"), "- [ ] Two, reworded") {
		t.Fatalf("not edited:\n%s", f.text("a-unit"))
	}
	// A session of a parked unit counts.
	f.ok("/session/tasks/add", map[string]any{"id": "s2", "tasks": []any{"Parked task"}})
	if !strings.Contains(f.text("parked-unit"), "Parked task") {
		t.Error("parked unit not written")
	}

	cases := []struct {
		body map[string]any
		want string
	}{
		{map[string]any{"tasks": []any{"x"}}, "'id' is missing"},
		{map[string]any{"id": "nope", "tasks": []any{"x"}}, "feed does not list"},
		{map[string]any{"id": "s3", "tasks": []any{"x"}}, "not in a context unit yet"}, // repo b: no unit, an auto group
		{map[string]any{"id": "s1", "tasks": []any{}}, "1 to 20 tasks"},
		{map[string]any{"id": "s1", "tasks": []any{"ok", map[string]any{"text": ""}}}, "task 2:"},
		{map[string]any{"id": "s1", "line": 2, "raw": "stale"}, "task changed"},
	}
	for _, c := range cases {
		route := "/session/tasks/add"
		if _, has := c.body["line"]; has {
			route = "/session/tasks/done"
		}
		if got := f.refused(route, c.body); !strings.Contains(got, c.want) {
			t.Errorf("%v: %q, want %q", c.body, got, c.want)
		}
	}
	f.feedOK, f.live = false, nil
	if got := f.refused("/session/tasks/add", map[string]any{"id": "s1", "tasks": []any{"x"}}); !strings.Contains(got, "feed is unreachable") {
		t.Errorf("feed down: %q", got)
	}
}

func TestPrepareStartClaimAndAddPreset(t *testing.T) {
	f := newFx(t)
	f.put("a-unit", "repos", []string{"a"})

	// A start in an auto group makes no file and moves no key: the session's
	// repo puts it in the group.
	info, res, err := f.store.PrepareStart(f.input(), "repo:b", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if info.Slug != "" || info.Task != "" || len(res.Rekeys) != 0 {
		t.Fatalf("%+v %+v", info, res)
	}
	eq(t, "files", f.files(), []string{"a-unit.md"})
	// A task cannot be given to a start in a group without a file.
	if _, _, err := f.store.PrepareStart(f.input(), "repo:b", map[string]any{"line": 2, "raw": "one"}, nil); err == nil || !strings.Contains(err.Error(), "unknown task") {
		t.Errorf("task in an auto group: %v", err)
	}
	f.put("b", "name", "B", "priority", 9, "repos", []string{"b"})

	// A task of the unit: its text without owner and deadline.
	info, _, err = f.store.PrepareStart(f.input(), "a-unit", map[string]any{"line": 2, "raw": "one"}, nil)
	if err != nil || info.Slug != "a-unit" || info.Task != "one" {
		t.Fatalf("%+v %v", info, err)
	}
	for _, c := range []struct {
		key  string
		task any
		want string
	}{
		{"nope", nil, "unknown unit"},
		{"a-unit", map[string]any{"line": 2, "raw": "stale"}, "task changed"},
		{"a-unit", "text", "unknown task"},
	} {
		_, _, err := f.store.PrepareStart(f.input(), c.key, c.task, nil)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v: %v", c, err)
		}
	}
	f.feedOK = false
	if _, _, err := f.store.PrepareStart(f.input(), "a-unit", nil, nil); err == nil || !strings.Contains(err.Error(), "feed is unreachable") {
		t.Errorf("feed down: %v", err)
	}

	// Claim: the new session goes into the unit's sessions, linked to its task.
	if err := f.store.Claim("a-unit", "new-session-id", "one"); err != nil {
		t.Fatal(err)
	}
	if got := f.val("a-unit", "sessions"); len(got.([]any)) != 1 || got.([]any)[0] != "new-session-id" {
		t.Errorf("sessions %v", got)
	}
	if got := f.val("a-unit", "task_sessions"); got.(map[string]any)["new-session-id"] != "one" {
		t.Errorf("task_sessions %v", got)
	}
	if err := f.store.Claim("gone", "x", ""); err == nil {
		t.Error("claimed in a unit that is not there")
	}

	// Presets.
	f.feedOK = true
	f.ok("/units/rename", map[string]any{"key": "a-unit", "name": "Alpha"})
	if _, err := f.store.AddPreset(f.input(), "a-unit", "web"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.AddPreset(f.input(), "a-unit", "web"); err != nil {
		t.Fatal(err)
	}
	res, err = f.store.AddPreset(f.input(), "b", "billing --gh")
	if err != nil || len(res.Rekeys) != 0 { // b is a file already
		t.Fatalf("%v %+v", err, res)
	}
	if got := f.val("a-unit", "presets"); len(got.([]any)) != 1 || got.([]any)[0] != "web" {
		t.Errorf("presets %v", got)
	}
	if got := f.val("b", "presets"); got.([]any)[0] != "billing --gh" {
		t.Errorf("presets of b %v", got)
	}
	if _, err := f.store.AddPreset(f.input(), "a-unit", " "); err == nil {
		t.Error("empty preset accepted")
	}
}

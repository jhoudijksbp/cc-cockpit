package units

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func writeRaw(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestReadStateStatusesAndCleaning(t *testing.T) {
	p := filepath.Join(t.TempDir(), "s", "unit-state.json")
	if sf := readState(p); sf.Status != StateMissing || len(sf.State.Units) != 0 || sf.Raw != nil {
		t.Fatalf("missing: %+v", sf)
	}
	writeRaw(t, p, "{not json")
	if sf := readState(p); sf.Status != StateDamaged || len(sf.State.Units) != 0 {
		t.Fatalf("damaged: %+v", sf)
	}
	writeRaw(t, p, `{"version": 1, "units": {"a": {"sessions": "x"}}}`)
	if sf := readState(p); sf.Status != StateDamaged {
		t.Fatalf("wrong shape: %+v", sf)
	}
	for _, v := range []string{`{"version": 2, "units": {}}`, `{"units": {}}`} {
		writeRaw(t, p, v)
		if sf := readState(p); sf.Status != StateUnusable || sf.Err == nil {
			t.Fatalf("%s: %+v", v, sf)
		}
	}
	writeRaw(t, p, `{"version": 1, "units": {
 "a": {"sessions": ["s1", "pid:1", "tty:/dev/x", "s1", "", "s2"],
       "task_sessions": {"s1": "One", "pid:9": "no", "s3": "", "": "x"},
       "launch": {"folders": ["/w/a"], "flags": null}},
 "b": {"launch": {"folders": [], "flags": []}},
 "c": {},
 "d": null}}`)
	sf := readState(p)
	if sf.Status != StateOK {
		t.Fatalf("%+v", sf)
	}
	want := &State{Version: 1, Units: map[string]*UnitState{"a": {
		Sessions:     []string{"s1", "s2"},
		TaskSessions: map[string]string{"s1": "One"},
		Launch:       &Launch{Folders: []string{"/w/a"}, Flags: []string{}},
	}}}
	if !reflect.DeepEqual(sf.State, want) {
		t.Fatalf("got %+v\nwant %+v", sf.State.Units["a"], want.Units["a"])
	}
}

func TestStateFileIsWrittenAtomicallyPrivatelyAndOnlyWhenChanged(t *testing.T) {
	root := t.TempDir()
	p := filepath.Join(root, "new", "state", "unit-state.json")
	st := newState()
	if stateChanged(st, nil) {
		t.Fatal("an empty state is not worth a file")
	}
	st.entry("a").Sessions = []string{"s1"}
	if !stateChanged(st, nil) {
		t.Fatal("a state with a session is")
	}
	if err := writeFileAtomic(p, st.marshal(), 0o600); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(p)
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("%v %v", fi, err)
	}
	if di, _ := os.Stat(filepath.Dir(p)); di.Mode().Perm() != 0o700 {
		t.Errorf("folder mode %v", di.Mode())
	}
	raw, _ := os.ReadFile(p)
	if !strings.HasSuffix(string(raw), "}\n") || !strings.Contains(string(raw), `"version": 1`) {
		t.Fatalf("%s", raw)
	}
	if stateChanged(readState(p).State, raw) {
		t.Error("an unchanged state counts as changed")
	}
	es, _ := os.ReadDir(filepath.Dir(p))
	if len(es) != 1 {
		t.Errorf("leftovers: %v", es)
	}
	// A failed write leaves no temp file.
	ro := filepath.Join(root, "ro")
	if err := os.Mkdir(ro, 0o500); err != nil {
		t.Fatal(err)
	}
	if os.Geteuid() != 0 {
		if err := writeFileAtomic(filepath.Join(ro, "x.json"), []byte("{}"), 0o600); err == nil {
			t.Error("wrote into a read-only folder")
		}
	}
	os.Chmod(ro, 0o700)
}

func TestDamagedStateIsSetAsideBeforeTheNextWrite(t *testing.T) {
	f := newFx(t)
	f.put("a", "name", "A", "repos", []string{"a"})
	writeRaw(t, f.store.StatePath, "{not json")
	var logged []string
	f.store.Logf = func(format string, args ...any) { logged = append(logged, format) }
	// Reading: empty, one log line however often it is read.
	for i := 0; i < 3; i++ {
		if us, _, _ := f.store.Load(); len(us) != 1 || len(us[0].Sessions) != 0 {
			t.Fatalf("%+v", us)
		}
	}
	if len(logged) != 1 {
		t.Fatalf("logged %d times", len(logged))
	}
	// A write that does not touch the state leaves the damaged file alone.
	f.ok("/units/rename", m("key", "a", "name", "A2"))
	if b, _ := os.ReadFile(f.store.StatePath); string(b) != "{not json" {
		t.Fatalf("state: %s", b)
	}
	f.ok("/sessions/move", m("id", "s1", "to", "a"))
	eq(t, "sessions", f.val("a", "sessions"), []any{"s1"})
	es, _ := os.ReadDir(filepath.Dir(f.store.StatePath))
	var aside string
	for _, e := range es {
		if strings.HasPrefix(e.Name(), "unit-state.json.damaged-") {
			aside = e.Name()
		}
	}
	if aside == "" {
		t.Fatalf("not set aside: %v", es)
	}
	if b, _ := os.ReadFile(filepath.Join(filepath.Dir(f.store.StatePath), aside)); string(b) != "{not json" {
		t.Errorf("aside: %s", b)
	}
}

func TestUnusableStateRefusesStateWritesAndIsLeftAlone(t *testing.T) {
	f := newFx(t)
	f.put("a", "name", "A", "repos", []string{"a"})
	const newer = `{"version": 2, "units": {"a": {"sessions": ["x"]}}}`
	writeRaw(t, f.store.StatePath, newer)
	err := f.do("/sessions/move", m("id", "s1", "to", "a"))
	var we *WriteError
	if !asWriteError(err, &we) || !strings.Contains(we.Reason, "unit state") {
		t.Fatalf("err %v", err)
	}
	if b, _ := os.ReadFile(f.store.StatePath); string(b) != newer {
		t.Fatalf("state: %s", b)
	}
	f.ok("/units/rename", m("key", "a", "name", "B")) // no state change: allowed
	eq(t, "name", f.val("a", "name"), "B")
	// Migration touches nothing either.
	f.raw("z", "---\nname: Z\nsessions: [s9]\n---\n")
	if n, err := f.store.Migrate(); n != 0 || err == nil {
		t.Fatalf("migrate %d %v", n, err)
	}
	if !strings.Contains(f.text("z"), "sessions: [s9]") {
		t.Fatal(f.text("z"))
	}
}

func asWriteError(err error, target **WriteError) bool {
	we, ok := err.(*WriteError)
	if ok {
		*target = we
	}
	return ok
}

func TestApplyWithoutStatePathRefusesStateChanges(t *testing.T) {
	f := newFx(t)
	f.store.StatePath = ""
	f.put("a", "name", "A", "repos", []string{"a"})
	var we *WriteError
	if err := f.do("/sessions/move", m("id", "s1", "to", "a")); !asWriteError(err, &we) {
		t.Fatalf("err %v", err)
	}
	f.ok("/units/rename", m("key", "a", "name", "B"))
}

func TestStateWriteFailsAfterTheUnitFiles(t *testing.T) {
	f := newFx(t)
	f.put("src", "name", "Src", "priority", 1, "repos", []string{"a"}, "sessions", []string{"s9"})
	f.put("dst", "name", "Dst", "priority", 2, "repos", []string{"b"})
	// The state's folder cannot be written.
	if os.Geteuid() == 0 {
		t.Skip("root ignores folder permissions")
	}
	dir := filepath.Dir(f.store.StatePath)
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0o700)
	var we *WriteError
	err := f.do("/units/merge", m("from", "src", "into", "dst"))
	if !asWriteError(err, &we) || !strings.Contains(we.Reason, "could not write the unit state") {
		t.Fatalf("err %v", err)
	}
	// The unit files were written; the sessions were not moved, so nothing is lost.
	eq(t, "src status", f.val("src", "status"), "archived")
	eq(t, "dst repos", f.val("dst", "repos"), []any{"b", "a"})
	eq(t, "src sessions", f.val("src", "sessions"), []any{"s9"})
	// A new unit created by a failing move has a file but no pins.
	err = f.do("/sessions/move", m("id", "s1", "toNew", "Fresh"))
	if !asWriteError(err, &we) {
		t.Fatalf("err %v", err)
	}
	if got := f.files(); !reflect.DeepEqual(got, []string{"dst.md", "fresh.md", "src.md"}) {
		t.Fatalf("files %v", got)
	}
	if us, _, _ := f.store.Load(); len(us) != 3 {
		t.Fatal(us)
	} else {
		for _, u := range us {
			if u.Slug != "src" && len(u.Sessions) != 0 {
				t.Errorf("%s has sessions %v", u.Slug, u.Sessions)
			}
		}
	}
}

func TestDeletedSlugDoesNotHandItsPinsToANewUnit(t *testing.T) {
	f := newFx(t)
	f.put("old", "name", "Old", "priority", 1, "repos", []string{"zz"}, "sessions", []string{"s9"}, "task_sessions", map[string]string{"s9": "one"})
	f.ok("/units/delete", m("key", "old"))
	if f.has("old", "sessions") || f.has("old", "task_sessions") {
		t.Fatalf("state of a deleted unit stays: %+v", f.unitState("old"))
	}
	// An orphan that a failed delete left behind is reset when the slug is created again.
	st := readState(f.store.StatePath).State
	st.entry("fresh").Sessions = []string{"stale"}
	f.writeState(st)
	f.ok("/units/new", m("name", "Fresh"))
	if f.has("fresh", "sessions") {
		t.Fatalf("a new unit inherited %v", f.unitState("fresh").Sessions)
	}
}

func TestFilesStayByteIdenticalForSessionBookkeeping(t *testing.T) {
	f := newFx(t)
	f.raw("a", "---\nname: A   # kept\nkind: task\nrepos: [a]\n---\nBody\n- [ ] one\n")
	f.raw("b", "---\nname: B\nrepos: [b]\n---\nBody\n")
	before := f.text("a") + f.text("b")
	f.ok("/sessions/move", m("id", "s1", "to", "b"))
	f.ok("/sessions/move", m("id", "s1", "to", "a"))
	f.ok("/sessions/task", m("id", "s1", "task", f.taskRef("a", "one")))
	if _, _, err := f.store.PrepareStart(f.input(), "a", nil, &Launch{Folders: []string{"/w/a"}, Flags: []string{"--yolo"}}); err != nil {
		t.Fatal(err)
	}
	if err := f.store.Claim("a", "new", "one"); err != nil {
		t.Fatal(err)
	}
	if after := f.text("a") + f.text("b"); after != before {
		t.Fatalf("unit files changed:\n%s", after)
	}
	u := f.unitState("a")
	if !reflect.DeepEqual(u.Sessions, []string{"s1", "new"}) || u.TaskSessions["s1"] != "one" || u.TaskSessions["new"] != "one" ||
		u.Launch == nil || u.Launch.Folders[0] != "/w/a" {
		t.Fatalf("%+v", u)
	}
}

func TestNewUnitsHaveNoSessionsKey(t *testing.T) {
	f := newFx(t)
	f.ok("/units/new", m("name", "Fresh"))
	if strings.Contains(f.text("fresh"), "sessions") {
		t.Fatal(f.text("fresh"))
	}
}

func TestStateFileOfTheStoreStaysUntouchedByBodyEdits(t *testing.T) {
	f := newFx(t)
	f.put("a", "name", "A", "repos", []string{"a"}, "sessions", []string{"s1"})
	fi1, _ := os.Stat(f.store.StatePath)
	time.Sleep(10 * time.Millisecond)
	f.ok("/units/tasks/add", m("key", "a", "text", "new one"))
	fi2, _ := os.Stat(f.store.StatePath)
	if !fi2.ModTime().Equal(fi1.ModTime()) {
		t.Error("the state was rewritten for a task edit")
	}
}

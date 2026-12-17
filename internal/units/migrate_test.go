package units

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const migBody = "\n# Shop\n\n## Open tasks\n- [ ] Fix it\n\nText with sessions: [not, a, key]\n"

func (f *fx) migrate() int {
	f.t.Helper()
	n, err := f.store.Migrate()
	if err != nil {
		f.t.Fatal(err)
	}
	return n
}

func TestMigrateMovesAllThreeKeys(t *testing.T) {
	f := newFx(t)
	f.raw("shop", "---\nname: Shop\nkind: task\nrepos: [a]\nsessions: [s1, \"pid:1\", s2]\ntask_sessions: {s1: Fix it}\nlaunch:\n  folders: [/workspaces/a]\n  flags: [--yolo]\nzeta: 1\ntags: [context-unit]\n---\n"+migBody)
	if n := f.migrate(); n != 1 {
		t.Fatalf("n = %d", n)
	}
	want := "---\n" + fmComment + "name: Shop\nkind: task\nrepos: [a]\nzeta: 1\ntags: [context-unit]\n---\n" + migBody
	if f.text("shop") != want {
		t.Fatalf("got %q\nwant %q", f.text("shop"), want)
	}
	u := f.unitState("shop")
	if !reflect.DeepEqual(u.Sessions, []string{"s1", "s2"}) || u.TaskSessions["s1"] != "Fix it" ||
		u.Launch == nil || u.Launch.Folders[0] != "/workspaces/a" || u.Launch.Flags[0] != "--yolo" {
		t.Fatalf("%+v", u)
	}
	if fi, _ := os.Stat(f.store.StatePath); fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", fi.Mode())
	}
	// Idempotent: nothing written the second time.
	textBefore, stateBefore := f.text("shop"), mustRead(t, f.store.StatePath)
	if n := f.migrate(); n != 0 {
		t.Fatalf("second run: %d", n)
	}
	if f.text("shop") != textBefore || mustRead(t, f.store.StatePath) != stateBefore {
		t.Fatal("the second run changed something")
	}
}

func mustRead(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestMigrateStateWinsAndSessionsAreUnited(t *testing.T) {
	f := newFx(t)
	st := newState()
	st.entry("a").Sessions = []string{"s1"}
	st.entry("a").TaskSessions = map[string]string{"s1": "One"}
	st.entry("a").Launch = &Launch{Folders: []string{"/state"}, Flags: []string{}}
	f.writeState(st)
	f.raw("a", "---\nname: A\nsessions: [s2, s1]\ntask_sessions: {s1: Two, s2: Three}\nlaunch: {folders: [/file], flags: []}\n---\n")
	f.migrate()
	u := f.unitState("a")
	if !reflect.DeepEqual(u.Sessions, []string{"s1", "s2"}) {
		t.Errorf("sessions %v", u.Sessions)
	}
	if !reflect.DeepEqual(u.TaskSessions, map[string]string{"s1": "One", "s2": "Three"}) {
		t.Errorf("links %v", u.TaskSessions)
	}
	if u.Launch.Folders[0] != "/state" {
		t.Errorf("launch %+v", u.Launch)
	}
	if strings.Contains(f.text("a"), "sessions") || strings.Contains(f.text("a"), "launch") {
		t.Errorf("keys stay: %s", f.text("a"))
	}
}

func TestMigrateSkipsASessionTheStateHoldsForAnotherUnit(t *testing.T) {
	f := newFx(t)
	st := newState()
	st.entry("a").Sessions = []string{"s1"}
	f.writeState(st)
	f.raw("b", "---\nname: B\nsessions: [s1, s3]\n---\n")
	f.migrate()
	if got := f.unitState("b").Sessions; !reflect.DeepEqual(got, []string{"s3"}) {
		t.Errorf("b %v", got)
	}
	if got := f.unitState("a").Sessions; !reflect.DeepEqual(got, []string{"s1"}) {
		t.Errorf("a %v", got)
	}
	if strings.Contains(f.text("b"), "sessions") {
		t.Error(f.text("b"))
	}
}

func TestMigrateLeavesOtherFormsInTheFile(t *testing.T) {
	f := newFx(t)
	for slug, launch := range map[string]string{
		"cwdargs": "launch:\n  cwd: /home/me/shop\n  args: [--yolo]\n",
		"extra":   "launch: {folders: [/w/a], flags: [], note: x}\n",
		"empty":   "launch: {folders: [], flags: []}\n",
		"scalar":  "launch: 5\n",
	} {
		f.raw(slug, "---\nname: N\n"+launch+"---\n")
	}
	f.raw("sc", "---\nname: N\nsessions: oops\n---\n")
	if n := f.migrate(); n != 0 {
		t.Fatalf("n = %d", n)
	}
	for _, slug := range []string{"cwdargs", "extra", "empty", "scalar"} {
		if !strings.Contains(f.text(slug), "launch") || f.unitState(slug).Launch != nil {
			t.Errorf("%s: %s", slug, f.text(slug))
		}
	}
	if !strings.Contains(f.text("sc"), "sessions: oops") {
		t.Error(f.text("sc"))
	}
	// The hand-written key is still the fallback.
	us, _, _ := f.store.Load()
	for _, u := range us {
		if u.Slug == "cwdargs" && (u.Launch == nil || u.Launch.Folders[0] != "/home/me/shop") {
			t.Errorf("fallback %+v", u.Launch)
		}
	}
}

func TestMigrateEmptySessionsListIsRemoved(t *testing.T) {
	f := newFx(t)
	f.raw("a", "---\nname: A\nkind: task\nsessions: []\n---\nbody\n")
	if n := f.migrate(); n != 1 {
		t.Fatal(n)
	}
	if f.text("a") != "---\n"+fmComment+"{name: A, kind: task}\n---\nbody\n" {
		t.Fatalf("%q", f.text("a"))
	}
	if _, err := os.Stat(f.store.StatePath); err == nil {
		t.Error("a state file for nothing")
	}
}

func TestMigrateLeavesFilesItCannotReadAlone(t *testing.T) {
	f := newFx(t)
	f.raw("bad", "---\nname: [unclosed\nsessions: [s1]\n---\n")
	f.raw("noname", "---\nsessions: [s1]\n---\n")
	f.raw("notes", "no frontmatter sessions: [s1]")
	before := f.text("bad") + f.text("noname") + f.text("notes")
	if n := f.migrate(); n != 0 {
		t.Fatal(n)
	}
	if f.text("bad")+f.text("noname")+f.text("notes") != before {
		t.Fatal("touched")
	}
}

func TestMigrateFollowsASymlinkedUnitFileInsideTheFolder(t *testing.T) {
	f := newFx(t)
	f.raw("real", "---\nname: R\nsessions: [s1]\n---\n")
	if err := os.Symlink(filepath.Join(f.dir, "real.md"), filepath.Join(f.dir, "link.md")); err != nil {
		t.Skip(err)
	}
	f.migrate()
	if fi, err := os.Lstat(filepath.Join(f.dir, "link.md")); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the link was replaced: %v %v", fi, err)
	}
	if strings.Contains(f.text("real"), "sessions") {
		t.Error(f.text("real"))
	}
}

func TestMigrateCrashAfterTheStateLosesNothing(t *testing.T) {
	f := newFx(t)
	raw := "---\nname: A\nsessions: [s1]\ntask_sessions: {s1: One}\nlaunch: {folders: [/w/a], flags: []}\n---\nbody\n"
	f.raw("a", raw)
	// Steps 1-4 only: what a crash before the file write leaves behind.
	f.migrate()
	f.raw("a", raw)
	stateAfterCrash := mustRead(t, f.store.StatePath)
	if n := f.migrate(); n != 1 {
		t.Fatalf("n = %d", n)
	}
	if mustRead(t, f.store.StatePath) != stateAfterCrash {
		t.Error("the rerun changed the state")
	}
	u := f.unitState("a")
	if !reflect.DeepEqual(u.Sessions, []string{"s1"}) || u.TaskSessions["s1"] != "One" || u.Launch == nil {
		t.Fatalf("%+v", u)
	}
	if strings.Contains(f.text("a"), "sessions") {
		t.Error(f.text("a"))
	}
}

func TestMigrateDamagedStateIsSetAsideFirst(t *testing.T) {
	f := newFx(t)
	writeRaw(t, f.store.StatePath, "{broken")
	f.raw("a", "---\nname: A\nsessions: [s1]\n---\n")
	if n := f.migrate(); n != 1 {
		t.Fatal(n)
	}
	if got := f.unitState("a").Sessions; !reflect.DeepEqual(got, []string{"s1"}) {
		t.Errorf("%v", got)
	}
	es, _ := os.ReadDir(filepath.Dir(f.store.StatePath))
	found := false
	for _, e := range es {
		if strings.Contains(e.Name(), ".damaged-") {
			found = true
		}
	}
	if !found {
		t.Errorf("%v", es)
	}
}

func TestMigrateFailedStateWriteTouchesNoFile(t *testing.T) {
	f := newFx(t)
	if os.Geteuid() == 0 {
		t.Skip("root ignores folder permissions")
	}
	dir := filepath.Dir(f.store.StatePath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0o700)
	f.raw("a", "---\nname: A\nsessions: [s1]\n---\n")
	before := f.text("a")
	if n, err := f.store.Migrate(); n != 0 || err == nil {
		t.Fatalf("%d %v", n, err)
	}
	if f.text("a") != before {
		t.Error("the file changed")
	}
}

func TestMigrateSkipsAFileEditedMeanwhile(t *testing.T) {
	f := newFx(t)
	f.raw("a", "---\nname: A\nsessions: [s1]\n---\n")
	f.raw("b", "---\nname: B\nsessions: [s2]\n---\n")
	f.store.afterMigrateState = func() { f.raw("a", "---\nname: A\nsessions: [s1, s7]\n---\nedited\n") }
	if n := f.migrate(); n != 1 { // only b
		t.Fatalf("n = %d", n)
	}
	if !strings.Contains(f.text("a"), "sessions: [s1, s7]") {
		t.Fatalf("an edited file was rewritten: %s", f.text("a"))
	}
	f.store.afterMigrateState = nil
	if n := f.migrate(); n != 1 {
		t.Fatalf("second run n = %d", n)
	}
	if got := f.unitState("a").Sessions; !reflect.DeepEqual(got, []string{"s1", "s7"}) {
		t.Errorf("%v", got)
	}
	if !strings.HasSuffix(f.text("a"), "---\nedited\n") || strings.Contains(f.text("a"), "sessions") {
		t.Error(f.text("a"))
	}
}

package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"cc-cockpit/internal/history"
	"cc-cockpit/internal/session"
	"cc-cockpit/internal/transcript"
)

const shopUnit = "---\nname: Shop checkout\nkind: customer\npriority: 1\nstatus: active\nrepos: [shop-web]\npresets: [billing, \"web-shop --yolo\", gone]\n---\n## Open tasks\n- [ ] (Jan) Fix the cart (due 2026-12-15)\n- [ ] Write notes\n"

// unitEnvT is webEnv with a units folder (the Shop checkout unit), a history
// that follows clock, a real home folder with the project folders, and a
// folder for prompt files. New sessions are told apart by container: c-new
// runs in tmux pane %7 and on tty ttys009.
type unitEnvT struct {
	*env
	mac   *macFake
	dir   string
	home  string
	clock *time.Time
	hist  *history.Store
}

func unitEnv(t *testing.T, ss ...session.Session) *unitEnvT {
	t.Helper()
	e, f, _ := webEnv(t, presetsText, ss...)
	clock := t0
	root := t.TempDir()
	home := filepath.Join(root, "me")
	for _, d := range []string{"shop-web", "shared", "web-shop", "billing-api"} {
		if err := os.MkdirAll(filepath.Join(home, "Projects", d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	dir := filepath.Join(root, "units")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "shop.md"), []byte(shopUnit), 0o644); err != nil {
		t.Fatal(err)
	}
	u := &unitEnvT{env: e, mac: f, dir: dir, home: home, clock: &clock}
	u.hist = history.Open(filepath.Join(root, "sessions.json"), func() time.Time { return *u.clock })
	e.srv.cfg.Now = func() time.Time { return *u.clock }
	e.srv.cfg.UnitsDir, e.srv.cfg.History, e.srv.cfg.Home = dir, u.hist, home
	e.srv.cfg.UnitState = filepath.Join(root, "state", "unit-state.json")
	e.srv.cfg.PromptDir = filepath.Join(root, "prompts")
	e.srv.cfg.PaneOf = func(c string) (string, error) {
		if c == "c-new" {
			return "%7", nil
		}
		return "", errors.New("unknown " + c)
	}
	e.srv.cfg.TTYOf = func(c string) (string, error) {
		if c == "c-new" {
			return "/dev/ttys009", nil
		}
		return "", errors.New("unknown " + c)
	}
	return u
}

func (u *unitEnvT) unitFile(t *testing.T, slug string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(u.dir, slug, "index.md"))
	if err != nil {
		b, err = os.ReadFile(filepath.Join(u.dir, slug+".md")) // not migrated
	}
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func (u *unitEnvT) unitsState(t *testing.T) *UnitsView {
	t.Helper()
	st := u.state(t)
	if st.Units == nil {
		t.Fatal("no units view")
	}
	return st.Units
}

func recentOf(t *testing.T, v *UnitsView, key string) []RecentSession {
	t.Helper()
	for _, g := range v.Groups {
		if g.Key == key {
			if g.Recent == nil {
				t.Fatalf("recent of %s is null", key)
			}
			return g.Recent
		}
	}
	t.Fatalf("no group %s", key)
	return nil
}

func resumeBody(id string) string { return `{"id":"` + id + `"}` }

// ended runs a session in the shop unit and lets it end: the history knows
// it, with launch (nil: no launcher known).
func (u *unitEnvT) ended(t *testing.T, id string, launch *history.Launch) {
	t.Helper()
	u.srv.cfg.LaunchOf = func(x session.Session) *history.Launch { return launch }
	u.snap.Sessions = []session.Session{sess(id, "/workspaces/shop-web", session.Idle, time.Minute)}
	u.srv.Observe()
	u.snap.Sessions = nil
	*u.clock = u.clock.Add(5 * time.Minute)
	u.srv.Observe()
}

// unitState is the unit state of a unit as the server keeps it (the state
// file, not the unit file): its sessions, task links and launch.
func (u *unitEnvT) unitState(t *testing.T, slug string) (sessions []string, links map[string]string, launch map[string]any) {
	t.Helper()
	b, err := os.ReadFile(u.srv.cfg.UnitState)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var st struct {
		Units map[string]struct {
			Sessions     []string          `json:"sessions"`
			TaskSessions map[string]string `json:"task_sessions"`
			Launch       map[string]any    `json:"launch"`
		} `json:"units"`
	}
	if err := json.Unmarshal(b, &st); err != nil {
		t.Fatal(err)
	}
	e := st.Units[slug]
	return e.Sessions, e.TaskSessions, e.Launch
}

// withTaskLink links a session to a task of the shop unit in the unit state
// (replacing the unit's links).
func (u *unitEnvT) withTaskLink(t *testing.T, id, task string) {
	t.Helper()
	st := map[string]any{"version": 1}
	if b, err := os.ReadFile(u.srv.cfg.UnitState); err == nil {
		if err := json.Unmarshal(b, &st); err != nil {
			t.Fatal(err)
		}
	}
	units, _ := st["units"].(map[string]any)
	if units == nil {
		units = map[string]any{}
	}
	shop, _ := units["shop"].(map[string]any)
	if shop == nil {
		shop = map[string]any{}
	}
	shop["task_sessions"] = map[string]string{id: task}
	units["shop"], st["units"] = shop, units
	b, _ := json.Marshal(st)
	if err := os.MkdirAll(filepath.Dir(u.srv.cfg.UnitState), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(u.srv.cfg.UnitState, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestRecentListsEndedSessionsOfAUnit(t *testing.T) {
	u := unitEnv(t)
	launch := &history.Launch{Folders: []string{filepath.Join(u.home, "Projects/shop-web")}, Flags: []string{"--gh"}}
	u.snap.Sessions = []session.Session{sess("11111111-aaaa", "/workspaces/shop-web", session.Busy, time.Minute)}
	u.srv.cfg.LaunchOf = func(session.Session) *history.Launch { return launch }
	u.srv.Observe()
	if r := recentOf(t, u.unitsState(t), "shop"); len(r) != 0 {
		t.Fatalf("still running: %+v", r)
	}
	// Linked to a task, then ended.
	u.snap.Sessions = nil
	*u.clock = u.clock.Add(10 * time.Minute)
	u.withTaskLink(t, "11111111-aaaa", "Write notes")
	r := recentOf(t, u.unitsState(t), "shop")
	if len(r) != 1 || r[0].ID != "11111111-aaaa" || !r[0].Resumable || r[0].Task != "Write notes" || r[0].EndedAt != "2026-12-10T12:00:00Z" {
		t.Fatalf("recent: %+v", r)
	}
	if r[0].Title == "" {
		t.Error("no title")
	}
	// The task is gone: the link is not shown.
	u.withTaskLink(t, "11111111-aaaa", "Gone task")
	if r := recentOf(t, u.unitsState(t), "shop"); r[0].Task != "" {
		t.Errorf("task of a gone task: %q", r[0].Task)
	}
	// The history file is the helper's.
	b, err := os.ReadFile(filepath.Join(filepath.Dir(u.dir), "sessions.json"))
	if err != nil || !strings.Contains(string(b), `"unit": "shop"`) || !strings.Contains(string(b), "--gh") {
		t.Errorf("history file: %v\n%s", err, b)
	}
}

func TestRecentIsAnEmptyListWithoutHistoryOrLaunch(t *testing.T) {
	u := unitEnv(t)
	u.srv.cfg.History = nil
	if r := recentOf(t, u.unitsState(t), "shop"); len(r) != 0 {
		t.Errorf("without history: %+v", r)
	}
	u.srv.cfg.History = u.hist
	// No launcher known and nothing in the unit to start it from: listed, not resumable.
	u.ended(t, "22222222-bbbb", nil)
	r := recentOf(t, u.unitsState(t), "shop")
	if len(r) != 1 || r[0].Resumable {
		t.Fatalf("recent: %+v", r)
	}
}

func TestRecentResumableFromAUnitPreset(t *testing.T) {
	u := unitEnv(t)
	// A preset of the unit whose main folder is the session's repo makes it resumable.
	if err := os.WriteFile(filepath.Join(u.dir, "shop.md"), []byte(strings.Replace(shopUnit, "gone]", `"shop-web --gh"]`, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(u.presetsP, []byte(presetsText+"~/Projects/shop-web  --gh\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	u.ended(t, "22222222-bbbb", nil)
	r := recentOf(t, u.unitsState(t), "shop")
	if len(r) != 1 || !r[0].Resumable {
		t.Fatalf("recent: %+v", r)
	}
}

func TestResumeOpensTheSessionInTmuxAndPutsItBackInTheUnit(t *testing.T) {
	u := unitEnv(t)
	shopWeb, shared := filepath.Join(u.home, "Projects/shop-web"), filepath.Join(u.home, "Projects/shared")
	u.ended(t, "11111111-aaaa", &history.Launch{Folders: []string{shopWeb, shared}, Flags: []string{"--gh"}})
	u.withTaskLink(t, "11111111-aaaa", "Write notes")
	w := u.post("/sessions/resume", resumeBody("11111111-aaaa"))
	m := u.body(t, w)
	if w.Code != 200 || m["ok"] != true || m["state"] == nil {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	got := u.mac.ranWith("tmux send-keys")
	want := "tmux send-keys -t %7 GH_TOKEN=$(tool personal) claude-docker " + shopWeb + " --gh " + shared + " -- --resume 11111111-aaaa Enter"
	if len(got) != 1 || got[0] != want {
		t.Fatalf("send-keys:\n got %v\nwant %s", got, want)
	}
	// Twice in a minute: refused, nothing opens.
	if m := u.body(t, u.post("/sessions/resume", resumeBody("11111111-aaaa"))); m["ok"] != false || !strings.Contains(m["reason"].(string), "already being resumed") {
		t.Errorf("guard: %v", m)
	}
	if n := len(u.mac.ranWith("tmux new-window")); n != 1 {
		t.Errorf("windows: %d", n)
	}
	// The session shows up in the pane: it goes to its unit, with its task.
	x := sess("new", "/workspaces/elsewhere", session.Idle, 0)
	x.ContainerID = "c-new"
	u.snap.Sessions = []session.Session{x}
	st := u.unitsState(t)
	var shop *UnitGroup
	for i := range st.Groups {
		if st.Groups[i].Key == "shop" {
			shop = &st.Groups[i]
		}
	}
	if shop == nil || len(shop.Sessions) != 1 || shop.Sessions[0].ID != "new" || shop.Sessions[0].Task != "Write notes" {
		t.Fatalf("shop: %+v", shop)
	}
	if ss, _, _ := u.unitState(t, "shop"); !reflect.DeepEqual(ss, []string{"new"}) {
		t.Errorf("not in the state's sessions: %v", ss)
	}
	if strings.Contains(u.unitFile(t, "shop"), "sessions:") {
		t.Errorf("the unit file got sessions:\n%s", u.unitFile(t, "shop"))
	}
}

func TestResumeInGhostty(t *testing.T) {
	u := unitEnv(t)
	u.srv.cfg.Terminal = "ghostty"
	u.mac.rules = append(u.mac.rules, [2]string{"osascript", "/dev/ttys009\n"})
	shopWeb := filepath.Join(u.home, "Projects/shop-web")
	u.ended(t, "11111111-aaaa", &history.Launch{Folders: []string{shopWeb}, Flags: []string{}})
	m := u.body(t, u.post("/sessions/resume", resumeBody("11111111-aaaa")))
	if m["ok"] != true || m["where"] != "a new Ghostty tab" {
		t.Fatalf("%v", m)
	}
	got := u.mac.ranWith("osascript")
	if len(got) != 1 || !strings.HasSuffix(got[0], " "+shopWeb+" GH_TOKEN=$(tool personal) claude-docker "+shopWeb+" -- --resume 11111111-aaaa") {
		t.Errorf("osascript: %v", got)
	}
}

func TestResumeRefusals(t *testing.T) {
	u := unitEnv(t)
	inside := filepath.Join(u.home, "Projects/shop-web")
	if err := os.Symlink("/etc", filepath.Join(u.home, "link")); err != nil {
		t.Fatal(err)
	}
	u.ended(t, "11111111-aaaa", &history.Launch{Folders: []string{inside}, Flags: []string{}})
	u.ended(t, "22222222-bbbb", nil)
	// Launches that came into the file by other ways (the helper's, an older home folder).
	*u.clock = u.clock.Add(-time.Hour)
	u.hist.Observe([]history.Seen{
		{ID: "33333333-cccc", Unit: "shop", Launch: &history.Launch{Folders: []string{"/etc"}, Flags: []string{}}},
		{ID: "44444444-dddd", Unit: "shop", Launch: &history.Launch{Folders: []string{inside}, Flags: []string{"--x;reboot"}}},
		{ID: "55555555-eeee", Unit: "shop", Launch: &history.Launch{Folders: []string{filepath.Join(u.home, "link")}, Flags: []string{}}},
		{ID: "66666666-ffff", Unit: "shop", Launch: &history.Launch{Folders: []string{filepath.Join(u.home, "missing")}, Flags: []string{}}},
	})
	*u.clock = u.clock.Add(time.Hour)
	u.hist.Observe(nil)

	for id, want := range map[string]string{
		"nope-nope-nope":             "no record",
		"22222222-bbbb":              "which folders",
		"33333333-cccc":              "inside",
		"44444444-dddd":              "flag looks like",
		"55555555-eeee":              "inside",
		"66666666-ffff":              "does not exist",
		"11111111-aaaa; sudo reboot": "no record",
	} {
		m := u.body(t, u.post("/sessions/resume", resumeBody(id)))
		if m["ok"] != false || !strings.Contains(m["reason"].(string), want) {
			t.Errorf("%s: %v, want %q", id, m, want)
		}
	}
	// Running, and the feed down.
	u.snap.Sessions = []session.Session{sess("11111111-aaaa", "/workspaces/shop-web", session.Busy, 0)}
	if m := u.body(t, u.post("/sessions/resume", resumeBody("11111111-aaaa"))); !strings.Contains(m["reason"].(string), "still running") {
		t.Errorf("running: %v", m)
	}
	u.snap.Sessions = nil
	u.feedErr = errors.New("down")
	if m := u.body(t, u.post("/sessions/resume", resumeBody("11111111-aaaa"))); !strings.Contains(m["reason"].(string), "feed is unreachable") {
		t.Errorf("feed: %v", m)
	}
	u.feedErr = nil
	// Seen moments ago.
	u.srv.cfg.History.Observe([]history.Seen{{ID: "77777777-gggg", Unit: "shop", Launch: &history.Launch{Folders: []string{inside}}}})
	if m := u.body(t, u.post("/sessions/resume", resumeBody("77777777-gggg"))); !strings.Contains(m["reason"].(string), "moments ago") {
		t.Errorf("fresh: %v", m)
	}
	if n := len(u.mac.ranWith("tmux new-window")); n != 0 {
		t.Errorf("something opened: %d", n)
	}
	// An Origin is needed; without a history there is no route.
	if w := u.do("POST", "/sessions/resume", "", "application/json", resumeBody("x")); w.Code != 403 {
		t.Errorf("no origin: %d", w.Code)
	}
	u.srv.cfg.History = nil
	if w := u.post("/sessions/resume", resumeBody("11111111-aaaa")); w.Code != 404 {
		t.Errorf("no history: %d", w.Code)
	}
}

func TestResumeFromTheOldLaunchOfTheUnit(t *testing.T) {
	u := unitEnv(t)
	old := "launch:\n  cwd: " + filepath.Join(u.home, "Projects") + "\n  args: [--gh, shop-web]\n"
	if err := os.WriteFile(filepath.Join(u.dir, "shop.md"), []byte(strings.Replace(shopUnit, "---\n## Open", old+"---\n## Open", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	u.ended(t, "22222222-bbbb", nil)
	if r := recentOf(t, u.unitsState(t), "shop"); len(r) != 1 || !r[0].Resumable {
		t.Fatalf("%+v", r)
	}
	m := u.body(t, u.post("/sessions/resume", resumeBody("22222222-bbbb")))
	got := u.mac.ranWith("tmux send-keys")
	if m["ok"] != true || len(got) != 1 || !strings.Contains(got[0], "claude-docker "+filepath.Join(u.home, "Projects/shop-web")+" --gh -- --resume 22222222-bbbb") {
		t.Errorf("%v %v", m, got)
	}
}

func TestHistoryFollowsAnAutoGroupThatBecomesAUnit(t *testing.T) {
	u := unitEnv(t)
	u.snap.Sessions = []session.Session{sess("11111111-aaaa", "/workspaces/tools", session.Busy, 0)}
	u.srv.cfg.LaunchOf = func(session.Session) *history.Launch { return nil }
	u.srv.Observe()
	if e, _ := u.hist.Get("11111111-aaaa"); e.Unit != "repo:tools" {
		t.Fatalf("unit %q", e.Unit)
	}
	if code, out := u.unitsPost("/units/rename", map[string]any{"key": "repo:tools", "name": "Tools"}); code != 200 || string(out["ok"]) != "true" {
		t.Fatalf("%d %s", code, out["reason"])
	}
	if e, _ := u.hist.Get("11111111-aaaa"); e.Unit != "tools" {
		t.Errorf("unit %q after the rename", e.Unit)
	}
}

func TestObserveFindsTheLauncherByTerminal(t *testing.T) {
	u := unitEnv(t)
	u.srv.cfg.Terminal = "ghostty"
	home := u.home
	u.mac.rules = [][2]string{
		{"ps -A -o pid=", "  101 ttys009 claude-docker " + home + "/Projects/shop-web --gh " + home + "/Projects/shared\n  102 ttys010 claude-docker " + home + "/Projects/web-shop\n"},
		{"lsof", "p1\nn" + home + "\n"},
	}
	x := sess("11111111-aaaa", "/workspaces/shop-web", session.Idle, 0)
	x.ContainerID = "c-new" // runs on /dev/ttys009
	u.snap.Sessions = []session.Session{x}
	u.srv.Observe()
	e, ok := u.hist.Get("11111111-aaaa")
	if !ok || e.Launch == nil || e.Launch.Folders[0] != home+"/Projects/shop-web" || e.Launch.Folders[1] != home+"/Projects/shared" || e.Launch.Flags[0] != "--gh" {
		t.Fatalf("%+v", e)
	}
	// Found once: not looked up again.
	u.mac.ran = nil
	u.srv.Observe()
	if len(u.mac.ranWith("ps")) != 0 {
		t.Errorf("looked up again: %v", u.mac.ran)
	}
	// A launcher outside the home folder is not kept.
	u2 := unitEnv(t)
	u2.srv.cfg.Terminal = "ghostty"
	u2.mac.rules = [][2]string{{"ps -A -o pid=", "  101 ttys009 claude-docker /etc\n"}, {"lsof", "p1\nn/\n"}}
	u2.snap.Sessions = []session.Session{x}
	u2.srv.Observe()
	if e, _ := u2.hist.Get("11111111-aaaa"); e.Launch != nil {
		t.Errorf("kept %+v", e.Launch)
	}
}

func TestObserveNeedsUnitsHistoryAndAFeed(t *testing.T) {
	u := unitEnv(t)
	u.srv.cfg.LaunchOf = func(session.Session) *history.Launch { return nil }
	u.snap.Sessions = []session.Session{sess("11111111-aaaa", "/workspaces/shop-web", session.Busy, 0)}
	u.feedErr = errors.New("down")
	u.srv.Observe()
	u.feedErr = nil
	if _, ok := u.hist.Get("11111111-aaaa"); ok {
		t.Error("observed with the feed down")
	}
	u.srv.cfg.UnitsDir = ""
	u.srv.Observe()
	if _, ok := u.hist.Get("11111111-aaaa"); ok {
		t.Error("observed without units")
	}
}

// --- presets of a unit

func (u *unitEnvT) presetsFor(t *testing.T, key string) *UnitPresets {
	t.Helper()
	w := u.do("GET", "/presets?unit="+key, "", "", "")
	var b PresetsBody
	if err := json.Unmarshal(w.Body.Bytes(), &b); err != nil || w.Code != 200 {
		t.Fatalf("%d %v %s", w.Code, err, w.Body)
	}
	return b.Unit
}

func labels(vs []PresetView) string {
	var out []string
	for _, v := range vs {
		out = append(out, v.Label)
	}
	return strings.Join(out, "|")
}

func TestPresetsOfAUnitComeFirst(t *testing.T) {
	u := unitEnv(t)
	if err := os.WriteFile(u.presetsP, []byte(presetsText+"~/Projects/web-shop  --yolo\nshared  ~/Projects/shared\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Names and labels both match; "gone" matches nothing; the order is the unit's.
	up := u.presetsFor(t, "shop")
	if up == nil || up.Key != "shop" || labels(up.Presets) != "billing|web-shop --yolo" || labels(up.Other) != "shared" {
		t.Fatalf("%+v", up)
	}
	if up.Launch != nil {
		t.Errorf("launch %+v", up.Launch)
	}
	// Plain /presets still lists all of them and has no unit part; a group without a file has everything as "other".
	if b := u.presets(t); len(b.Presets) != 3 || b.Unit != nil {
		t.Errorf("plain: %+v", b)
	}
	if up := u.presetsFor(t, "repo:tools"); len(up.Presets) != 0 || labels(up.Other) != "billing|web-shop --yolo|shared" {
		t.Errorf("auto: %+v", up)
	}
}

func TestOldLaunchOfAUnitIsASuggestion(t *testing.T) {
	u := unitEnv(t)
	old := "launch:\n  folders: [~/Projects/shop-web]\n  flags: [--gh]\n"
	if err := os.WriteFile(filepath.Join(u.dir, "shop.md"), []byte(strings.Replace(shopUnit, "---\n## Open", old+"---\n## Open", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	up := u.presetsFor(t, "shop")
	if up.Launch == nil || up.Launch.Label != "shop-web --gh" || up.Launch.Folder != "~/Projects/shop-web" || len(up.Launch.Options) != 1 {
		t.Fatalf("%+v", up.Launch)
	}
	// It starts from the unit without a question, though no launcher runs it now;
	// elsewhere it is a launch typed in the form: the Mac asks first.
	c := &confirmFake{answer: false}
	u.srv.cfg.Confirm = c.fn
	body := `{"suggestion":{"folder":"~/Projects/shop-web","options":["--gh"]},"unit":"shop"}`
	if m := u.body(t, u.post("/sessions/new", body)); m["ok"] != true || len(c.asked) != 0 {
		t.Fatalf("%v %v", m, c.asked)
	}
	body = `{"suggestion":{"folder":"~/Projects/shop-web","options":["--gh"]}}`
	if m := u.body(t, u.post("/sessions/new", body)); m["ok"] != false || len(c.asked) != 1 {
		t.Errorf("without the unit: %v %v", m, c.asked)
	}
}

func TestATypedLaunchStartsOnceTheMacSaysYes(t *testing.T) {
	u := unitEnv(t)
	body := `{"suggestion":{"folder":"~/Projects/shared","options":["--yolo","~/Projects/web-shop"]},"unit":"shop"}`
	for _, c := range []*confirmFake{{answer: false}, {err: errors.New("osascript: no")}} {
		u.srv.cfg.Confirm = c.fn
		m := u.body(t, u.post("/sessions/new", body))
		if m["ok"] != false || !strings.Contains(m["reason"].(string), "Mac") || len(u.mac.ranWith("tmux new-window")) != 0 {
			t.Errorf("%+v: %v", c, m)
		}
		if strings.Contains(u.unitFile(t, "shop"), "launch:") {
			t.Error("launch written for a start that did not happen")
		}
		if _, _, l := u.unitState(t, "shop"); l != nil {
			t.Errorf("launch in the state for a start that did not happen: %v", l)
		}
	}
	c := &confirmFake{answer: true}
	u.srv.cfg.Confirm = c.fn
	if m := u.body(t, u.post("/sessions/new", body)); m["ok"] != true {
		t.Fatalf("%v", m)
	}
	want := "Start this session?\n\nclaude-docker ~/Projects/shared --yolo ~/Projects/web-shop"
	if len(c.asked) != 1 || c.asked[0] != want {
		t.Errorf("asked %q", c.asked)
	}
	// It is the unit's launch now: the next start asks nothing.
	c.asked = nil
	if m := u.body(t, u.post("/sessions/new", body)); m["ok"] != true || len(c.asked) != 0 {
		t.Errorf("again: %v %v", m, c.asked)
	}
	// A flag value is no folder: refused before the Mac asks (write --model=opus).
	if m := u.body(t, u.post("/sessions/new", `{"suggestion":{"folder":"~/Projects/shared","options":["--model","opus"]}}`)); m["ok"] != false || len(c.asked) != 0 {
		t.Errorf("flag value: %v %v", m, c.asked)
	}
	// A flag value with a path, which the roots check would not see: only from a preset.
	for _, o := range []string{"--volume=/:/host", "--cfg=~/x"} {
		b := `{"suggestion":{"folder":"~/Projects/shared","options":["` + o + `"]}}`
		if m := u.body(t, u.post("/sessions/new", b)); m["ok"] != false || !strings.Contains(m["reason"].(string), "only from a preset") || len(c.asked) != 0 {
			t.Errorf("%s: %v %v", o, m, c.asked)
		}
	}
	// One question at a time.
	u.srv.asking.Store(true)
	other := `{"suggestion":{"folder":"~/Projects/shared","options":["--other"]}}`
	if m := u.body(t, u.post("/sessions/new", other)); m["ok"] != false || !strings.Contains(m["reason"].(string), "waits for an answer") || len(c.asked) != 0 {
		t.Errorf("second dialog: %v %v", m, c.asked)
	}
	u.srv.asking.Store(false)
	// An unknown unit is refused before the Mac asks.
	if m := u.body(t, u.post("/sessions/new", strings.Replace(body, `"shop"`, `"nope"`, 1))); m["ok"] != false || len(c.asked) != 0 {
		t.Errorf("unknown unit: %v %v", m, c.asked)
	}
}

func TestLaunchOfAUnitThatAPresetStartsSelectsThatPreset(t *testing.T) {
	u := unitEnv(t)
	extra := "~/Projects/web-shop  --yolo\nshared  ~/Projects/shared\nboth  /Users/me/Projects/shop-web  --gh  /Users/me/Projects/shared  --yolo\n"
	if err := os.WriteFile(u.presetsP, []byte(presetsText+extra), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ launch, presets, other string }{
		// A preset the unit does not list: first among the unit's presets.
		{"launch:\n  folders: [/Users/me/Projects/shared]\n  flags: []\n", "shared|billing|web-shop --yolo", "both"},
		// One the unit lists further down: first.
		{"launch:\n  folders: [/Users/me/Projects/web-shop]\n  flags: [--yolo]\n", "web-shop --yolo|billing", "shared|both"},
		// Flags and extra folders mixed in the preset: the same launch.
		{"launch:\n  folders: [/Users/me/Projects/shop-web, /Users/me/Projects/shared]\n  flags: [--gh, --yolo]\n", "both|billing|web-shop --yolo", "shared"},
	} {
		text := strings.Replace(shopUnit, "---\n## Open", c.launch+"---\n## Open", 1)
		if err := os.WriteFile(filepath.Join(u.dir, "shop.md"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		up := u.presetsFor(t, "shop")
		if up.Launch != nil || labels(up.Presets) != c.presets || labels(up.Other) != c.other {
			t.Errorf("%q: launch %+v, presets %q, other %q", c.launch, up.Launch, labels(up.Presets), labels(up.Other))
		}
	}
	// The repos come along for a default; an auto group has its repo.
	if up := u.presetsFor(t, "shop"); strings.Join(up.Repos, ",") != "shop-web" {
		t.Errorf("repos %v", up.Repos)
	}
	if up := u.presetsFor(t, "repo:tools"); strings.Join(up.Repos, ",") != "tools" {
		t.Errorf("auto repos %v", up.Repos)
	}
}

func TestSavePresetFromAUnit(t *testing.T) {
	u := unitEnv(t)
	body := `{"name":"checkout","folder":"~/Projects/shop-web","options":["--gh"],"unit":"shop"}`
	m := u.body(t, u.post("/presets/save", body))
	if m["ok"] != true || m["state"] == nil || m["presets"] == nil {
		t.Fatalf("%v", m)
	}
	if !strings.Contains(u.file(t), "checkout  ~/Projects/shop-web  --gh") {
		t.Errorf("file:\n%s", u.file(t))
	}
	if !strings.Contains(u.unitFile(t, "shop"), "gone, checkout]") {
		t.Errorf("unit:\n%s", u.unitFile(t, "shop"))
	}
	// Without a name the label joins the unit. A group without a file becomes one.
	body = `{"folder":"~/Projects/shared","options":[],"unit":"repo:tools"}`
	u.snap.Sessions = []session.Session{sess("t1", "/workspaces/tools", session.Idle, 0)}
	if m := u.body(t, u.post("/presets/save", body)); m["ok"] != true {
		t.Fatalf("%v", m)
	}
	if !strings.Contains(u.unitFile(t, "tools"), "presets: [shared]") {
		t.Errorf("tools:\n%s", u.unitFile(t, "tools"))
	}
	// An unknown unit: the preset is saved, and the answer says so.
	body = `{"name":"other","folder":"~/Projects/shared","unit":"nope"}`
	m = u.body(t, u.post("/presets/save", body))
	if m["ok"] != false || !strings.Contains(m["reason"].(string), "saved, but") || !strings.Contains(u.file(t), "other  ~/Projects/shared") {
		t.Errorf("%v", m)
	}
	// No units folder.
	u.srv.cfg.UnitsDir = ""
	if w := u.post("/presets/save", `{"name":"x","folder":"~/Projects/shared","unit":"shop"}`); w.Code != 400 {
		t.Errorf("%d", w.Code)
	}
}

// --- starting a session for a unit and task

func newBody(extra string) string {
	return `{"preset":{"line":2,"raw":"` + billingRaw + `"}` + extra + `}`
}

func TestNewSessionForAUnitTaskWithAPrompt(t *testing.T) {
	u := unitEnv(t, sess("old", "/workspaces/x", session.Idle, time.Hour))
	task := `"task":{"line":1,"raw":"(Jan) Fix the cart (due 2026-12-15)"}`
	m := u.body(t, u.post("/sessions/new", newBody(`,"unit":"shop",`+task+`,"prompt":"Fix the cart.\nStart with the tests."`)))
	if m["ok"] != true || m["state"] == nil {
		t.Fatalf("%v", m)
	}
	got := u.mac.ranWith("tmux send-keys")
	if len(got) != 1 || !strings.Contains(got[0], ` --gh -- "$(cat `) || strings.Contains(got[0], "Fix the cart") {
		t.Fatalf("send-keys: %v", got)
	}
	// The prompt is in a private file; the shell removes it.
	files, _ := filepath.Glob(filepath.Join(u.srv.cfg.PromptDir, "prompt-*.txt"))
	if len(files) != 1 {
		t.Fatalf("files %v", files)
	}
	if b, _ := os.ReadFile(files[0]); string(b) != "Fix the cart. Start with the tests." {
		t.Errorf("prompt %q", b)
	}
	if fi, _ := os.Stat(files[0]); fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", fi.Mode())
	}
	if !strings.Contains(got[0], files[0]+"; rm -f "+files[0]) {
		t.Errorf("not %s in %s", files[0], got[0])
	}
	// The session shows up in the pane of the start: it goes to the unit, linked to the task.
	x := sess("new", "/workspaces/billing-api", session.Idle, 0)
	x.ContainerID = "c-new"
	u.snap.Sessions = append(u.snap.Sessions, x)
	var shop *UnitGroup
	for _, g := range u.unitsState(t).Groups {
		g := g
		if g.Key == "shop" {
			shop = &g
		}
	}
	if shop == nil || len(shop.Sessions) != 1 || shop.Sessions[0].ID != "new" || shop.Sessions[0].Task != "Fix the cart" {
		t.Fatalf("shop %+v", shop)
	}
	ss, links, launch := u.unitState(t, "shop")
	if !reflect.DeepEqual(ss, []string{"new"}) || !reflect.DeepEqual(links, map[string]string{"new": "Fix the cart"}) {
		t.Errorf("state: sessions %v, links %v", ss, links)
	}
	if got := u.unitFile(t, "shop"); strings.Contains(got, "sessions:") || strings.Contains(got, "task_sessions:") || strings.Contains(got, "launch:") {
		t.Errorf("runtime state in the unit file:\n%s", got)
	}
	// The start is the unit's launch now: absolute folders and the flags.
	if want := map[string]any{"folders": []any{"/Users/me/Projects/billing-api"}, "flags": []any{"--gh"}}; !reflect.DeepEqual(launch, want) { // the presets file's ~
		t.Errorf("launch %v, want %v", launch, want)
	}
}

func TestStartWithAFlagValueLeavesTheLaunchAlone(t *testing.T) {
	u := unitEnv(t)
	if err := os.WriteFile(u.presetsP, []byte(presetsText+"model  /Users/me/Projects/shop-web  --model opus\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f := u.presets(t)
	var line int
	var raw string
	for _, p := range f.Presets {
		if p.Name == "model" {
			line, raw = p.Line, p.Raw
		}
	}
	body := fmt.Sprintf(`{"preset":{"line":%d,"raw":%q},"unit":"shop"}`, line, raw)
	if m := u.body(t, u.post("/sessions/new", body)); m["ok"] != true {
		t.Fatalf("%v", m)
	}
	// "opus" is no folder: the launch would come back as --model with a folder opus.
	if got := u.unitFile(t, "shop"); strings.Contains(got, "launch:") {
		t.Errorf("launch written:\n%s", got)
	}
	if _, _, l := u.unitState(t, "shop"); l != nil {
		t.Errorf("launch in the state: %v", l)
	}
}

func TestNewSessionForAnAutoGroupMakesNoUnit(t *testing.T) {
	u := unitEnv(t, sess("old", "/workspaces/tools", session.Idle, time.Hour))
	if m := u.body(t, u.post("/sessions/new", newBody(`,"unit":"repo:tools"`))); m["ok"] != true {
		t.Fatalf("%v", m)
	}
	for _, p := range []string{"tools.md", "tools"} {
		if _, err := os.Stat(filepath.Join(u.dir, p)); err == nil {
			t.Error("a start made a unit file", p)
		}
	}
	for _, g := range u.unitsState(t).Groups {
		if g.Key == "tools" {
			t.Error("the group became a unit")
		}
	}
	if got := u.mac.ranWith("tmux send-keys"); len(got) != 1 || strings.Contains(got[0], " -- ") {
		t.Errorf("%v", u.mac.ran)
	}
}

func TestStartInAnAutoGroupKeepsItsLaunchForTheNextStart(t *testing.T) {
	u := unitEnv(t, sess("old", "/workspaces/tools", session.Idle, time.Hour))
	if m := u.body(t, u.post("/sessions/new", newBody(`,"unit":"repo:tools"`))); m["ok"] != true {
		t.Fatalf("%v", m)
	}
	_, _, launch := u.unitState(t, "repo:tools")
	if launch == nil {
		t.Fatal("the group's launch is not in the state")
	}
	// Nothing is a preset here, so the launch shows as the suggestion.
	if up := u.srv.unitPresets("repo:tools", nil); up.Launch == nil || !strings.Contains(up.Launch.Folder, "billing-api") {
		t.Fatalf("suggestion %+v", up.Launch)
	}
	if !u.srv.unitLaunchIs("repo:tools", "/Users/me/Projects/billing-api", []string{"--gh"}) {
		t.Error("the group's launch is not found")
	}
	// The owner names the group: the suggestion follows it.
	if m := u.body(t, u.post("/units/rename", `{"key":"repo:tools","name":"Tools"}`)); m["ok"] != true {
		t.Fatalf("%v", m)
	}
	if up := u.srv.unitPresets("tools", nil); up.Launch == nil {
		t.Error("the unit lost the launch of its group")
	}
	if _, _, l := u.unitState(t, "repo:tools"); l != nil {
		t.Errorf("the group's key keeps its launch: %v", l)
	}
}

func TestNewSessionForAUnitIsCheckedBeforeAnythingOpens(t *testing.T) {
	u := unitEnv(t)
	for name, c := range map[string]struct{ body, want string }{
		"unknown unit":  {newBody(`,"unit":"nope"`), "unknown unit"},
		"stale task":    {newBody(`,"unit":"shop","task":{"line":1,"raw":"changed"}`), "task changed"},
		"prompt long":   {newBody(`,"prompt":"` + strings.Repeat("x", MaxPrompt+1) + `"`), "at most 4000"},
		"prompt escape": {newBody(`,"prompt":"a\u001bb"`), "control characters"},
	} {
		w := u.post("/sessions/new", c.body)
		m := u.body(t, w)
		if w.Code != 200 || m["ok"] != false || !strings.Contains(m["reason"].(string), c.want) {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
	if w := u.post("/sessions/new", newBody(`,"task":{"line":1,"raw":"x"}`)); w.Code != 400 {
		t.Errorf("task without unit: %d", w.Code)
	}
	u.feedErr = errors.New("down")
	if m := u.body(t, u.post("/sessions/new", newBody(`,"unit":"shop"`))); !strings.Contains(m["reason"].(string), "feed is unreachable") {
		t.Errorf("feed: %v", m)
	}
	u.feedErr = nil
	if n := len(u.mac.ranWith("tmux")); n != 0 {
		t.Errorf("something opened: %v", u.mac.ran)
	}
	if files, _ := filepath.Glob(filepath.Join(u.srv.cfg.PromptDir, "*")); len(files) != 0 {
		t.Errorf("prompt files: %v", files)
	}
	// A prompt whose tab does not open leaves no file behind.
	u.mac.errs["tmux new-window"] = errors.New("no server")
	if m := u.body(t, u.post("/sessions/new", newBody(`,"prompt":"hi"`))); m["ok"] != false {
		t.Fatalf("%v", m)
	}
	if files, _ := filepath.Glob(filepath.Join(u.srv.cfg.PromptDir, "*")); len(files) != 0 {
		t.Errorf("prompt files after failure: %v", files)
	}
}

func TestNewSessionForAUnitInGhosttyWithoutATTY(t *testing.T) {
	u := unitEnv(t)
	u.srv.cfg.Terminal = "ghostty"
	u.mac.rules = append(u.mac.rules, [2]string{"osascript", "ok\n"})
	m := u.body(t, u.post("/sessions/new", newBody(`,"unit":"shop"`)))
	if m["ok"] != true || !strings.Contains(m["where"].(string), "cannot be assigned to its unit") {
		t.Errorf("%v", m)
	}
}

func TestPromptFilesAreSwept(t *testing.T) {
	u := unitEnv(t)
	dir := u.srv.cfg.PromptDir
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	oldF, newF := filepath.Join(dir, "prompt-old.txt"), filepath.Join(dir, "prompt-new.txt")
	for _, f := range []string{oldF, newF} {
		if err := os.WriteFile(f, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	past := time.Now().Add(-2 * PromptMaxAge)
	if err := os.Chtimes(oldF, past, past); err != nil {
		t.Fatal(err)
	}
	u.srv.SweepPrompts()
	if _, err := os.Stat(oldF); err == nil {
		t.Error("old file kept")
	}
	if _, err := os.Stat(newF); err != nil {
		t.Error("new file removed")
	}
}

func TestCheckPrompt(t *testing.T) {
	if got, err := checkPrompt("  a\nb\n"); err != nil || got != "a b" {
		t.Errorf("%q %v", got, err)
	}
	for _, bad := range []string{"a\x00b", "a b", "a\tb"} {
		if _, err := checkPrompt(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	if _, err := checkPrompt(strings.Repeat("é", MaxPrompt)); err != nil {
		t.Errorf("counted in bytes: %v", err)
	}
}

// --- session routes

func (u *unitEnvT) session(method, path, host, origin, body string) (int, map[string]any) {
	r := u.env.do2(method, path, host, origin, body)
	var m map[string]any
	_ = json.Unmarshal(r.Body.Bytes(), &m)
	return r.Code, m
}

func TestSessionRoutes(t *testing.T) {
	u := unitEnv(t, sess("11111111-aaaa", "/workspaces/shop-web", session.Busy, 0), sess("tools-id", "/workspaces/tools", session.Busy, 0))
	code, m := u.session("GET", "/session/tasks?id=11111111-aaaa", host, "", "")
	if code != 200 || m["ok"] != true || m["unit"] != "Shop checkout" || m["slug"] != "shop" {
		t.Fatalf("%d %v", code, m)
	}
	tasks := m["tasks"].([]any)
	first := tasks[0].(map[string]any)
	if len(tasks) != 2 || first["text"] != "Fix the cart" || first["owner"] != "Jan" || first["due"] != "2026-12-15" || first["line"] != float64(1) {
		t.Fatalf("tasks %v", tasks)
	}
	// Add, then done by line and raw.
	code, m = u.session("POST", "/session/tasks/add", host, "", `{"id":"11111111-aaaa","tasks":["Check the stock",{"text":"Ask Sam","owner":"Sam"}]}`)
	if code != 200 || m["ok"] != true || len(m["tasks"].([]any)) != 4 {
		t.Fatalf("%d %v", code, m)
	}
	code, m = u.session("POST", "/session/tasks/done", host, "", `{"id":"11111111-aaaa","line":2,"raw":"Write notes"}`)
	if m["ok"] != true || len(m["tasks"].([]any)) != 3 {
		t.Fatalf("%d %v", code, m)
	}
	code, m = u.session("POST", "/session/tasks/update", host, "", `{"id":"11111111-aaaa","changes":[{"line":1,"raw":"(Jan) Fix the cart (due 2026-12-15)","action":"edit","task":"Fix the cart totals"},{"line":4,"raw":"(Sam) Ask Sam","action":"remove"}]}`)
	if m["ok"] != true || len(m["tasks"].([]any)) != 2 {
		t.Fatalf("%d %v", code, m)
	}
	if f := u.unitFile(t, "shop"); !strings.Contains(f, "- [ ] Fix the cart totals") || strings.Contains(f, "Ask Sam") || !strings.Contains(f, "- [x] Write notes") {
		t.Errorf("file:\n%s", f)
	}
	// Reasons come back as ok:false, with 200.
	for _, c := range []struct{ method, path, body, want string }{
		{"GET", "/session/tasks", "", "'id' is missing"},
		{"GET", "/session/tasks?id=nope", "", "feed does not list"},
		{"GET", "/session/tasks?id=tools-id", "", "not in a context unit"},
		{"POST", "/session/tasks/add", `{"id":"tools-id","tasks":["x"]}`, "not in a context unit"},
		{"POST", "/session/tasks/done", `{"id":"11111111-aaaa","line":1,"raw":"stale"}`, "changed"},
	} {
		code, m := u.session(c.method, c.path, host, "", c.body)
		if code != 200 || m["ok"] != false || !strings.Contains(m["reason"].(string), c.want) {
			t.Errorf("%s %s: %d %v", c.method, c.path, code, m)
		}
	}
	u.feedErr = errors.New("down")
	if _, m := u.session("GET", "/session/tasks?id=11111111-aaaa", host, "", ""); m["ok"] != false || !strings.Contains(m["reason"].(string), "feed is unreachable") {
		t.Errorf("feed down: %v", m)
	}
	u.feedErr = nil
}

func TestSessionRoutesRefuseBrowsersAndForeignHosts(t *testing.T) {
	u := unitEnv(t, sess("11111111-aaaa", "/workspaces/shop-web", session.Busy, 0))
	post := `{"id":"11111111-aaaa","tasks":["x"]}`
	// Any Origin, even an allowed one, is refused: a browser always sends one.
	for _, o := range []string{"http://127.0.0.1:47232", "http://127.0.0.1:8000", "http://evil.example"} {
		if code, _ := u.session("GET", "/session/tasks?id=11111111-aaaa", host, o, ""); code != 403 {
			t.Errorf("GET with %s: %d", o, code)
		}
		if code, _ := u.session("POST", "/session/tasks/add", host, o, post); code != 403 {
			t.Errorf("POST with %s: %d", o, code)
		}
	}
	if code, _ := u.session("GET", "/session/tasks?id=11111111-aaaa", "evil.example:47232", "", ""); code != 403 {
		t.Errorf("foreign host: %d", code)
	}
	// The container reaches the host by this name; only the session routes accept it.
	if code, m := u.session("GET", "/session/tasks?id=11111111-aaaa", "host.docker.internal:47232", "", ""); code != 200 || m["ok"] != true {
		t.Errorf("from a container: %d %v", code, m)
	}
	if code, _ := u.session("GET", "/state", "host.docker.internal:47232", "", ""); code != 403 {
		t.Errorf("state from a container: %d", code)
	}
	if code, _ := u.session("GET", "/session/tasks?id=x", "host.docker.internal:9999", "", ""); code != 403 {
		t.Errorf("other port: %d", code)
	}
	// Method, body type, size, shape.
	if code, _ := u.session("POST", "/session/tasks", host, "", post); code != 405 {
		t.Errorf("POST on the GET route: %d", code)
	}
	if code, _ := u.session("GET", "/session/tasks/add", host, "", ""); code != 405 {
		t.Errorf("GET on a POST route: %d", code)
	}
	r := u.do("POST", "/session/tasks/add", "", "text/plain", post)
	if r.Code != 415 {
		t.Errorf("content type: %d", r.Code)
	}
	if code, _ := u.session("POST", "/session/tasks/add", host, "", "null"); code != 400 {
		t.Errorf("null: %d", code)
	}
	if code, _ := u.session("POST", "/session/tasks/done", host, "", `{"id":"`+strings.Repeat("x", 5000)+`"}`); code != 413 {
		t.Errorf("done over 4 KiB: %d", code)
	}
	big := `{"id":"11111111-aaaa","tasks":["` + strings.Repeat("x", 20000) + `"]}`
	if code, m := u.session("POST", "/session/tasks/add", host, "", big); code != 200 || m["ok"] != false {
		t.Errorf("add up to 32 KiB: %d %v", code, m) // refused by the task length, not the body limit
	}
	// Without a units folder the routes are not there.
	u.srv.cfg.UnitsDir = ""
	if code, _ := u.session("GET", "/session/tasks?id=x", host, "", ""); code != 404 {
		t.Errorf("no units: %d", code)
	}
}

// --- sync

func syncEnv(t *testing.T, run func(ctx context.Context, command string) (string, error)) *unitEnvT {
	u := unitEnv(t)
	u.srv.cfg.SyncCommand = "sync-units --now"
	u.srv.cfg.SyncRun = run
	return u
}

func syncOf(t *testing.T, st State) *SyncStatus {
	t.Helper()
	if st.Sync == nil {
		t.Fatal("sync is null")
	}
	return st.Sync
}

func TestSyncNow(t *testing.T) {
	var ran []string
	u := syncEnv(t, func(ctx context.Context, command string) (string, error) {
		ran = append(ran, command)
		return "pushed 3 files\n{\"result\": \"3 units synced\", \"mr\": {\"iid\": 12, \"url\": \"https://git.example.com/notes/-/merge_requests/12\"}}\n", nil
	})
	s := syncOf(t, u.state(t))
	if s.Running || s.LastRun != nil || s.Error != nil || s.MR != nil || s.Next != nil {
		t.Errorf("before: %+v", s)
	}
	m := u.body(t, u.post("/sync/now", `{}`))
	if m["ok"] != true || len(ran) != 1 || ran[0] != "sync-units --now" {
		t.Fatalf("%v %v", m, ran)
	}
	var st State
	b, _ := json.Marshal(m["state"])
	_ = json.Unmarshal(b, &st)
	s = syncOf(t, st)
	if s.LastRun == nil || *s.LastRun != "2026-12-10T12:00:00" || *s.Result != "3 units synced" || s.Error != nil || s.MR == nil || s.MR.IID != 12 {
		t.Errorf("after: %+v", s)
	}
	// A plain last line is the result as it is.
	u.srv.cfg.SyncRun = func(context.Context, string) (string, error) { return "nothing to sync\n", nil }
	u.post("/sync/now", `{}`)
	if s := syncOf(t, u.state(t)); *s.Result != "nothing to sync" || s.MR != nil {
		t.Errorf("plain: %+v", s)
	}
}

func TestSyncFailureAndTimeout(t *testing.T) {
	u := syncEnv(t, func(context.Context, string) (string, error) {
		return "", errors.New("fatal: not a git repository\nmore")
	})
	m := u.body(t, u.post("/sync/now", `{}`))
	if m["ok"] != true { // the request worked; the sync failed
		t.Fatalf("%v", m)
	}
	s := syncOf(t, u.state(t))
	if s.Error == nil || *s.Error != "fatal: not a git repository" || s.LastRun != nil || s.Running {
		t.Errorf("%+v", s)
	}
	// A later success clears the error and sets the time.
	u.srv.cfg.SyncRun = func(context.Context, string) (string, error) { return "ok", nil }
	u.post("/sync/now", `{}`)
	if s := syncOf(t, u.state(t)); s.Error != nil || s.LastRun == nil {
		t.Errorf("%+v", s)
	}
	// The command is stopped after the timeout.
	u.srv.cfg.SyncTimeout = 20 * time.Millisecond
	u.srv.cfg.SyncRun = func(ctx context.Context, _ string) (string, error) {
		<-ctx.Done()
		return "", ctx.Err()
	}
	u.post("/sync/now", `{}`)
	if s := syncOf(t, u.state(t)); s.Error == nil || !strings.Contains(*s.Error, "timed out") || s.Running {
		t.Errorf("timeout: %+v", s)
	}
}

func TestSyncRunsOneAtATimeAndNeedsACommand(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	u := syncEnv(t, func(context.Context, string) (string, error) {
		close(started)
		<-release
		return "done", nil
	})
	done := make(chan map[string]any)
	go func() { done <- u.body(t, u.post("/sync/now", `{}`)) }()
	<-started
	if s := syncOf(t, u.state(t)); !s.Running {
		t.Error("not running")
	}
	if m := u.body(t, u.post("/sync/now", `{}`)); m["ok"] != false || !strings.Contains(m["reason"].(string), "already running") {
		t.Errorf("second: %v", m)
	}
	close(release)
	if m := <-done; m["ok"] != true {
		t.Errorf("first: %v", m)
	}
	// Without a command: state.sync is null and the route says so.
	u.srv.cfg.SyncCommand = ""
	if st := u.state(t); st.Sync != nil {
		t.Errorf("sync %+v", st.Sync)
	}
	if m := u.body(t, u.post("/sync/now", `{}`)); m["ok"] != false || !strings.Contains(m["reason"].(string), "sync_command") {
		t.Errorf("no command: %v", m)
	}
	if w := u.do("POST", "/sync/now", "", "application/json", "{}"); w.Code != 403 {
		t.Errorf("no origin: %d", w.Code)
	}
}

func TestRunShell(t *testing.T) {
	out, err := runShell(context.Background(), "echo one; echo two")
	if err != nil || out != "one\ntwo\n" {
		t.Errorf("%q %v", out, err)
	}
	if _, err := runShell(context.Background(), "echo 'bad thing' >&2; exit 3"); err == nil || firstLine(err.Error()) != "bad thing" {
		t.Errorf("%v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := runShell(ctx, "sleep 5"); err == nil {
		t.Error("not stopped")
	}
}

func TestResumeWithOtherFoldersAndFlags(t *testing.T) {
	u := unitEnv(t)
	shopWeb, shared := filepath.Join(u.home, "Projects/shop-web"), filepath.Join(u.home, "Projects/shared")
	u.ended(t, "11111111-aaaa", &history.Launch{Folders: []string{shopWeb}, Flags: []string{"--gh"}})
	body := `{"id":"11111111-aaaa","folders":["~/Projects/shop-web","~/Projects/shared"],"flags":["--gh","--yolo"]}`
	m := u.body(t, u.post("/sessions/resume", body))
	if m["ok"] != true {
		t.Fatalf("%v", m)
	}
	got := u.mac.ranWith("tmux send-keys")
	want := "tmux send-keys -t %7 GH_TOKEN=$(tool personal) claude-docker " + shopWeb + " --gh --yolo " + shared + " -- --resume 11111111-aaaa Enter"
	if len(got) != 1 || got[0] != want {
		t.Fatalf("send-keys:\n got %v\nwant %s", got, want)
	}
}

func TestResumeWithGivenFoldersNeedsNoKnownLaunch(t *testing.T) {
	u := unitEnv(t)
	shopWeb := filepath.Join(u.home, "Projects/shop-web")
	u.ended(t, "22222222-bbbb", nil)
	if m := u.body(t, u.post("/sessions/resume", resumeBody("22222222-bbbb"))); m["ok"] != false {
		t.Fatalf("unknown launch should refuse: %v", m)
	}
	m := u.body(t, u.post("/sessions/resume", `{"id":"22222222-bbbb","folders":["~/Projects/shop-web"],"flags":[]}`))
	got := u.mac.ranWith("tmux send-keys")
	if m["ok"] != true || len(got) != 1 || !strings.Contains(got[0], "claude-docker "+shopWeb+" -- --resume 22222222-bbbb") {
		t.Errorf("%v %v", m, got)
	}
}

func TestResumeGivenLaunchIsChecked(t *testing.T) {
	u := unitEnv(t)
	shopWeb := filepath.Join(u.home, "Projects/shop-web")
	u.ended(t, "11111111-aaaa", &history.Launch{Folders: []string{shopWeb}, Flags: []string{}})
	for name, body := range map[string]string{
		"outside the roots": `{"id":"11111111-aaaa","folders":["/etc"],"flags":[]}`,
		"missing folder":    `{"id":"11111111-aaaa","folders":["~/Projects/nope"],"flags":[]}`,
		"no folders":        `{"id":"11111111-aaaa","folders":[],"flags":["--yolo"]}`,
		"bad flag":          `{"id":"11111111-aaaa","folders":["~/Projects/shop-web"],"flags":["yolo; rm"]}`,
	} {
		if m := u.body(t, u.post("/sessions/resume", body)); m["ok"] != false {
			t.Errorf("%s: %v", name, m)
		}
	}
	if n := len(u.mac.ranWith("tmux new-window")); n != 0 {
		t.Errorf("windows opened: %d", n)
	}
}

func TestLaunchIsExposedForEndedAndLiveSessions(t *testing.T) {
	u := unitEnv(t)
	shopWeb, shared := filepath.Join(u.home, "Projects/shop-web"), filepath.Join(u.home, "Projects/shared")
	u.ended(t, "11111111-aaaa", &history.Launch{Folders: []string{shopWeb, shared}, Flags: []string{"--gh"}})
	r := recentOf(t, u.unitsState(t), "shop")
	if len(r) != 1 || r[0].Launch == nil || strings.Join(r[0].Launch.Folders, " ") != "~/Projects/shop-web ~/Projects/shared" || strings.Join(r[0].Launch.Flags, " ") != "--gh" {
		t.Fatalf("recent launch: %+v", r)
	}
	// A live session carries its launch too; unknown stays null.
	u.srv.cfg.LaunchOf = func(x session.Session) *history.Launch {
		if x.ID == "33333333-cccc" {
			return &history.Launch{Folders: []string{shopWeb}, Flags: []string{"--yolo"}}
		}
		return nil
	}
	u.snap.Sessions = []session.Session{
		sess("33333333-cccc", "/workspaces/shop-web", session.Idle, time.Minute),
		sess("44444444-dddd", "/workspaces/shop-web", session.Idle, time.Minute),
	}
	u.srv.Observe()
	var live = map[string]*LaunchView{}
	for _, g := range u.unitsState(t).Groups {
		for _, x := range g.Sessions {
			live[x.ID] = x.Launch
		}
	}
	if l := live["33333333-cccc"]; l == nil || strings.Join(l.Folders, " ") != "~/Projects/shop-web" || strings.Join(l.Flags, " ") != "--yolo" {
		t.Errorf("live launch: %+v", live)
	}
	if live["44444444-dddd"] != nil {
		t.Errorf("unknown launch should be null: %+v", live["44444444-dddd"])
	}
}

func TestAResumedSessionShowsTheLaunchOfItsNewProcess(t *testing.T) {
	u := unitEnv(t)
	shopWeb, shared := filepath.Join(u.home, "Projects/shop-web"), filepath.Join(u.home, "Projects/shared")
	a := &history.Launch{Folders: []string{shopWeb, shared}, Flags: []string{"--glab"}}
	b := &history.Launch{Folders: []string{shared}, Flags: []string{"--yolo"}}
	launch := a
	u.srv.cfg.LaunchOf = func(session.Session) *history.Launch { return launch }
	first := sess("11111111-aaaa", "/workspaces/shop-web", session.Idle, time.Minute)
	first.PID, first.ProcStart = 42, "1000"
	u.snap.Sessions = []session.Session{first}
	u.srv.Observe()
	// It ends, and is resumed (same ID) in a new container and process, started another way.
	u.snap.Sessions = nil
	*u.clock = u.clock.Add(5 * time.Minute)
	u.srv.Observe()
	launch = b
	second := first
	second.ContainerID, second.ProcStart = "c-other", "2000"
	u.snap.Sessions = []session.Session{second}
	*u.clock = u.clock.Add(time.Minute)
	u.srv.Observe()
	var got *LaunchView
	for _, g := range u.unitsState(t).Groups {
		for _, x := range g.Sessions {
			if x.ID == "11111111-aaaa" {
				got = x.Launch
			}
		}
	}
	if got == nil || strings.Join(got.Folders, " ") != "~/Projects/shared" || strings.Join(got.Flags, " ") != "--yolo" {
		t.Fatalf("live launch (the Restart dialog's): %+v", got)
	}
	if e, _ := u.srv.cfg.History.Get("11111111-aaaa"); e.Launch == nil || strings.Join(e.Launch.Folders, " ") != shared {
		t.Errorf("history launch: %+v", e.Launch)
	}
	// The same process is not looked up again.
	launch = a
	*u.clock = u.clock.Add(time.Minute)
	u.srv.Observe()
	if l := u.srv.knownLaunch("11111111-aaaa"); l != b {
		t.Errorf("launch of the same process changed: %+v", l)
	}
}

// A restart from the page remembers the folders and flags it used, so the next
// Restart form starts from them even when the launcher of the new process is
// not found by its terminal.
func TestAResumeRemembersItsLaunchForTheNextRestart(t *testing.T) {
	u := unitEnv(t)
	shopWeb, shared := filepath.Join(u.home, "Projects/shop-web"), filepath.Join(u.home, "Projects/shared")
	u.ended(t, "22222222-bbbb", nil)
	body := `{"id":"22222222-bbbb","folders":["~/Projects/shop-web","~/Projects/shared"],"flags":["--yolo"]}`
	if m := u.body(t, u.post("/sessions/resume", body)); m["ok"] != true {
		t.Fatalf("%v", m)
	}
	if e, _ := u.srv.cfg.History.Get("22222222-bbbb"); e.Launch == nil || strings.Join(e.Launch.Folders, " ") != shopWeb+" "+shared || strings.Join(e.Launch.Flags, " ") != "--yolo" {
		t.Fatalf("history launch: %+v", e.Launch)
	}
	// The resumed session runs; its launcher is not found.
	u.srv.cfg.LaunchOf = func(session.Session) *history.Launch { return nil }
	u.snap.Sessions = []session.Session{sess("22222222-bbbb", "/workspaces/shop-web", session.Idle, time.Minute)}
	*u.clock = u.clock.Add(time.Minute)
	u.srv.Observe()
	var got *LaunchView
	for _, g := range u.unitsState(t).Groups {
		for _, x := range g.Sessions {
			if x.ID == "22222222-bbbb" {
				got = x.Launch
			}
		}
	}
	if got == nil || strings.Join(got.Folders, " ") != "~/Projects/shop-web ~/Projects/shared" || strings.Join(got.Flags, " ") != "--yolo" {
		t.Fatalf("live launch (the Restart dialog's): %+v", got)
	}
}

func TestAConfirmedEndIsResumableAtOnce(t *testing.T) {
	u := unitEnv(t)
	shopWeb := filepath.Join(u.home, "Projects/shop-web")
	u.srv.cfg.LaunchOf = func(session.Session) *history.Launch {
		return &history.Launch{Folders: []string{shopWeb}, Flags: []string{}}
	}
	u.snap.Sessions = []session.Session{
		sess("11111111-aaaa", "/workspaces/shop-web", session.Idle, time.Minute),
		sess("22222222-bbbb", "/workspaces/shop-web", session.Idle, time.Minute),
	}
	u.srv.Observe()
	// Both closed 10 s ago; the feed confirmed only a's end.
	u.snap.Sessions = nil
	u.snap.Ended = []session.Ended{{ID: "11111111-aaaa", At: *u.clock}}
	*u.clock = u.clock.Add(10 * time.Second)
	r := recentOf(t, u.unitsState(t), "shop")
	if len(r) != 1 || r[0].ID != "11111111-aaaa" || !r[0].Confirmed || !r[0].Resumable {
		t.Fatalf("recent: %+v", r)
	}
	if m := u.body(t, u.post("/sessions/resume", `{"id":"22222222-bbbb"}`)); m["ok"] != false || !strings.Contains(m["reason"].(string), "moments ago") {
		t.Fatalf("an unconfirmed end waits: %v", m)
	}
	if m := u.body(t, u.post("/sessions/resume", `{"id":"11111111-aaaa"}`)); m["ok"] != true {
		t.Fatalf("a confirmed end resumes at once: %v", m)
	}
	if m := u.body(t, u.post("/sessions/resume", `{"id":"11111111-aaaa"}`)); m["ok"] != false || !strings.Contains(m["reason"].(string), "already being resumed") {
		t.Fatalf("the guard still applies: %v", m)
	}
}

func TestResumeChangesTheFirstFolder(t *testing.T) {
	u := unitEnv(t)
	shopWeb, shared := filepath.Join(u.home, "Projects/shop-web"), filepath.Join(u.home, "Projects/shared")
	u.ended(t, "11111111-aaaa", &history.Launch{Folders: []string{shopWeb}, Flags: []string{"--gh"}})
	// Claude Code finds the conversation by its ID from any folder: another first folder is fine.
	m := u.body(t, u.post("/sessions/resume", `{"id":"11111111-aaaa","folders":["~/Projects/shared","~/Projects/shop-web"],"flags":["--yolo"]}`))
	if m["ok"] != true {
		t.Fatalf("%v", m)
	}
	w := u.mac.ranWith("tmux new-window")
	if len(w) != 1 || !strings.HasSuffix(w[0], " -c "+shared) || !strings.Contains(w[0], "--yolo ~/Projects/shop-web") {
		t.Fatalf("windows: %q", w)
	}
}

// --- GET /fs

func (u *unitEnvT) fs(t *testing.T, query, origin string) map[string]any {
	t.Helper()
	w := u.do("GET", "/fs"+query, origin, "", "")
	if w.Code != 200 {
		t.Fatalf("GET /fs%s = %d %s", query, w.Code, w.Body)
	}
	var m map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func fsNames(m map[string]any) []string {
	var out []string
	ds, _ := m["dirs"].([]any)
	for _, d := range ds {
		out = append(out, d.(map[string]any)["name"].(string))
	}
	return out
}

func TestFsListsSubfoldersSortedWithoutHidden(t *testing.T) {
	u := unitEnv(t)
	for _, d := range []string{"Zeta", "alpha/.git", ".hidden", "Beta"} {
		if err := os.MkdirAll(filepath.Join(u.home, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(u.home, "file.txt"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	m := u.fs(t, "?path=~", "")
	if m["ok"] != true || m["parent"] != nil || m["tilde"] != "~" {
		t.Fatalf("%v", m)
	}
	if got := strings.Join(fsNames(m), ","); got != "alpha,Beta,Projects,Zeta" {
		t.Errorf("names = %s", got)
	}
	d0 := m["dirs"].([]any)[0].(map[string]any)
	if d0["git"] != true || d0["tilde"] != "~/alpha" || d0["path"] != filepath.Join(u.home, "alpha") {
		t.Errorf("%v", d0)
	}
	// No path: home. A sub folder has a parent.
	if m2 := u.fs(t, "", ""); m2["ok"] != true || m2["tilde"] != "~" {
		t.Errorf("%v", m2)
	}
	m3 := u.fs(t, "?path=~/Projects", "")
	if m3["parent"] != u.home || m3["parentTilde"] != "~" || strings.Join(fsNames(m3), ",") != "billing-api,shared,shop-web,web-shop" {
		t.Errorf("%v", m3)
	}
	if fi := u.fs(t, "?path="+filepath.Join(u.home, "Projects", "shop-web"), ""); fi["ok"] != true {
		t.Errorf("absolute path: %v", fi)
	}
}

func TestFsLeavesOutSymlinksOutOfHome(t *testing.T) {
	u := unitEnv(t)
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(u.home, "escape")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(u.home, "Projects"), filepath.Join(u.home, "inside")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(u.home, "nowhere"), filepath.Join(u.home, "dangling")); err != nil {
		t.Fatal(err)
	}
	got := strings.Join(fsNames(u.fs(t, "?path=~", "")), ",")
	if got != "inside,Projects" {
		t.Errorf("names = %s", got)
	}
	if m := u.fs(t, "?path=~/escape", ""); m["ok"] != false || m["code"] != "outside" {
		t.Errorf("a symlink out is outside: %v", m)
	}
}

func TestFsRefusesWhatLaunchRefuses(t *testing.T) {
	u := unitEnv(t)
	if err := os.WriteFile(filepath.Join(u.home, "file.txt"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	for q, code := range map[string]string{
		"?path=/etc":            "outside",
		"?path=~/..":            "outside",
		"?path=~/nope":          "missing",
		"?path=~/file.txt":      "notdir",
		"?path=relative/folder": "invalid",
	} {
		m := u.fs(t, q, "")
		if m["ok"] != false || m["code"] != code || m["dirs"] != nil {
			t.Errorf("%s: %v", q, m)
		}
	}
	if m := u.fs(t, "?path=~/nope", ""); m["reason"] != "no such folder" {
		t.Errorf("%v", m)
	}
	if m := u.fs(t, "?path=/etc", ""); m["reason"] != "outside your home folder" {
		t.Errorf("%v", m)
	}
}

func TestFsCapsTheListAndSaysSo(t *testing.T) {
	u := unitEnv(t)
	big := filepath.Join(u.home, "big")
	for i := 0; i < fsLimit+3; i++ {
		if err := os.MkdirAll(filepath.Join(big, fmt.Sprintf("d%04d", i)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	m := u.fs(t, "?path=~/big", "")
	if len(fsNames(m)) != fsLimit || m["truncated"] != true {
		t.Errorf("%d %v", len(fsNames(m)), m["truncated"])
	}
	if m := u.fs(t, "?path=~/Projects", ""); m["truncated"] != false {
		t.Errorf("%v", m["truncated"])
	}
}

func TestFsHasTheOriginRulesOfTheOtherRoutes(t *testing.T) {
	u := unitEnv(t)
	if w := u.do("GET", "/fs?path=~", "https://evil.example", "", ""); w.Code != 403 {
		t.Errorf("foreign origin = %d", w.Code)
	}
	if w := u.do("GET", "/fs?path=~", "http://127.0.0.1:8000", "", ""); w.Code != 200 || w.Header().Get("Access-Control-Allow-Origin") != "http://127.0.0.1:8000" {
		t.Errorf("allowed origin = %d %v", w.Code, w.Header())
	}
	if w := u.do2("GET", "/fs?path=~", "evil.example", "", ""); w.Code != 403 {
		t.Errorf("foreign host = %d", w.Code)
	}
	if w := u.do("POST", "/fs", "http://127.0.0.1:47232", "application/json", "{}"); w.Code != 405 {
		t.Errorf("POST = %d", w.Code)
	}
}

func TestFsAllowsExtraRoots(t *testing.T) {
	u := unitEnv(t)
	extra := t.TempDir()
	if err := os.Mkdir(filepath.Join(extra, "scratch"), 0o755); err != nil {
		t.Fatal(err)
	}
	if m := u.fs(t, "?path="+extra, ""); m["code"] != "outside" || m["reason"] != "outside your home folder" {
		t.Fatalf("before: %v", m)
	}
	u.srv.cfg.ExtraRoots = []string{extra}
	m := u.fs(t, "?path="+extra, "")
	if m["ok"] != true || strings.Join(fsNames(m), ",") != "scratch" {
		t.Errorf("extra root: %v", m)
	}
	if _, _, err := u.srv.checkLaunch(&history.Launch{Folders: []string{filepath.Join(extra, "scratch")}}); err != nil {
		t.Errorf("launch in an extra root: %v", err)
	}
	if m := u.fs(t, "?path=/etc", ""); m["reason"] != "outside your home folder and "+extra {
		t.Errorf("%v", m)
	}
}

func TestSyncMigratesUnitFilesThatItBrought(t *testing.T) {
	var u *unitEnvT
	u = syncEnv(t, func(ctx context.Context, command string) (string, error) {
		// The sync command pulled a unit file that still carries runtime keys.
		text := strings.Replace(shopUnit, "---\n## Open", "sessions: [pulled-session]\n---\n## Open", 1)
		return "pulled\n", os.WriteFile(filepath.Join(u.dir, "shop.md"), []byte(text), 0o644)
	})
	if m := u.body(t, u.post("/sync/now", `{}`)); m["ok"] != true {
		t.Fatalf("%v", m)
	}
	if ss, _, _ := u.unitState(t, "shop"); !reflect.DeepEqual(ss, []string{"pulled-session"}) {
		t.Errorf("state sessions %v", ss)
	}
	if strings.Contains(u.unitFile(t, "shop"), "pulled-session") {
		t.Errorf("still in the file:\n%s", u.unitFile(t, "shop"))
	}
	// A failed sync migrates nothing.
	text := strings.Replace(shopUnit, "---\n## Open", "sessions: [other]\n---\n## Open", 1)
	u.srv.cfg.SyncRun = func(context.Context, string) (string, error) {
		_ = os.WriteFile(filepath.Join(u.dir, "shop", "index.md"), []byte(text), 0o644) // the first sync moved it into its folder
		return "", errors.New("boom")
	}
	u.post("/sync/now", `{}`)
	if !strings.Contains(u.unitFile(t, "shop"), "sessions: [other]") {
		t.Errorf("migrated after a failed sync:\n%s", u.unitFile(t, "shop"))
	}
}

func TestRecentSaysWhatResumingCosts(t *testing.T) {
	u := unitEnv(t)
	const opus = "claude-opus-5-6"
	mk := func(id, model string, context int64, answered time.Duration) session.Session {
		s := sess(id, "/workspaces/shop-web", session.Idle, time.Minute)
		s.Stats = &transcript.Stats{Model: model, Context: context, LastAnswer: t0.Add(-answered),
			Usage: map[string]transcript.Usage{model: {CacheWrite1h: 1}}}
		return s
	}
	u.snap.Sessions = []session.Session{
		mk("11111111-warm", opus, 355_000, 35*time.Minute),
		mk("22222222-cold", opus, 355_000, 10*time.Hour),
		mk("33333333-small", opus, 30_000, 24*time.Hour),
		sess("44444444-unknown", "/workspaces/shop-web", session.Idle, time.Minute),
		mk("55555555-unpriced", "mystery", 355_000, 10*time.Hour),
	}
	u.srv.Observe()
	u.snap.Sessions = nil
	*u.clock = u.clock.Add(5 * time.Minute)
	got := map[string]*CacheView{}
	for _, r := range recentOf(t, u.unitsState(t), "shop") {
		got[r.ID] = r.Cache
	}
	if len(got) != 5 {
		t.Fatalf("recent: %v", got)
	}
	if c := got["11111111-warm"]; c == nil || !c.At.Equal(t0.Add(25*time.Minute)) || !c.Large || c.Context != 355_000 {
		t.Errorf("warm = %+v", c)
	}
	if c := got["22222222-cold"]; c == nil || !c.At.Equal(t0.Add(-9*time.Hour)) || !c.Large || c.Cost == nil || *c.Cost < 2.83 || *c.Cost > 2.85 {
		t.Errorf("cold = %+v", c)
	}
	if c := got["33333333-small"]; c == nil || c.Large {
		t.Errorf("small = %+v", c)
	}
	if c := got["44444444-unknown"]; c != nil {
		t.Errorf("unknown = %+v", c)
	}
	if c := got["55555555-unpriced"]; c == nil || !c.Large || c.Cost != nil {
		t.Errorf("unpriced = %+v", c)
	}
}

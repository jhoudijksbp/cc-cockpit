package units

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"cc-cockpit/internal/session"
)

func TestParseFrontmatter(t *testing.T) {
	text := `---
name: Billing API   # shown name
kind: customer
parents: [platform, "other"]
priority: 3
status: parked
ongoing: true
repos:
  - billing-api   # main repo
  - billing-infra
sessions: [s1, "pid:12", tty:/dev/ttys001, s2]
task_sessions:
  s1: Fix the invoice export
  "pid:9": nope
  s3: 5
  s4: ""
links:
  - url: https://example.com/pr/1
    label: PR one
    kind: github-pr
  - url: http://example.com/insecure
    label: plain http
  - url: https://example.com/x
    label: odd kind
    kind: weird
  - url: https://example.com/nolabel
  - just a string
---
# Body
- [ ] first
`
	u, err := Parse("billing-api", text)
	if err != nil {
		t.Fatal(err)
	}
	if u.Name != "Billing API" || u.Kind != "customer" || u.Priority != 3 || u.Status != "parked" || !u.Ongoing {
		t.Fatalf("scalars: %+v", u)
	}
	if !reflect.DeepEqual(u.Parents, []string{"platform", "other"}) || !reflect.DeepEqual(u.Repos, []string{"billing-api", "billing-infra"}) {
		t.Fatalf("lists: %+v", u)
	}
	if len(u.Sessions) != 0 || len(u.TaskSessions) != 0 { // the file's keys are not read
		t.Fatalf("sessions %v, task_sessions %v", u.Sessions, u.TaskSessions)
	}
	st := newState()
	st.Units["billing-api"] = &UnitState{Sessions: []string{"s1", "pid:12", "s2"}, TaskSessions: map[string]string{"s1": "Fix the invoice export", "pid:9": "nope", "s3": ""}}
	u.applyState(st.Units["billing-api"])
	if !reflect.DeepEqual(u.Sessions, []string{"s1", "s2"}) {
		t.Fatalf("sessions: %v", u.Sessions)
	}
	if !reflect.DeepEqual(u.TaskSessions, map[string]string{"s1": "Fix the invoice export"}) {
		t.Fatalf("task_sessions: %v", u.TaskSessions)
	}
	want := []Link{{"https://example.com/pr/1", "PR one", "github-pr", true}, {"https://example.com/x", "odd kind", "link", true}}
	if !reflect.DeepEqual(u.Links, want) {
		t.Fatalf("links: %+v", u.Links)
	}
	if len(u.Tasks) != 1 || u.Tasks[0].Text != "first" || u.Tasks[0].Line != 1 {
		t.Fatalf("tasks: %+v", u.Tasks)
	}
}

func TestParseTolerant(t *testing.T) {
	u, err := Parse("x", "---\nname: X\npriority: high\nstatus: weird\nongoing: yes please\nrepos: nope\nparents: 4\n---\n")
	if err != nil {
		t.Fatal(err)
	}
	if u.Priority != 9 || u.Status != "active" || u.Ongoing || len(u.Repos) != 0 || len(u.Parents) != 0 {
		t.Fatalf("defaults: %+v", u)
	}
}

func TestParseErrors(t *testing.T) {
	for name, text := range map[string]string{
		"no frontmatter": "# just text\n",
		"invalid YAML":   "---\nname: [unclosed\n---\nbody",
		"not a mapping":  "---\n- a\n- b\n---\n",
		"no name":        "---\nkind: task\n---\n",
		"unterminated":   "---\nname: X\n",
	} {
		if _, err := Parse("x", text); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestLoad(t *testing.T) {
	dir := t.TempDir()
	w := func(n, c string) {
		if err := os.WriteFile(filepath.Join(dir, n), []byte(c), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	w("good.md", "---\nname: Good\n---\n")
	w("bad.md", "no frontmatter")
	w("ambiguous.md", "---\nname: A\n---\n")
	w("index.md", "---\nname: I\n---\n")
	w("Not_A_Slug.md", "---\nname: N\n---\n")
	w("notes.txt", "x")
	us, errs, err := Load(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(us) != 1 || us[0].Slug != "good" {
		t.Fatalf("units: %+v", us)
	}
	if len(errs) != 1 || !strings.HasPrefix(errs[0], "bad.md: ") {
		t.Fatalf("errs: %v", errs)
	}
	if _, _, err := Load(filepath.Join(dir, "missing"), nil); err == nil {
		t.Fatal("missing dir: no error")
	}
}

func TestParseTask(t *testing.T) {
	cases := []struct {
		in   string
		want Task
	}{
		{"Plain task", Task{Text: "Plain task"}},
		{"(Jan) Send the list (due 2026-12-15)", Task{Text: "Send the list", Owner: "Jan", Due: "2026-12-15"}},
		{"Wait for access (waiting on Sam)", Task{Text: "Wait for access", Waiting: "Sam"}},
		{"Do it (WAITING ON  Sam Doe ) later", Task{Text: "Do it later", Waiting: "Sam Doe"}},
		{"Bad date (due 2026-02-30)", Task{Text: "Bad date (due 2026-02-30)"}},
		{"(Émile) Zoek dit op", Task{Text: "Zoek dit op", Owner: "Émile"}},
		{"Text (due 2026-01-01) (due 2026-02-02)", Task{Text: "Text (due 2026-02-02)", Due: "2026-01-01"}},
	}
	for _, c := range cases {
		got := ParseTask(c.in, 0)
		got.Raw, got.Line = "", 0
		if got != c.want {
			t.Errorf("%q: got %+v, want %+v", c.in, got, c.want)
		}
	}
}

func TestOpenTasks(t *testing.T) {
	body := "intro\n- [ ] one\n- [x] done\n  - [ ] (me) nested\n- [ ]   \n* [ ] wrong bullet\n- [ ] (Kim) last (due 2026-03-01)\n"
	ts := OpenTasks(body)
	if len(ts) != 3 {
		t.Fatalf("got %+v", ts)
	}
	if ts[0].Text != "one" || ts[0].Line != 1 || ts[0].Raw != "one" {
		t.Errorf("0: %+v", ts[0])
	}
	if ts[1].Text != "nested" || ts[1].Owner != "" || ts[1].Line != 3 {
		t.Errorf("1: %+v", ts[1])
	}
	if ts[2].Owner != "Kim" || ts[2].Due != "2026-03-01" || ts[2].Line != 6 {
		t.Errorf("2: %+v", ts[2])
	}
}

var base = time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

func lv(id, repo, status string, mins int) Live {
	return Live{ID: id, Repo: repo, Status: status, Since: base.Add(-time.Duration(mins) * time.Minute)}
}

func unit(slug string, prio int, status string, repos ...string) Unit {
	return Unit{Slug: slug, Name: strings.ToUpper(slug[:1]) + slug[1:], Priority: prio, Status: status, Repos: repos,
		Sessions: []string{}, TaskSessions: map[string]string{}}
}

func keys(gs []Group) []string {
	out := []string{}
	for _, g := range gs {
		out = append(out, g.Key)
	}
	return out
}

func prio(g Group) string {
	if g.Priority == nil {
		return "-"
	}
	return string(rune('0' + *g.Priority))
}

func TestComputeOwnership(t *testing.T) {
	shop := unit("shop", 1, "active", "shop-web")
	shop2 := unit("shop-two", 2, "active", "shop-web")
	billing := unit("billing", 3, "active", "billing-api")
	billing.Sessions = []string{"s-pinned"}
	parked := unit("old", 4, "parked", "legacy")
	archived := unit("done", 5, "archived", "done-repo")
	archived.Sessions = []string{"s-archived"}
	live := []Live{
		lv("s-pinned", "shop-web", session.Busy, 5), // sessions list wins over repos
		lv("s-amb", "shop-web", session.Idle, 5),    // two active units claim shop-web
		lv("s-bill", "billing-api", session.Waiting, 5),
		lv("s-legacy", "legacy", session.Waiting, 5), // parked unit does not claim: auto group
		lv("s-archived", "x", session.Idle, 5),       // archived unit still shows
		lv("s-auto", "tools", session.Busy, 5),
		lv("s-none", "", session.Busy, 5),
		lv("", "tools", session.Busy, 5), // no ID: skipped
	}
	r := Compute([]Unit{shop, shop2, billing, parked, archived}, live)
	if got, want := keys(r.Groups), []string{"ambiguous", "shop", "shop-two", "billing", "done", "repo:", "repo:legacy", "repo:tools"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("groups %v, want %v", got, want)
	}
	if r.Groups[0].Name != "Which unit?" || r.Groups[5].Name != "Other" {
		t.Fatalf("names: %+v", r.Groups)
	}
	if !reflect.DeepEqual(r.Groups[3].Sessions, []string{"s-bill", "s-pinned"}) {
		t.Fatalf("billing sessions: %v", r.Groups[3].Sessions)
	}
	if len(r.Parked) != 1 || r.Parked[0].Key != "old" {
		t.Fatalf("parked: %+v", r.Parked)
	}
}

func TestComputeParkedHoldsSessionsAndNeedsYou(t *testing.T) {
	p := unit("old", 1, "parked")
	p.Sessions = []string{"s1"}
	a := unit("live", 2, "active", "r")
	r := Compute([]Unit{p, a}, []Live{lv("s1", "q", session.Waiting, 1), lv("s2", "r", session.Idle, 1)})
	if len(r.Parked) != 1 || !reflect.DeepEqual(r.Parked[0].Sessions, []string{"s1"}) {
		t.Fatalf("parked: %+v", r.Parked)
	}
	if len(r.NeedsYou) != 1 || r.NeedsYou[0].ID != "s2" || r.NeedsYou[0].Group != "live" {
		t.Fatalf("needsYou: %+v", r.NeedsYou)
	}
	for _, g := range r.Groups {
		if g.Key == "old" {
			t.Fatal("parked unit in groups")
		}
	}
}

func TestComputeOrderAndRanks(t *testing.T) {
	coach := unit("coaching", 5, "active")
	coach.Ongoing = true
	coach.Name = "Coaching"
	z := unit("zeta", 1, "active", "z")
	a := unit("alpha", 1, "active", "a") // same priority: by lowercase name
	low := unit("low", 7, "active", "l")
	live := []Live{
		lv("o1", "x", session.Busy, 1),
		lv("amb1", "z", session.Waiting, 1),
		lv("ra", "Beta", session.Idle, 1),
		lv("c1", "q", session.Waiting, 1),
	}
	z2 := unit("zeta2", 2, "active", "z")
	coach.Sessions = []string{"c1"}
	r := Compute([]Unit{low, z, z2, a, coach}, live)
	// zeta and zeta2 both claim z: ambiguous; zeta groups only appear when active.
	got := []string{}
	for _, g := range r.Groups {
		got = append(got, g.Key+"="+prio(g))
	}
	exp := "ambiguous=- coaching=- alpha=1 zeta=2 zeta2=3 low=4 repo:Beta=5 repo:x=6"
	if strings.Join(got, " ") != exp {
		t.Fatalf("got %v\nwant %s", got, exp)
	}
	// needsYou: waiting before idle; group rank (null as 0) then since.
	ids := []string{}
	for _, n := range r.NeedsYou {
		ids = append(ids, n.ID)
	}
	if !reflect.DeepEqual(ids, []string{"amb1", "c1", "ra"}) {
		t.Fatalf("needsYou %v", ids)
	}
}

func TestComputeSessionOrderWithinGroup(t *testing.T) {
	u := unit("shop", 1, "active", "shop-web")
	r := Compute([]Unit{u}, []Live{
		lv("busy-old", "shop-web", session.Busy, 90),
		lv("idle-new", "shop-web", session.Idle, 1),
		lv("wait", "shop-web", session.Waiting, 5),
		lv("idle-old", "shop-web", session.Idle, 30),
		lv("bg", "shop-web", session.Background, 3),
		lv("odd", "shop-web", "weird", 100),
	})
	want := []string{"wait", "idle-old", "idle-new", "bg", "busy-old", "odd"}
	if !reflect.DeepEqual(r.Groups[0].Sessions, want) {
		t.Fatalf("got %v, want %v", r.Groups[0].Sessions, want)
	}
}

func TestTaskLinks(t *testing.T) {
	u := unit("shop", 1, "active", "shop-web")
	u.Tasks = []Task{{Text: "Fix checkout"}, {Text: "Write docs"}}
	u.TaskSessions = map[string]string{
		"s1":   "Fix checkout",
		"s2":   "Fix checkout",
		"gone": "Removed task", // task no longer open: dropped
		"dead": "Write docs",   // session not live: dropped
	}
	r := Compute([]Unit{u}, []Live{lv("s1", "shop-web", session.Busy, 1), lv("s2", "shop-web", session.Idle, 2), lv("s3", "shop-web", session.Busy, 3)})
	g := r.Groups[0]
	if !reflect.DeepEqual(g.Tasks[0].Sessions, []string{"s2", "s1"}) || len(g.Tasks[1].Sessions) != 0 {
		t.Fatalf("tasks: %+v", g.Tasks)
	}
	if g.Task["s1"] != "Fix checkout" || g.Task["s3"] != "" || len(g.Task) != 2 {
		t.Fatalf("session tasks: %v", g.Task)
	}
}

// A file from before the rename says closed: it is read as archived.
func TestParseReadsClosedAsArchived(t *testing.T) {
	for in, want := range map[string]string{"closed": "archived", "archived": "archived", "parked": "parked"} {
		u, err := Parse("x", "---\nname: X\nstatus: "+in+"\n---\n")
		if err != nil || u.Status != want {
			t.Errorf("%s: %q, %v, want %q", in, u.Status, err, want)
		}
	}
}

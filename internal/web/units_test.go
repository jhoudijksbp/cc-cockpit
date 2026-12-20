package web

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"cc-cockpit/internal/session"
)

func TestStateUnits(t *testing.T) {
	e := newEnv(t, "",
		sess("s1", "/workspaces/shop-web", session.Waiting, mins(5)),
		sess("s2", "/workspaces/shop-web", session.Busy, mins(9)),
		sess("s3", "/workspaces/tools", session.Idle, mins(1)),
		sess("s4", "/workspaces/legacy", session.Waiting, mins(1)),
	)

	// Without a units folder: null.
	w := e.do("GET", "/state", "", "", "")
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(w.Body.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	if string(raw["units"]) != "null" {
		t.Fatalf("units without folder: %s", raw["units"])
	}

	dir := t.TempDir()
	write := func(n, c string) {
		if err := os.WriteFile(filepath.Join(dir, n), []byte(c), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("shop.md", "---\nname: Shop checkout\nkind: customer\npriority: 1\nrepos: [shop-web]\ntask_sessions:\n  s2: Fix the cart\nlinks:\n  - url: https://example.com/pr/1\n    label: PR\n    kind: gitlab-mr\n---\n## Open tasks\n- [ ] (Jan) Fix the cart (due 2026-12-15)\n- [ ] Write notes\n")
	write("old.md", "---\nname: Old thing\nstatus: parked\nrepos: [legacy]\nsessions: [s4]\n---\n")
	write("zeta.md", "---\nname: zeta done\nkind: customer\nstatus: archived\n---\n")
	write("alpha.md", "---\nname: Alpha done\nstatus: archived\n---\n")
	write("broken.md", "no frontmatter")
	e.srv.cfg.UnitsDir = dir
	e.srv.cfg.UnitState = filepath.Join(t.TempDir(), "unit-state.json")
	e.srv.MigrateUnits() // the files carry sessions and task links the old way

	var st struct {
		Units struct {
			Groups []struct {
				Key       string   `json:"key"`
				Auto      bool     `json:"auto"`
				Slug      *string  `json:"slug"`
				Name      string   `json:"name"`
				Parents   []string `json:"parents"`
				Priority  *int     `json:"priority"`
				OpenTasks int      `json:"openTasks"`
				Tasks     []struct {
					Text     string   `json:"text"`
					Owner    string   `json:"owner"`
					Due      *string  `json:"due"`
					Sessions []string `json:"sessions"`
				} `json:"tasks"`
				Sessions []struct {
					ID   string `json:"id"`
					Task string `json:"task"`
				} `json:"sessions"`
				Links []struct{ URL, Label, Kind string } `json:"links"`
			} `json:"groups"`
			Parked []struct {
				Key      string        `json:"key"`
				Sessions []SessionView `json:"sessions"`
			} `json:"parked"`
			Archived []struct {
				Key  string `json:"key"`
				Name string `json:"name"`
				Kind string `json:"kind"`
			} `json:"archived"`
			NeedsYou []struct {
				ID   string `json:"id"`
				Unit string `json:"unit"`
			} `json:"needsYou"`
			Errors []string `json:"errors"`
		} `json:"units"`
	}
	w = e.do("GET", "/state", "", "", "")
	body := w.Body.Bytes()
	if err := json.Unmarshal(body, &st); err != nil {
		t.Fatal(err)
	}
	u := st.Units
	if len(u.Groups) != 2 || u.Groups[0].Key != "shop" || u.Groups[1].Key != "repo:tools" {
		t.Fatalf("groups: %s", body)
	}
	g := u.Groups[0]
	if g.Slug == nil || *g.Slug != "shop" || g.Priority == nil || *g.Priority != 1 || g.OpenTasks != 2 || g.Auto {
		t.Fatalf("shop: %+v", g)
	}
	if g.Tasks[0].Owner != "Jan" || g.Tasks[0].Due == nil || *g.Tasks[0].Due != "2026-12-15" || len(g.Tasks[0].Sessions) != 1 || g.Tasks[0].Sessions[0] != "s2" || g.Tasks[1].Due != nil {
		t.Fatalf("tasks: %+v", g.Tasks)
	}
	if len(g.Sessions) != 2 || g.Sessions[0].ID != "s1" || g.Sessions[1].Task != "Fix the cart" || g.Sessions[0].Task != "" {
		t.Fatalf("sessions: %+v", g.Sessions)
	}
	if len(g.Links) != 1 || g.Links[0].Kind != "gitlab-mr" || g.Parents == nil {
		t.Fatalf("links/parents: %+v", g)
	}
	if u.Groups[1].Slug != nil || !u.Groups[1].Auto || u.Groups[1].Priority == nil || *u.Groups[1].Priority != 2 {
		t.Fatalf("auto group: %+v", u.Groups[1])
	}
	if len(u.Parked) != 1 || u.Parked[0].Key != "old" || len(u.Parked[0].Sessions) != 1 {
		t.Fatalf("parked: %+v", u.Parked)
	}
	if len(u.Archived) != 2 || u.Archived[0].Key != "alpha" || u.Archived[0].Name != "Alpha done" || u.Archived[1].Key != "zeta" || u.Archived[1].Kind != "customer" {
		t.Fatalf("archived: %+v", u.Archived)
	}
	if len(u.NeedsYou) != 2 || u.NeedsYou[0].ID != "s1" || u.NeedsYou[0].Unit != "shop" || u.NeedsYou[1].ID != "s3" {
		t.Fatalf("needsYou: %+v", u.NeedsYou)
	}
	if len(u.Errors) != 1 {
		t.Fatalf("errors: %v", u.Errors)
	}

	// Empty lists are [], not null.
	e.snap.Sessions = nil
	units := func() map[string]json.RawMessage {
		var top map[string]json.RawMessage
		if err := json.Unmarshal(e.do("GET", "/state", "", "", "").Body.Bytes(), &top); err != nil {
			t.Fatal(err)
		}
		var m map[string]json.RawMessage
		if err := json.Unmarshal(top["units"], &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	if out := units(); string(out["needsYou"]) != "[]" {
		t.Fatalf("needsYou: %s", out["needsYou"])
	}

	// An unreadable folder is an error entry with empty groups.
	e.srv.cfg.UnitsDir = filepath.Join(dir, "missing")
	if out := units(); string(out["groups"]) != "[]" || string(out["errors"]) == "[]" {
		t.Fatalf("missing dir: %s", out)
	}
}

func mins(m int) time.Duration { return time.Duration(m) * time.Minute }

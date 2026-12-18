package web

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"cc-cockpit/internal/session"
)

const dockerHost = "host.docker.internal:47232"

func TestSessionUnitsView(t *testing.T) {
	u := unitEnv(t)
	u.write(t, "area.md", "---\nname: Area\nstatus: active\nongoing: true\n---\n# Area\n\nAn area.\n")
	u.write(t, "old.md", "---\nname: Old\nstatus: archived\n---\n# Old\n")
	for _, h := range []string{host, dockerHost} {
		code, m := u.session("GET", "/session/units", h, "", "")
		if code != 200 || m["version"] != float64(1) {
			t.Fatalf("%s: %d %v", h, code, m)
		}
		us := m["units"].([]any)
		if len(us) != 2 || us[0].(map[string]any)["slug"] != "area" || us[0].(map[string]any)["rank"] != nil {
			t.Fatalf("units %v", us)
		}
		shop := us[1].(map[string]any)
		if shop["slug"] != "shop" || shop["rank"] != float64(1) || shop["kind"] != "customer" ||
			shop["file"] != filepath.Join(u.dir, "shop", "index.md") || len(shop["tasks"].([]any)) != 2 {
			t.Fatalf("shop %v", shop)
		}
	}
	if code, _ := u.session("GET", "/session/units", host, "http://127.0.0.1:47232", ""); code != 403 {
		t.Errorf("with an Origin: %d", code)
	}
	if code, _ := u.session("GET", "/session/units", "evil.example:47232", "", ""); code != 403 {
		t.Errorf("foreign host: %d", code)
	}
	if code, _ := u.session("POST", "/session/units", host, "", "{}"); code != 405 {
		t.Errorf("POST: %d", code)
	}
	u.srv.cfg.UnitsDir = ""
	if code, _ := u.session("GET", "/session/units", host, "", ""); code != 404 {
		t.Errorf("without units: %d", code)
	}
}

func (u *unitEnvT) assign(t *testing.T, id, unit string) map[string]any {
	t.Helper()
	b, _ := json.Marshal(map[string]string{"id": id, "unit": unit})
	code, m := u.session("POST", "/session/assign", dockerHost, "", string(b))
	if code != 200 {
		t.Fatalf("POST /session/assign = %d %v", code, m)
	}
	return m
}

func (u *unitEnvT) refused(t *testing.T, id, unit, reason string) {
	t.Helper()
	if m := u.assign(t, id, unit); m["ok"] != false || !strings.Contains(m["reason"].(string), reason) {
		t.Errorf("assign %s to %s: %v, want a refusal with %q", id, unit, m, reason)
	}
}

func TestSessionAssignFromNoUnit(t *testing.T) {
	u := unitEnv(t, sess("tool", "/workspaces/tools", session.Busy, 0))
	u.write(t, "tools.md", "---\nname: Tools\nstatus: active\npriority: 2\n---\n# Tools\n")
	before := u.unitFile(t, "tools")
	if m := u.assign(t, "tool", "tools"); m["ok"] != true || m["unit"] != "tools" {
		t.Fatalf("%v", m)
	}
	if sessions, _, _ := u.unitState(t, "tools"); len(sessions) != 1 || sessions[0] != "tool" {
		t.Errorf("sessions of tools: %v", sessions)
	}
	if u.unitFile(t, "tools") != before {
		t.Errorf("the unit file changed")
	}
	// The page shows it there, and the session now gets that unit's page.
	if m := u.context(t, "tool", ""); m["slug"] != "tools" {
		t.Errorf("context: %v", m)
	}
	// In a unit now: no second assignment, not even to the same unit.
	u.refused(t, "tool", "shop", "already in the context unit Tools")
	u.refused(t, "tool", "tools", "already in the context unit Tools")
}

func TestSessionAssignFromTheAmbiguousGroup(t *testing.T) {
	u := unitEnv(t, sess("shp", "/workspaces/shop-web", session.Busy, 0))
	u.write(t, "other.md", "---\nname: Other\nstatus: active\npriority: 2\nrepos: [shop-web]\n---\n# Other\n")
	if m := u.assign(t, "shp", "other"); m["ok"] != true || m["unit"] != "other" {
		t.Fatalf("%v", m)
	}
	if m := u.context(t, "shp", ""); m["slug"] != "other" {
		t.Errorf("context: %v", m)
	}
}

func TestSessionAssignRefusals(t *testing.T) {
	u := unitEnv(t,
		sess("in-shop", "/workspaces/shop-web", session.Busy, 0),
		sess("pinned", "/workspaces/tools", session.Busy, 0),
		sess("free", "/workspaces/tools", session.Busy, 0))
	u.write(t, "tools.md", "---\nname: Tools\nstatus: active\npriority: 2\nsessions: [pinned]\n---\n# Tools\n")
	u.write(t, "old.md", "---\nname: Old\nstatus: archived\n---\n# Old\n")
	u.write(t, "later.md", "---\nname: Later\nstatus: parked\n---\n# Later\n")

	u.refused(t, "in-shop", "tools", "already in the context unit Shop checkout") // by its repo
	u.refused(t, "pinned", "shop", "already in the context unit Tools")           // set on the page
	u.refused(t, "free", "nope", "unknown context unit")
	u.refused(t, "free", "old", "archived")
	u.refused(t, "free", "later", "parked")
	u.refused(t, "free", "repo:tools", "unknown context unit") // an automatic group
	u.refused(t, "free", "ambiguous", "unknown context unit")
	u.refused(t, "ghost", "tools", "does not see this session yet: try again in a few seconds")
	u.refused(t, "", "tools", "'id' is missing")
	u.refused(t, "free", "", "'unit' is missing")
	u.feedErr = errorString("down")
	u.refused(t, "free", "tools", "feed is unreachable")
	u.feedErr = nil

	// Nothing was written by any refusal, and no unit was created.
	if sessions, _, _ := u.unitState(t, "tools"); len(sessions) != 1 || sessions[0] != "pinned" {
		t.Errorf("sessions of tools: %v", sessions)
	}
	ents, _ := os.ReadDir(u.dir)
	if len(ents) != 4 {
		t.Errorf("unit files: %d", len(ents))
	}
}

func TestSessionAssignRules(t *testing.T) {
	u := unitEnv(t, sess("free", "/workspaces/tools", session.Busy, 0))
	body := `{"id":"free","unit":"shop"}`
	if code, _ := u.session("POST", "/session/assign", host, "http://127.0.0.1:47232", body); code != 403 {
		t.Errorf("with an Origin: %d", code)
	}
	if code, _ := u.session("POST", "/session/assign", "evil.example:47232", "", body); code != 403 {
		t.Errorf("foreign host: %d", code)
	}
	if code, _ := u.session("GET", "/session/assign", host, "", ""); code != 405 {
		t.Errorf("GET: %d", code)
	}
	if code, _ := u.session("POST", "/session/assign", host, "", "null"); code != 400 {
		t.Errorf("null body: %d", code)
	}
	u.srv.cfg.UnitsDir = ""
	if code, _ := u.session("POST", "/session/assign", host, "", body); code != 404 {
		t.Errorf("without units: %d", code)
	}
}

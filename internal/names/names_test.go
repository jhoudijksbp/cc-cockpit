package names

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"cc-cockpit/internal/presets"
	"cc-cockpit/internal/session"
)

func TestSetGetPersistClear(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", FileName)
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Set("a", "  login\n bug  "); err != nil {
		t.Fatal(err)
	}
	if got := s.Get("a"); got != "login bug" {
		t.Fatalf("got %q", got)
	}
	again, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := again.Get("a"); got != "login bug" {
		t.Fatalf("after reopen %q", got)
	}
	if err := again.Set("a", "   "); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	if strings.Contains(string(b), "login") {
		t.Fatalf("cleared name still in file: %s", b)
	}
	if err := again.Set("", "x"); err == nil {
		t.Fatal("empty ID accepted")
	}
}

func TestCleanCaps(t *testing.T) {
	if got := []rune(Clean(strings.Repeat("é", Max+10))); len(got) != Max {
		t.Fatalf("len %d", len(got))
	}
}

func TestBadFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	os.WriteFile(path, []byte("{"), 0o600)
	if _, err := Open(path); err == nil {
		t.Fatal("bad JSON accepted")
	}
}

func TestApply(t *testing.T) {
	ps := []presets.Preset{{Name: "api", Folder: "/home/me/billing-api"}}
	ss := []session.Session{
		{ID: "a", Name: "billing-api-5d", Cwd: "/workspaces/billing-api"},    // automatic: default
		{ID: "b", Name: "billing-api-8f", Cwd: "/workspaces/billing-api"},    // user's name
		{ID: "c", Name: "fix login", Cwd: "/workspaces/billing-api"},         // Claude's own name
		{ID: "d1e2cafe", Name: "web-shop-d1e2", Cwd: "/workspaces/web-shop"}, // automatic, no preset: repo
	}
	Apply(ss, m{"b": "review"}.get, ps)
	want := []struct {
		name  string
		named bool
	}{{"api", false}, {"review", true}, {"fix login", false}, {"web-shop", false}}
	for i, w := range want {
		if ss[i].Name != w.name || ss[i].Named != w.named {
			t.Errorf("%s: %q named=%v, want %q named=%v", ss[i].ID, ss[i].Name, ss[i].Named, w.name, w.named)
		}
	}
}

func TestAutomatic(t *testing.T) {
	for _, c := range []struct {
		name, cwd, id string
		want          bool
	}{
		{"billing-api-1d", "/workspaces/billing-api", "x", true},
		{"billing-api-1d", "/workspaces/billing-api/.claude/worktrees/fix-x", "x", true}, // repo from Place
		{"fix-x-1d", "/workspaces/billing-api/.claude/worktrees/fix-x", "x", true},       // base of cwd
		{"web-shop-ab12", "/workspaces/web-shop", "ab12cd34", true},                      // feed: first 4 of the ID
		{"web-shop-ab12", "/workspaces/web-shop", "ff00", false},                         // other ID
		{"web-shop-ab", "/workspaces/web-shop", "ab", true},                              // short ID
		{"my-web-shop-1d", "/workspaces/my_web_shop", "x", true},                         // _ written as -
		{"my_web_shop-1d", "/workspaces/my_web_shop", "x", false},
		{"my-web-shop-1d", "/workspaces/my-web-shop", "x", true},
		{"web-shop-1d", "/home/me/web_shop", "x", true},
		{"web-shop-1d", "/home/me/web-shop", "x", true},
		{"", "/workspaces/web-shop", "x", true},
		{"web-shop", "/workspaces/web-shop", "x", false},       // the bare repo name was chosen
		{"web-shop-1g", "/workspaces/web-shop", "x", false},    // not hex
		{"web-shop-1d2", "/workspaces/web-shop", "x", false},   // three chars
		{"web-shop-1D", "/workspaces/web-shop", "x", false},    // Claude writes lowercase
		{"billing-api-1d", "/workspaces/web-shop", "x", false}, // another folder
		{"fix login", "/workspaces/web-shop", "x", false},
		{"fix-ab", "/workspaces/web-shop", "x", false}, // real name ending in 2 hex, other folder
		{"fix-ab", "/workspaces/fix", "x", true},       // indistinguishable from Claude's: automatic
	} {
		if got := Automatic(c.name, c.cwd, c.id); got != c.want {
			t.Errorf("Automatic(%q, %q, %q) = %v, want %v", c.name, c.cwd, c.id, got, c.want)
		}
	}
}

func TestAutomaticUnderscoreFolder(t *testing.T) {
	// Claude Code writes `_` in the folder as `-`.
	if !Automatic("web-shop-1d", "/workspaces/web_shop", "x") {
		t.Error("web_shop folder: web-shop-1d not automatic")
	}
	if Automatic("web_shop-1d", "/workspaces/web_shop", "x") {
		t.Error("underscore form is not Claude's")
	}
}

func TestDefault(t *testing.T) {
	ps := []presets.Preset{
		{Name: "shop", Folder: "/home/me/code/web-shop"},
		{Name: "shop review", Folder: "/other/web-shop/"},
		{Name: "api", Folder: "~/billing-api"},
		{Folder: "/x/infra", Options: []string{"--yolo"}}, // no name: its label
	}
	for _, c := range []struct{ cwd, want string }{
		{"/workspaces/web-shop", "shop"}, // first in file order
		{"/workspaces/web-shop/.claude/worktrees/x", "shop"},
		{"/workspaces/billing-api", "api"},
		{"/workspaces/infra", "infra --yolo"},
		{"/workspaces/unknown", "unknown"}, // no preset: repo
	} {
		if got := Default(ps, c.cwd); got != c.want {
			t.Errorf("Default(%q) = %q, want %q", c.cwd, got, c.want)
		}
	}
	if got := Default(nil, "/workspaces/web-shop"); got != "web-shop" {
		t.Errorf("no presets: %q", got)
	}
}

type m map[string]string

func (x m) get(id string) string { return x[id] }

func TestStoreSeesAnotherProcess(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	a, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	b, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Set("one", "alpha"); err != nil {
		t.Fatal(err)
	}
	if got := b.Get("one"); got != "alpha" {
		t.Errorf("b.Get(one) = %q, want alpha (written by a)", got)
	}
	if err := b.Set("two", "beta"); err != nil {
		t.Fatal(err)
	}
	if err := a.Set("three", "gamma"); err != nil {
		t.Fatal(err)
	}
	c, _ := Open(path)
	for id, want := range map[string]string{"one": "alpha", "two": "beta", "three": "gamma"} {
		if got := c.Get(id); got != want {
			t.Errorf("%s = %q, want %q", id, got, want)
		}
	}
	if err := b.Set("one", ""); err != nil {
		t.Fatal(err)
	}
	if got := a.Get("one"); got != "" {
		t.Errorf("a.Get(one) after removal by b = %q, want empty", got)
	}
}

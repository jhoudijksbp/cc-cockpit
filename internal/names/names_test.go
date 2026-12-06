package names

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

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
	ss := []session.Session{{ID: "a", Name: "repo-5d"}, {ID: "b", Name: "repo-8f"}}
	Apply(ss, m{"b": "review"}.get)
	if ss[0].Name != "repo-5d" || ss[0].Named || ss[1].Name != "review" || !ss[1].Named {
		t.Fatalf("%+v", ss)
	}
}

type m map[string]string

func (x m) get(id string) string { return x[id] }

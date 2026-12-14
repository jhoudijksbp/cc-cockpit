package priority

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDefaultSetAndRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "priorities.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Get("new-session"); got != 2 {
		t.Fatalf("new session: P%d, want P2", got)
	}
	if err := s.Set("abc", 1); err != nil {
		t.Fatal(err)
	}
	if got := s.Get("abc"); got != 1 {
		t.Fatalf("after set: P%d", got)
	}
	// Inbox restarted, or the session resumed with the same ID in a new container.
	s2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := s2.Get("abc"); got != 1 {
		t.Fatalf("after reopen: P%d, want P1", got)
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	if len(entries) != 1 {
		t.Fatalf("temp files left behind: %v", entries)
	}
}

func TestSetRejectsBadInput(t *testing.T) {
	s, _ := Open(filepath.Join(t.TempDir(), "p.json"))
	if s.Set("abc", 10) == nil || s.Set("abc", 0) == nil || s.Set("", 1) == nil {
		t.Fatal("expected errors")
	}
}

func TestOpenCorrupt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "p.json")
	if err := os.WriteFile(path, []byte("{nope"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(path); err == nil {
		t.Fatal("expected an error for a corrupt file")
	}
}

func TestStoreSeesAnotherProcess(t *testing.T) {
	path := filepath.Join(t.TempDir(), "priorities.json")
	a, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	b, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Set("one", 1); err != nil {
		t.Fatal(err)
	}
	if got := b.Get("one"); got != 1 {
		t.Errorf("b.Get(one) = %d, want 1 (written by a)", got)
	}
	// b writes another ID: it must keep a's entry.
	if err := b.Set("two", 3); err != nil {
		t.Fatal(err)
	}
	if err := a.Set("three", 4); err != nil {
		t.Fatal(err)
	}
	c, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]int{"one": 1, "two": 3, "three": 4} {
		if got := c.Get(id); got != want {
			t.Errorf("%s = %d, want %d", id, got, want)
		}
	}
}

func TestStoreKeepsCacheOnBrokenFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "priorities.json")
	s, _ := Open(path)
	if err := s.Set("one", 1); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := s.Get("one"); got != 1 {
		t.Errorf("Get after a broken write = %d, want the cached 1", got)
	}
}

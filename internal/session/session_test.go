package session

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// observed is a state file as Claude Code 2.1.330 wrote it (2026-12-04).
const observed = `{"pid":1275,"sessionId":"6c54a71a-4e0c-4acf-a760-aeb51e369258","cwd":"/workspaces/webshop/.claude/worktrees/score-counts-accounts","startedAt":1796383897715,"procStart":"54850609","version":"2.1.330","peerProtocol":1,"kind":"interactive","entrypoint":"cli","pidDomain":"linux::pid:[4026532966]","messagingSocketPath":"/tmp/cc-socks/1275.sock","name":"webshop-d9","nameSource":"derived","status":"waiting","updatedAt":1796384429021,"statusUpdatedAt":1796384429021,"waitingFor":"input needed"}`

func TestParseObserved(t *testing.T) {
	f, err := Parse("1275.json", []byte(observed), time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if f.PID != 1275 || f.SessionID != "6c54a71a-4e0c-4acf-a760-aeb51e369258" ||
		f.Name != "webshop-d9" || f.Status != Waiting ||
		f.WaitingFor != "input needed" || f.ProcStart != "54850609" {
		t.Fatalf("unexpected parse: %+v", f)
	}
	if want := time.UnixMilli(1796384429021); !f.StatusUpdatedAt.Equal(want) {
		t.Fatalf("StatusUpdatedAt = %v, want %v", f.StatusUpdatedAt, want)
	}
}

func TestParseMissingAndUnknownFields(t *testing.T) {
	mod := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	f, err := Parse("x.json", []byte(`{"pid":"42","procStart":123,"somethingNew":{"a":1}}`), mod)
	if err != nil {
		t.Fatal(err)
	}
	if f.PID != 42 || f.ProcStart != "123" || f.Name != "" || f.Status != "" {
		t.Fatalf("unexpected parse: %+v", f)
	}
	if !f.StatusUpdatedAt.Equal(mod) {
		t.Fatalf("without timestamps the file time is used, got %v", f.StatusUpdatedAt)
	}
}

func TestParseFallsBackToUpdatedAt(t *testing.T) {
	f, _ := Parse("x.json", []byte(`{"updatedAt":1000,"statusUpdatedAt":null}`), time.Time{})
	if !f.StatusUpdatedAt.Equal(time.UnixMilli(1000)) {
		t.Fatalf("got %v", f.StatusUpdatedAt)
	}
}

func TestReadDirSkipsBrokenFiles(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o444); err != nil {
			t.Fatal(err)
		}
	}
	write("1275.json", observed)
	write("9.json", `{"pid":`) // half-written
	write("1275.abc.key", "secret-not-read")
	files, err := ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || files[0].PID != 1275 {
		t.Fatalf("got %+v", files)
	}
}

func TestReadDirMissing(t *testing.T) {
	if _, err := ReadDir(filepath.Join(t.TempDir(), "nope")); err == nil {
		t.Fatal("expected an error for a missing directory")
	}
}

func TestReadDirUnreadable(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads any directory")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "1.json"), []byte(`{"pid":1}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o300); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0o700)
	if _, err := ReadDir(dir); err == nil {
		t.Fatal("expected an error for a directory that cannot be listed")
	}
}

func TestPlace(t *testing.T) {
	cases := []struct{ cwd, repo, wt string }{
		{"/workspaces/repo/.claude/worktrees/fix-x", "repo", "fix-x"},
		{"/workspaces/repo/.claude/worktrees/fix-x/sub", "repo", "fix-x"},
		{"/workspaces/repo", "repo", ""},
		{"/workspaces/repo/sub", "repo", ""},
		{"/home/me/thing", "thing", ""},
	}
	for _, c := range cases {
		repo, wt := Place(c.cwd)
		if repo != c.repo || wt != c.wt {
			t.Errorf("Place(%q) = %q, %q; want %q, %q", c.cwd, repo, wt, c.repo, c.wt)
		}
	}
}

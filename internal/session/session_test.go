package session

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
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

// claude-docker's registry (#313): a directory per container, counted only
// while its heartbeat is fresh; the heartbeat is no state file.
func TestReadRegistry(t *testing.T) {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	dir := t.TempDir()
	write := func(container, name, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Join(dir, container), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, container, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	hb := func(age time.Duration) string {
		return fmt.Sprintf(`{"v":1,"container":"x","ts":%d}`, now.Add(-age).Unix())
	}
	write("aaaaaaaaaaaa", ".heartbeat.json", hb(3*time.Second))
	write("aaaaaaaaaaaa", "42.json", `{"pid":42,"sessionId":"a","status":"busy"}`)
	write("bbbbbbbbbbbb", ".heartbeat.json", hb(time.Second))
	write("bbbbbbbbbbbb", "42.json", `{"pid":42,"sessionId":"b","status":"idle"}`)
	write("cccccccccccc", ".heartbeat.json", hb(RegistryStale+time.Second)) // gone
	write("cccccccccccc", "42.json", `{"pid":42,"sessionId":"c","status":"idle"}`)
	write("dddddddddddd", "42.json", `{"pid":42,"sessionId":"d","status":"idle"}`) // no heartbeat yet
	write("eeeeeeeeeeee", ".heartbeat.json", hb(0))                                // live, no session yet
	// Any session can write a heartbeat: one that is forged counts as none.
	write("ffffffffffff", ".heartbeat.json", hb(-time.Hour)) // in the future: would never age
	write("ffffffffffff", "42.json", `{"pid":42,"sessionId":"f","status":"idle"}`)
	write("111111111111", ".heartbeat.json", fmt.Sprintf(`{"ts":%d.5}`, now.Unix())) // not an integer
	write("222222222222", ".heartbeat.json", fmt.Sprintf(`{"ts":"%d"}`, now.Unix())) // a string
	write("444444444444", ".heartbeat.json", hb(-3*time.Second))                     // clock skew: live
	// Any session can create a directory: only a container's default hostname counts.
	for _, name := range []string{"a", "dev", "AAAAAAAAAAAA", "aaaaaaaaaaaab"} {
		write(name, ".heartbeat.json", hb(0))
		write(name, "42.json", `{"pid":42,"sessionId":"planted","status":"idle"}`)
	}
	// A FIFO as heartbeat or state file must not block the read.
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(filepath.Join(dir, "333333333333"), 0o700))
	must(syscall.Mkfifo(filepath.Join(dir, "333333333333", ".heartbeat.json"), 0o600))
	must(syscall.Mkfifo(filepath.Join(dir, "aaaaaaaaaaaa", "43.json"), 0o600))

	var (
		files []File
		live  []string
		err   error
	)
	done := make(chan struct{})
	go func() { files, live, err = ReadRegistry(dir, now); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("ReadRegistry blocked on a FIFO")
	}
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(live, ","); got != "444444444444,aaaaaaaaaaaa,bbbbbbbbbbbb,eeeeeeeeeeee" {
		t.Fatalf("live = %s", got)
	}
	if len(files) != 2 || files[0].SessionID != "a" || files[0].Container != "aaaaaaaaaaaa" ||
		files[1].SessionID != "b" || files[1].Container != "bbbbbbbbbbbb" {
		t.Fatalf("files = %+v", files)
	}

	files, live, err = ReadRegistry(filepath.Join(dir, "none"), now)
	if err != nil || files != nil || live != nil {
		t.Fatalf("missing registry: %v %v %v", files, live, err)
	}
}

package alert

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"cc-cockpit/internal/session"
	"cc-cockpit/internal/transcript"
)

var t0 = time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)

func s(id, status string, since time.Time) session.Session {
	return session.Session{ID: id, Name: "name-" + id, Cwd: "/workspaces/repo", Status: status, Since: since}
}

func prio(p map[string]int) func(string) int {
	return func(id string) int {
		if v, ok := p[id]; ok {
			return v
		}
		return 2
	}
}

func ids(ss []session.Session) []string {
	var out []string
	for _, x := range ss {
		out = append(out, x.ID)
	}
	return out
}

// runs Run against dir and returns the alerted IDs.
func runOnce(t *testing.T, dir string, sessions []session.Session, p map[string]int) []string {
	t.Helper()
	var sent []string
	if err := Run(dir, sessions, prio(p), func(x session.Session) error { sent = append(sent, x.ID); return nil }); err != nil {
		t.Fatal(err)
	}
	return sent
}

// Spec: "After install", "P1 session finishes its turn", "No repeats", "Not for
// P2 or P3", and a new wait after busy alerts again.
func TestScenarios(t *testing.T) {
	dir := t.TempDir()
	p := map[string]int{"a": 1, "b": 1, "c": 2}

	// First run: a and b already need the user; no alerts.
	if got := runOnce(t, dir, []session.Session{s("a", session.Idle, t0), s("b", session.Waiting, t0), s("c", session.Idle, t0)}, p); got != nil {
		t.Fatalf("first run alerted %v", got)
	}
	// a works, b still waits, c (P2) waits: nothing.
	if got := runOnce(t, dir, []session.Session{s("a", session.Busy, t0.Add(time.Minute)), s("b", session.Waiting, t0), s("c", session.Waiting, t0.Add(time.Minute))}, p); got != nil {
		t.Fatalf("alerted %v", got)
	}
	// a finishes its turn: one alert.
	idle := []session.Session{s("a", session.Idle, t0.Add(2*time.Minute)), s("b", session.Waiting, t0)}
	if got := runOnce(t, dir, idle, p); !reflect.DeepEqual(got, []string{"a"}) {
		t.Fatalf("alerted %v, want [a]", got)
	}
	// Still idle on the next refresh: no repeat.
	if got := runOnce(t, dir, idle, p); got != nil {
		t.Fatalf("repeated %v", got)
	}
	// Busy, then idle again: alerts again.
	runOnce(t, dir, []session.Session{s("a", session.Busy, t0.Add(3*time.Minute))}, p)
	if got := runOnce(t, dir, []session.Session{s("a", session.Idle, t0.Add(4*time.Minute))}, p); !reflect.DeepEqual(got, []string{"a"}) {
		t.Fatalf("alerted %v, want [a]", got)
	}
}

func TestLockHeldSkips(t *testing.T) {
	dir := t.TempDir()
	runOnce(t, dir, nil, nil) // first run, creates the state
	if err := os.WriteFile(filepath.Join(dir, lockFile), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	got := runOnce(t, dir, []session.Session{s("a", session.Idle, t0)}, map[string]int{"a": 1})
	if got != nil {
		t.Fatalf("alerted while another client held the lock: %v", got)
	}
	// A lock left over from a crash is taken over.
	old := time.Now().Add(-time.Minute)
	os.Chtimes(filepath.Join(dir, lockFile), old, old)
	got = runOnce(t, dir, []session.Session{s("a", session.Idle, t0)}, map[string]int{"a": 1})
	if !reflect.DeepEqual(got, []string{"a"}) {
		t.Fatalf("stale lock: alerted %v", got)
	}
	if _, err := os.Stat(filepath.Join(dir, lockFile)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("lock not released")
	}
}

// fake records commands.
type fake struct{ ran [][]string }

func (f *fake) Run(name string, args ...string) (string, error) {
	f.ran = append(f.ran, append([]string{name}, args...))
	return "", nil
}

func TestSendTerminalNotifier(t *testing.T) {
	f := &fake{}
	n := Notifier{R: f, TerminalNotifier: "/opt/homebrew/bin/terminal-notifier", Self: "/Users/me/.local/bin/cockpit"}
	x := s("abc", session.Idle, t0)
	x.Cwd = "/workspaces/repo/.claude/worktrees/fix-x"
	x.Stats = &transcript.Stats{Title: "Fix the retry"}
	if err := n.Send(x); err != nil {
		t.Fatal(err)
	}
	want := []string{"/opt/homebrew/bin/terminal-notifier",
		"-title", "cc-cockpit · P1", "-subtitle", "Fix the retry", "-message", "your turn · repo ⎇ fix-x",
		"-group", "cc-cockpit-abc", "-activate", "com.mitchellh.ghostty",
		"-execute", "'/Users/me/.local/bin/cockpit' open 'abc'"}
	if !reflect.DeepEqual(f.ran[0], want) {
		t.Fatalf("ran\n%q\nwant\n%q", f.ran[0], want)
	}
}

func TestSendOsascript(t *testing.T) {
	f := &fake{}
	x := s("abc", session.Waiting, t0)
	x.WaitingFor = `input "needed"`
	if err := (Notifier{R: f}).Send(x); err != nil {
		t.Fatal(err)
	}
	got := f.ran[0]
	if got[0] != "osascript" || got[1] != "-e" {
		t.Fatalf("ran %q", got)
	}
	want := `display notification "waiting: input \"needed\" · repo" with title "cc-cockpit · P1" subtitle "name-abc"`
	if got[2] != want {
		t.Fatalf("script\n%s\nwant\n%s", got[2], want)
	}
}

func TestSendWithSound(t *testing.T) {
	f := &fake{}
	x := s("abc", session.Idle, t0)
	if err := (Notifier{R: f, TerminalNotifier: "tn", Sound: "Glass"}).Send(x); err != nil {
		t.Fatal(err)
	}
	if got := f.ran[0][len(f.ran[0])-2:]; !reflect.DeepEqual(got, []string{"-sound", "Glass"}) {
		t.Fatalf("terminal-notifier ends with %q", got)
	}
	if err := (Notifier{R: f, Sound: "Glass"}).Send(x); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(f.ran[1][2], ` sound name "Glass"`) {
		t.Fatalf("script %s", f.ran[1][2])
	}
}

func TestTextsFallBackToName(t *testing.T) {
	sub, msg := Texts(s("a", session.Idle, t0))
	if sub != "name-a" || !strings.HasPrefix(msg, "your turn") {
		t.Fatalf("%q %q", sub, msg)
	}
}

func TestTextsUserNameFirst(t *testing.T) {
	x := s("a", session.Idle, t0)
	x.Stats = &transcript.Stats{Title: "Claude's title"}
	if sub, _ := Texts(x); sub != "Claude's title" {
		t.Fatalf("without a name %q", sub)
	}
	x.Name, x.Named = "login bug", true
	if sub, _ := Texts(x); sub != "login bug" {
		t.Fatalf("with a name %q", sub)
	}
}

func TestClick(t *testing.T) {
	dir := t.TempDir()
	at := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	f := &fake{}
	var jumped string
	if err := Click(f, dir, "abc", func(id string) error { jumped = id; return nil }, at); err != nil {
		t.Fatal(err)
	}
	if jumped != "abc" || !reflect.DeepEqual(f.ran, [][]string{{"open", "-b", GhosttyBundle}}) {
		t.Fatalf("jumped %q, ran %q", jumped, f.ran)
	}
	// A failed jump still brings Ghostty forward, and says why in the log.
	err := Click(f, dir, "def", func(string) error { return errors.New("no live session") }, at)
	if err == nil || len(f.ran) != 2 {
		t.Fatalf("err %v, ran %q", err, f.ran)
	}
	b, _ := os.ReadFile(filepath.Join(dir, ClickLog))
	want := "2026-12-05T10:00:00Z open abc: ok\n2026-12-05T10:00:00Z open def: jump: no live session\n"
	if string(b) != want {
		t.Fatalf("log\n%s", b)
	}
}

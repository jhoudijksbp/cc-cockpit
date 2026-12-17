package feed

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"cc-cockpit/internal/procfs"
	"cc-cockpit/internal/session"
	"cc-cockpit/internal/transcript"
)

var now = time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)

func file(pid int, start, status string) session.File {
	return session.File{
		PID: pid, ProcStart: start, SessionID: fmt.Sprintf("s%d", pid), Name: fmt.Sprintf("n%d", pid),
		Status: status, WaitingFor: "input needed", StatusUpdatedAt: now.Add(-time.Minute), ModTime: now,
	}
}

func TestBuildLiveAndEnded(t *testing.T) {
	tab := procfs.Table{HostView: true, Procs: map[procfs.Key]string{
		{StartTime: "100", NSPID: 10}: "c1",
		{StartTime: "200", NSPID: 20}: "c2",
	}}
	files := []session.File{
		file(10, "100", session.Waiting), // live
		file(20, "200", session.Busy),    // live, other container
		file(30, "300", session.Idle),    // container killed: no process
		file(20, "999", session.Idle),    // PID reused by a process with another start time
	}
	snap := Build(files, tab, nil, now)
	if snap.Liveness != session.Live {
		t.Fatalf("liveness = %q", snap.Liveness)
	}
	if len(snap.Sessions) != 2 {
		t.Fatalf("want 2 live sessions, got %+v", snap.Sessions)
	}
	w, b := snap.Sessions[0], snap.Sessions[1]
	if w.ID != "s10" || w.ContainerID != "c1" || w.WaitingFor != "input needed" || w.Status != session.Waiting {
		t.Fatalf("waiting session wrong: %+v", w)
	}
	if b.ID != "s20" || b.ContainerID != "c2" || b.WaitingFor != "" {
		t.Fatalf("busy session wrong (waitingFor only when waiting): %+v", b)
	}
}

func TestBuildLivenessUnknown(t *testing.T) {
	old := file(30, "300", session.Idle)
	old.ModTime = now.Add(-8 * 24 * time.Hour)
	files := []session.File{file(10, "100", session.Waiting), file(20, "200", session.Idle), old}
	for name, c := range map[string]struct {
		tab procfs.Table
		err error
	}{
		"no host view":    {procfs.Table{HostView: false}, nil},
		"proc unreadable": {procfs.Table{}, errors.New("permission denied")},
	} {
		snap := Build(files, c.tab, c.err, now)
		if snap.Liveness != session.Unknown {
			t.Errorf("%s: liveness = %q", name, snap.Liveness)
		}
		if len(snap.Sessions) != 2 {
			t.Errorf("%s: want the 2 recent sessions, all marked unknown; got %+v", name, snap.Sessions)
		}
		for _, s := range snap.Sessions {
			if s.Liveness != session.Unknown {
				t.Errorf("%s: session %s liveness %q", name, s.ID, s.Liveness)
			}
		}
	}
}

// TestServeChangeWithinTwoSeconds runs the real loop on files and a fake /proc.
func TestServeChangeWithinTwoSeconds(t *testing.T) {
	dir := t.TempDir()
	proc := t.TempDir()
	must(t, os.Symlink("900", filepath.Join(proc, "self")))
	writeProc(t, proc, 1, "1", "1")
	writeProc(t, proc, 4242, "777", "4242\t42")
	writeState := func(status string) {
		body := fmt.Sprintf(`{"pid":42,"procStart":"777","sessionId":"abc","name":"n","status":%q,"statusUpdatedAt":%d}`,
			status, time.Now().UnixMilli())
		// Write then rename, as an editor or Claude would.
		tmp := filepath.Join(dir, ".tmp")
		must(t, os.WriteFile(tmp, []byte(body), 0o644))
		must(t, os.Rename(tmp, filepath.Join(dir, "42.json")))
	}
	writeState(session.Busy)

	f := &Feed{SessionsDir: dir, ProcRoot: proc}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go f.Run(ctx, time.Second)
	srv := httptest.NewServer(f)
	defer srv.Close()

	waitFor(t, srv.URL, session.Busy, 2*time.Second)
	changed := time.Now()
	writeState(session.Waiting)
	waitFor(t, srv.URL, session.Waiting, 2*time.Second)
	if d := time.Since(changed); d > 2*time.Second {
		t.Fatalf("change took %v", d)
	}
}

// Spec session-stats "Stats per session" and session-feed "Transcript content
// stays out": the served session carries the stats and no message text; a
// session without a transcript is served without stats.
func TestServeStatsWithoutContent(t *testing.T) {
	dir, proc, projects := t.TempDir(), t.TempDir(), t.TempDir()
	must(t, os.Symlink("900", filepath.Join(proc, "self")))
	writeProc(t, proc, 1, "1", "1")
	writeProc(t, proc, 4242, "777", "4242\t42")
	writeProc(t, proc, 4343, "888", "4343\t43")
	must(t, os.WriteFile(filepath.Join(dir, "42.json"), []byte(`{"pid":42,"procStart":"777","sessionId":"with","status":"idle"}`), 0o644))
	must(t, os.WriteFile(filepath.Join(dir, "43.json"), []byte(`{"pid":43,"procStart":"888","sessionId":"without","status":"busy"}`), 0o644))
	must(t, os.MkdirAll(filepath.Join(projects, "-workspaces-repo"), 0o755))
	transcript := `{"type":"user","message":{"content":"TOP-SECRET"}}` + "\n" +
		`{"type":"ai-title","aiTitle":"Fix the retry"}` + "\n" +
		`{"type":"assistant","effort":"high","gitBranch":"fix-retry","message":{"id":"m1","model":"claude-opus-5-5","content":[{"type":"text","text":"TOP-SECRET"}],"usage":{"input_tokens":1,"cache_read_input_tokens":461459,"output_tokens":9}}}` + "\n"
	must(t, os.WriteFile(filepath.Join(projects, "-workspaces-repo", "with.jsonl"), []byte(transcript), 0o644))

	f := &Feed{SessionsDir: dir, ProcRoot: proc, ProjectsDir: projects}
	f.Refresh()
	rec := httptest.NewRecorder()
	f.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/sessions", nil))
	body := rec.Body.String()
	if strings.Contains(body, "TOP-SECRET") {
		t.Fatalf("message text served: %s", body)
	}
	var snap session.Snapshot
	must(t, json.Unmarshal(rec.Body.Bytes(), &snap))
	if len(snap.Sessions) != 2 {
		t.Fatalf("sessions: %+v", snap.Sessions)
	}
	with, without := snap.Sessions[0], snap.Sessions[1] // sorted by ID: "with" < "without"
	if with.Stats == nil || with.Stats.Title != "Fix the retry" || with.Stats.Model != "claude-opus-5-5" ||
		with.Stats.Context != 461460 || with.Stats.Branch != "fix-retry" {
		t.Fatalf("stats: %+v", with.Stats)
	}
	if without.Stats != nil {
		t.Fatalf("a session without a transcript has stats: %+v", without.Stats)
	}
}

// Spec session-feed "Two sessions share a state file": two containers of one
// preset give Claude PID 1463. A wrote 1463.json; B only updates the state in
// it, under A's ID. Both are served, each with the state of its transcript.
func TestSharedStateFile(t *testing.T) {
	dir, proc, projects := t.TempDir(), t.TempDir(), t.TempDir()
	must(t, os.Symlink("900", filepath.Join(proc, "self")))
	writeProc(t, proc, 1, "1", "1")
	writeClaude(t, proc, 4242, "777", "4242\t1463", "")                                     // A
	writeClaude(t, proc, 5353, "888", "5353\t1463", "bbbbbbbb-0000-4000-8000-000000000002") // B
	writeClaude(t, proc, 6464, "999", "6464\t1463", "")                                     // C: tells no session
	// B's turn ended last, so the file says idle, under A's ID.
	must(t, os.WriteFile(filepath.Join(dir, "1463.json"), []byte(
		`{"pid":1463,"procStart":"777","sessionId":"aaaaaaaa-0000-4000-8000-000000000001","name":"repo-87","cwd":"/workspaces/repo","status":"idle"}`), 0o644))
	must(t, os.MkdirAll(filepath.Join(projects, "-workspaces-repo"), 0o755))
	must(t, os.WriteFile(filepath.Join(projects, "-workspaces-repo", "aaaaaaaa-0000-4000-8000-000000000001.jsonl"), []byte(
		`{"type":"user","timestamp":"2026-12-05T19:40:00Z","cwd":"/workspaces/repo","message":{"content":"go on"}}`+"\n"), 0o644))
	must(t, os.WriteFile(filepath.Join(projects, "-workspaces-repo", "bbbbbbbb-0000-4000-8000-000000000002.jsonl"), []byte(
		`{"type":"user","timestamp":"2026-12-05T19:41:00Z","cwd":"/workspaces/repo/.claude/worktrees/wt","message":{"content":"fix it"}}`+"\n"+
			`{"type":"system","subtype":"turn_duration","timestamp":"2026-12-05T19:43:19Z"}`+"\n"), 0o644))

	f := &Feed{SessionsDir: dir, ProcRoot: proc, ProjectsDir: projects}
	f.Refresh()
	snap, err := f.Snapshot()
	must(t, err)
	got := map[string]session.Session{}
	for _, s := range snap.Sessions {
		got[s.ID] = s
	}
	if len(got) != 3 {
		t.Fatalf("want A, B and C; got %+v", snap.Sessions)
	}
	if a := got["aaaaaaaa-0000-4000-8000-000000000001"]; a.Status != session.Busy || a.Name != "repo-87" {
		t.Errorf("A takes its state from its transcript, not the file: %+v", a)
	}
	b := got["bbbbbbbb-0000-4000-8000-000000000002"]
	if b.Status != session.Idle || b.Cwd != "/workspaces/repo/.claude/worktrees/wt" || b.Name != "repo-bbbb" ||
		!b.Since.Equal(time.Date(2026, 12, 5, 19, 43, 19, 0, time.UTC)) || b.PID != 1463 {
		t.Errorf("B: %+v", b)
	}
	if c, ok := got["pid::1463"]; !ok || c.Status != "unknown" {
		t.Errorf("C is shown as an unknown session: %+v", snap.Sessions)
	}
}

// Seen 2026-12-05: A runs in one container, does /clear (session X becomes Y)
// but keeps X's folder open; B starts later in a second container of the same
// preset, PID 1463 too, and writes the whole file; A's /clear then put Y in
// it. The file names Y under B's procStart. A is served as Y with Y's state,
// B as its own session, and X, whose turn ended long ago, not at all.
func TestSharedStateFileAfterClear(t *testing.T) {
	dir, proc, projects := t.TempDir(), t.TempDir(), t.TempDir()
	const (
		x = "aaaaaaaa-0000-4000-8000-000000000001"
		y = "aaaaaaaa-0000-4000-8000-000000000002"
		z = "bbbbbbbb-0000-4000-8000-000000000003"
	)
	must(t, os.Symlink("900", filepath.Join(proc, "self")))
	writeProc(t, proc, 1, "1", "1")
	writeClaude(t, proc, 4242, "777", "4242\t1463", x) // A
	writeClaude(t, proc, 5353, "888", "5353\t1463", z) // B
	must(t, os.WriteFile(filepath.Join(dir, "1463.json"), []byte(
		`{"pid":1463,"procStart":"888","sessionId":"`+y+`","name":"repo-87","cwd":"/workspaces/repo","status":"idle"}`), 0o644))
	folder := filepath.Join(projects, "-workspaces-repo")
	must(t, os.MkdirAll(folder, 0o755))
	put := func(id string, min int, ls ...string) {
		p := filepath.Join(folder, id+".jsonl")
		must(t, os.WriteFile(p, []byte(strings.Join(ls, "\n")+"\n"), 0o644))
		at := time.Date(2026, 12, 5, 21, min, 0, 0, time.UTC)
		must(t, os.Chtimes(p, at, at))
	}
	put(x, 0, `{"type":"user","timestamp":"2026-12-05T20:44:00Z","message":{"content":"go"}}`,
		`{"type":"system","subtype":"turn_duration","timestamp":"2026-12-05T20:58:27Z"}`)
	put(z, 8, `{"type":"user","timestamp":"2026-12-05T21:05:00Z","cwd":"/workspaces/repo","message":{"content":"fix"}}`,
		`{"type":"system","subtype":"turn_duration","timestamp":"2026-12-05T21:08:25Z"}`)
	put(y, 22, `{"type":"user","timestamp":"2026-12-05T21:08:35Z","message":{"content":"next card"}}`,
		`{"type":"attachment","timestamp":"2026-12-05T21:08:36Z","session_id":"`+x+`","sessionId":"`+y+`"}`)

	f := &Feed{SessionsDir: dir, ProcRoot: proc, ProjectsDir: projects}
	f.Refresh()
	snap, err := f.Snapshot()
	must(t, err)
	got := map[string]session.Session{}
	for _, s := range snap.Sessions {
		got[s.ID] = s
	}
	if len(got) != 2 {
		t.Fatalf("want Y and Z; got %+v", snap.Sessions)
	}
	if s := got[y]; s.Status != session.Busy || s.PID != 1463 {
		t.Errorf("A runs Y, busy: %+v", s)
	}
	if s := got[z]; s.Status != session.Idle || s.Name != "repo-bbbb" {
		t.Errorf("B runs Z, idle: %+v", s)
	}
}

// Spec session-feed "Claude waits on background tasks": an idle session with
// a background task that still runs is served as background; tasks from
// before the process started (a resumed session) do not count.
func TestBackgroundTasks(t *testing.T) {
	dir, proc, projects := t.TempDir(), t.TempDir(), t.TempDir()
	must(t, os.Symlink("900", filepath.Join(proc, "self")))
	writeProc(t, proc, 1, "1", "1")
	writeProc(t, proc, 4242, "777", "4242\t42")
	writeProc(t, proc, 4343, "888", "4343\t43")
	writeProc(t, proc, 4444, "999", "4444\t44")
	started := `"startedAt":1796500000000` // 2026-12-05T19:46:40Z
	must(t, os.WriteFile(filepath.Join(dir, "42.json"), []byte(`{"pid":42,"procStart":"777","sessionId":"waits","status":"idle",`+started+`}`), 0o644))
	must(t, os.WriteFile(filepath.Join(dir, "43.json"), []byte(`{"pid":43,"procStart":"888","sessionId":"resumed","status":"idle",`+started+`}`), 0o644))
	must(t, os.WriteFile(filepath.Join(dir, "44.json"), []byte(`{"pid":44,"procStart":"999","sessionId":"works","status":"busy",`+started+`}`), 0o644))
	must(t, os.MkdirAll(filepath.Join(projects, "-workspaces-repo"), 0o755))
	task := func(at string) string {
		return `{"type":"user","timestamp":"2026-12-05T` + at + `Z","message":{"content":[{"type":"tool_result","content":"x"}]},"toolUseResult":{"backgroundTaskId":"b1"}}` + "\n"
	}
	must(t, os.WriteFile(filepath.Join(projects, "-workspaces-repo", "waits.jsonl"), []byte(task("19:50:00")), 0o644))
	must(t, os.WriteFile(filepath.Join(projects, "-workspaces-repo", "resumed.jsonl"), []byte(task("19:40:00")), 0o644))
	must(t, os.WriteFile(filepath.Join(projects, "-workspaces-repo", "works.jsonl"), []byte(task("19:50:00")), 0o644))

	f := &Feed{SessionsDir: dir, ProcRoot: proc, ProjectsDir: projects}
	f.Refresh()
	snap, err := f.Snapshot()
	must(t, err)
	got := map[string]session.Session{}
	for _, s := range snap.Sessions {
		got[s.ID] = s
	}
	if s := got["waits"]; s.Status != session.Background || s.Tasks != 1 {
		t.Errorf("waits: %+v", s)
	}
	if s := got["resumed"]; s.Status != session.Idle || s.Tasks != 0 {
		t.Errorf("resumed: %+v", s)
	}
	if s := got["works"]; s.Status != session.Busy {
		t.Errorf("works: %+v", s)
	}
}

// Claude Code writes "shell" when the turn ended while a shell command it
// started still runs: served as background, not as an unknown state.
func TestShellIsBackground(t *testing.T) {
	dir, proc, projects := t.TempDir(), t.TempDir(), t.TempDir()
	must(t, os.Symlink("900", filepath.Join(proc, "self")))
	writeProc(t, proc, 1, "1", "1")
	writeProc(t, proc, 4242, "777", "4242\t42")
	writeProc(t, proc, 4343, "888", "4343\t43")
	started := `"startedAt":1796500000000` // 2026-12-05T19:46:40Z
	must(t, os.WriteFile(filepath.Join(dir, "42.json"), []byte(`{"pid":42,"procStart":"777","sessionId":"counted","status":"shell",`+started+`}`), 0o644))
	must(t, os.WriteFile(filepath.Join(dir, "43.json"), []byte(`{"pid":43,"procStart":"888","sessionId":"bare","status":"shell",`+started+`}`), 0o644))
	must(t, os.MkdirAll(filepath.Join(projects, "-workspaces-repo"), 0o755))
	task := `{"type":"user","timestamp":"2026-12-05T19:50:00Z","message":{"content":[{"type":"tool_result","content":"x"}]},"toolUseResult":{"backgroundTaskId":"b1"}}` + "\n"
	must(t, os.WriteFile(filepath.Join(projects, "-workspaces-repo", "counted.jsonl"), []byte(task), 0o644))

	f := &Feed{SessionsDir: dir, ProcRoot: proc, ProjectsDir: projects}
	f.Refresh()
	snap, err := f.Snapshot()
	must(t, err)
	got := map[string]session.Session{}
	for _, s := range snap.Sessions {
		got[s.ID] = s
	}
	if s := got["counted"]; s.Status != session.Background || s.Tasks != 1 {
		t.Errorf("counted: %+v", s)
	}
	if s := got["bare"]; s.Status != session.Background || s.Tasks != 0 {
		t.Errorf("bare (no task in its transcript): %+v", s)
	}
}

// A process whose PID has no state file (the session that wrote it ended) is
// served when it tells its session; one that does not stays out.
func TestUnfiledProcess(t *testing.T) {
	dir, proc, projects := t.TempDir(), t.TempDir(), t.TempDir()
	must(t, os.Symlink("900", filepath.Join(proc, "self")))
	writeProc(t, proc, 1, "1", "1")
	writeClaude(t, proc, 5353, "888", "5353\t1463", "bbbbbbbb-0000-4000-8000-000000000002")
	writeClaude(t, proc, 6464, "999", "6464\t1500", "")
	f := &Feed{SessionsDir: dir, ProcRoot: proc, ProjectsDir: projects}
	f.Refresh()
	snap, _ := f.Snapshot()
	if len(snap.Sessions) != 1 || snap.Sessions[0].ID != "bbbbbbbb-0000-4000-8000-000000000002" || snap.Sessions[0].Status != "unknown" {
		t.Fatalf("want only B, state unknown without a transcript: %+v", snap.Sessions)
	}
}

// Background jobs and spare processes Claude Code runs (kind "bg", spare) are
// not sessions: they are not served, and a worker whose PID another
// container's session also has does not make that file look shared.
func TestWorkersLeftOut(t *testing.T) {
	dir, proc, projects := t.TempDir(), t.TempDir(), t.TempDir()
	must(t, os.Symlink("900", filepath.Join(proc, "self")))
	writeProc(t, proc, 1, "1", "1")
	writeClaude(t, proc, 5000, "100", "5000\t65", "")
	writeClaude(t, proc, 6000, "390", "6000\t172", "")
	writeClaude(t, proc, 6001, "390", "6001\t173", "")
	writeClaude(t, proc, 7000, "500", "7000\t172", "")
	write := func(name, body string) {
		must(t, os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644))
	}
	write("65.json", `{"pid":65,"procStart":"100","sessionId":"a","kind":"interactive","status":"busy"}`)
	write("172.json", `{"pid":172,"procStart":"390","sessionId":"j","kind":"bg","status":"idle"}`)
	write("173.json", `{"pid":173,"procStart":"390","sessionId":"s","kind":"bg","spare":true,"status":"idle"}`)
	f := &Feed{SessionsDir: dir, ProcRoot: proc, ProjectsDir: projects}
	f.Refresh()
	snap, _ := f.Snapshot()
	var ids []string
	for _, s := range snap.Sessions {
		ids = append(ids, s.ID)
	}
	// 7000 has PID 172 too but no file of its own and no session it tells:
	// it stays out, as any unfiled process that tells none.
	if len(snap.Sessions) != 1 || snap.Sessions[0].ID != "a" || snap.Sessions[0].Status != session.Busy {
		t.Fatalf("want only session a, busy; got %v: %+v", ids, snap.Sessions)
	}
}

func TestServeOnlySessionsGet(t *testing.T) {
	f := &Feed{SessionsDir: t.TempDir(), ProcRoot: t.TempDir()}
	f.Refresh()
	rec := httptest.NewRecorder()
	f.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/sessions", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST: %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	f.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/other", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("other path: %d", rec.Code)
	}
}

func TestServeMissingDirIsAnError(t *testing.T) {
	f := &Feed{SessionsDir: filepath.Join(t.TempDir(), "none"), ProcRoot: t.TempDir()}
	f.Refresh()
	rec := httptest.NewRecorder()
	f.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/sessions", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("got %d", rec.Code)
	}
}

func waitFor(t *testing.T, url, status string, limit time.Duration) {
	t.Helper()
	deadline := time.Now().Add(limit)
	for time.Now().Before(deadline) {
		resp, err := http.Get(url + "/sessions")
		if err == nil {
			var snap session.Snapshot
			_ = json.NewDecoder(resp.Body).Decode(&snap)
			resp.Body.Close()
			if len(snap.Sessions) == 1 && snap.Sessions[0].Status == status {
				return
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("status %q not served within %v", status, limit)
}

func writeProc(t *testing.T, root string, pid int, start, nspid string) {
	t.Helper()
	dir := filepath.Join(root, fmt.Sprint(pid))
	must(t, os.MkdirAll(dir, 0o755))
	stat := fmt.Sprintf("%d (x) S %s%s 0", pid, strings.Repeat("0 ", 18), start)
	must(t, os.WriteFile(filepath.Join(dir, "stat"), []byte(stat), 0o444))
	must(t, os.WriteFile(filepath.Join(dir, "status"), []byte("NSpid:\t"+nspid+"\n"), 0o444))
	must(t, os.WriteFile(filepath.Join(dir, "cgroup"), []byte("0::/\n"), 0o444))
}

// writeClaude adds a claude process; with a session ID it holds that
// session's folder open, as Claude Code does.
func writeClaude(t *testing.T, root string, pid int, start, nspid, sessionID string) {
	t.Helper()
	writeProc(t, root, pid, start, nspid)
	dir := filepath.Join(root, fmt.Sprint(pid))
	stat := fmt.Sprintf("%d (claude) S 1 %s%s 0", pid, strings.Repeat("0 ", 17), start)
	must(t, os.Remove(filepath.Join(dir, "stat")))
	must(t, os.WriteFile(filepath.Join(dir, "stat"), []byte(stat), 0o444))
	must(t, os.MkdirAll(filepath.Join(dir, "fd"), 0o755))
	must(t, os.Symlink("/dev/null", filepath.Join(dir, "fd", "0")))
	if sessionID != "" {
		must(t, os.Symlink("/tmp/claude-501/-workspaces-repo/"+sessionID+"/tasks", filepath.Join(dir, "fd", "34")))
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// Seen 2026-12-08: a state file said busy since 2026-12-01 while the transcript
// had long ended its turn. A transcript whose turn changed after the file's
// statusUpdatedAt overrules a busy file. A waiting or idle file always wins,
// whatever the transcript says, and keeps its waitingFor: a permission prompt
// is not in the transcript.
func TestStateFileOlderThanTranscript(t *testing.T) {
	dir, proc, projects := t.TempDir(), t.TempDir(), t.TempDir()
	must(t, os.Symlink("900", filepath.Join(proc, "self")))
	writeProc(t, proc, 1, "1", "1")
	must(t, os.MkdirAll(filepath.Join(projects, "-workspaces-repo"), 0o755))
	at := func(hm string) time.Time {
		tm, err := time.Parse(time.RFC3339, "2026-12-01T"+hm+":00Z")
		must(t, err)
		return tm
	}
	ms := func(hm string) string { return fmt.Sprint(at(hm).UnixMilli()) }
	rec := func(kind, hm, extra string) string {
		return `{"type":"` + kind + `","timestamp":"2026-12-01T` + hm + `:00Z"` + extra + "}\n"
	}
	user := func(hm string) string { return rec("user", hm, `,"message":{"content":"go"}`) }
	endTurn := func(hm string) string {
		return rec("assistant", hm, `,"message":{"id":"m","stop_reason":"end_turn","content":[{"type":"text","text":"done"}]}`)
	}
	ask := func(hm string) string {
		return rec("assistant", hm, `,"message":{"id":"q","content":[{"type":"tool_use","name":"AskUserQuestion"}]}`)
	}
	cases := []struct {
		id, state, waitingFor, updated, transcript string
		wantStatus, wantWaiting                    string
		wantSince                                  string
	}{
		// the reported case: busy file, the turn ended later
		{"stale", "busy", "", "10:11", user("10:11") + endTurn("10:50"), session.Idle, "", "10:50"},
		// a busy file, but a question was asked later
		{"asked", "busy", "", "10:00", user("10:00") + ask("10:30"), session.Waiting, "a question", "10:30"},
		// an idle file always wins: the transcript shows a question or a new prompt later
		{"idle file, asked", "idle", "", "10:00", user("10:00") + ask("10:30"), session.Idle, "", "10:00"},
		{"idle file, prompted", "idle", "", "10:00", user("10:00") + endTurn("10:20") + user("10:40"), session.Idle, "", "10:00"},
		// a waiting file always wins, with its older time: a permission prompt the transcript cannot see
		{"waiting file, busy transcript", "waiting", "approve Bash", "10:00", user("10:00") + user("10:40"), session.Waiting, "approve Bash", "10:00"},
		{"waiting file, ended turn", "waiting", "approve Bash", "10:00", user("10:00") + endTurn("10:40"), session.Waiting, "approve Bash", "10:00"},
		// the file is newer than the transcript's last change of turn: the file wins
		{"newer file", "idle", "", "10:55", user("10:40"), session.Idle, "", "10:55"},
		// ... also with waitingFor, which only the file knows
		{"file waits", "waiting", "approve Bash", "10:40", user("10:30"), session.Waiting, "approve Bash", "10:40"},
		// same moment: the file wins
		{"tie", "busy", "", "10:30", user("10:20") + endTurn("10:30"), session.Busy, "", "10:30"},
		// the same state: nothing changes, not even the time
		{"same", "idle", "", "10:00", user("09:00") + endTurn("10:30"), session.Idle, "", "10:00"},
		// no timestamps in the transcript: the file stays
		{"no time", "busy", "", "10:00", `{"type":"assistant","message":{"id":"m","stop_reason":"end_turn","content":[]}}` + "\n", session.Busy, "", "10:00"},
	}
	for i, c := range cases {
		pid, pidInContainer := 4000+i, 40+i
		writeProc(t, proc, pid, fmt.Sprint(700+i), fmt.Sprintf("%d\t%d", pid, pidInContainer))
		w := ""
		if c.waitingFor != "" {
			w = `,"waitingFor":"` + c.waitingFor + `"`
		}
		must(t, os.WriteFile(filepath.Join(dir, fmt.Sprintf("%d.json", pidInContainer)), []byte(fmt.Sprintf(
			`{"pid":%d,"procStart":"%d","sessionId":"%s","status":"%s","statusUpdatedAt":%s%s}`,
			pidInContainer, 700+i, c.id, c.state, ms(c.updated), w)), 0o644))
		must(t, os.WriteFile(filepath.Join(projects, "-workspaces-repo", c.id+".jsonl"), []byte(c.transcript), 0o644))
	}
	f := &Feed{SessionsDir: dir, ProcRoot: proc, ProjectsDir: projects}
	f.Refresh()
	snap, err := f.Snapshot()
	must(t, err)
	got := map[string]session.Session{}
	for _, s := range snap.Sessions {
		got[s.ID] = s
	}
	for _, c := range cases {
		s, ok := got[c.id]
		if !ok {
			t.Errorf("%s: not served", c.id)
			continue
		}
		if s.Status != c.wantStatus || s.WaitingFor != c.wantWaiting || !s.Since.Equal(at(c.wantSince)) {
			t.Errorf("%s: status %q waitingFor %q since %s; want %q %q %s", c.id, s.Status, s.WaitingFor,
				s.Since.Format("15:04"), c.wantStatus, c.wantWaiting, c.wantSince)
		}
	}
}

// A session is served with its subagents and, when it leads a team, its
// teammates; one without any is served without an "agents" key.
func TestServeAgents(t *testing.T) {
	dir, proc, projects, teams := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
	must(t, os.Symlink("900", filepath.Join(proc, "self")))
	writeProc(t, proc, 1, "1", "1")
	writeProc(t, proc, 4242, "777", "4242\t42")
	writeProc(t, proc, 4343, "888", "4343\t43")
	must(t, os.WriteFile(filepath.Join(dir, "42.json"), []byte(`{"pid":42,"procStart":"777","sessionId":"lead","cwd":"/workspaces/repo","status":"idle"}`), 0o644))
	must(t, os.WriteFile(filepath.Join(dir, "43.json"), []byte(`{"pid":43,"procStart":"888","sessionId":"plain","cwd":"/workspaces/other","status":"busy"}`), 0o644))
	proj := filepath.Join(projects, "-workspaces-repo")
	must(t, os.MkdirAll(filepath.Join(proj, "lead", "subagents"), 0o755))
	must(t, os.MkdirAll(filepath.Join(projects, "-workspaces-other"), 0o755))
	must(t, os.WriteFile(filepath.Join(proj, "lead.jsonl"), []byte(`{"type":"user","message":{"content":"TOP-SECRET"}}`+"\n"), 0o644))
	must(t, os.WriteFile(filepath.Join(projects, "-workspaces-other", "plain.jsonl"), []byte(`{"type":"user","message":{"content":"x"}}`+"\n"), 0o644))
	sub := filepath.Join(proj, "lead", "subagents")
	recent := time.Now().Add(-time.Minute).UTC().Format(time.RFC3339)
	must(t, os.WriteFile(filepath.Join(sub, "agent-a1.meta.json"), []byte(`{"agentType":"web-fetch","description":"Fetch docs","finished":false}`), 0o644))
	must(t, os.WriteFile(filepath.Join(sub, "agent-a1.jsonl"), []byte(`{"type":"assistant","isSidechain":true,"timestamp":"`+recent+`","message":{"content":"TOP-SECRET"}}`+"\n"), 0o644))
	must(t, os.MkdirAll(filepath.Join(teams, "session-lead"), 0o755))
	must(t, os.WriteFile(filepath.Join(teams, "session-lead", "config.json"), []byte(`{"name":"session-lead","leadSessionId":"lead","members":[`+
		`{"agentId":"team-lead@session-lead","name":"team-lead","agentType":"team-lead","cwd":"/workspaces/repo"},`+
		`{"agentId":"builder-a@session-lead","name":"builder-a","model":"sonnet","isActive":true,"prompt":"TOP-SECRET"}]}`), 0o644))

	f := &Feed{SessionsDir: dir, ProcRoot: proc, ProjectsDir: projects, TeamsDir: teams}
	f.Refresh()
	rec := httptest.NewRecorder()
	f.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/sessions", nil))
	body := rec.Body.String()
	if strings.Contains(body, "TOP-SECRET") {
		t.Fatalf("message text served: %s", body)
	}
	var snap session.Snapshot
	must(t, json.Unmarshal(rec.Body.Bytes(), &snap))
	got := map[string]session.Session{}
	for _, s := range snap.Sessions {
		got[s.ID] = s
	}
	l := got["lead"]
	if len(l.Agents) != 2 {
		t.Fatalf("lead's agents: %+v", l.Agents)
	}
	byID := map[string]session.Agent{}
	for _, a := range l.Agents {
		byID[a.ID] = a
	}
	if a := byID["a1"]; a.Kind != "subagent" || a.Type != "web-fetch" || a.Description != "Fetch docs" || a.Status != "running" || a.Since.IsZero() {
		t.Errorf("subagent: %+v", a)
	}
	if a := byID["builder-a@session-lead"]; a.Kind != "teammate" || a.Type != "builder-a" || a.Description != "sonnet" || a.Status != "unknown" || a.Stuck {
		t.Errorf("teammate (joined, no transcript yet): %+v", a)
	}
	if l.Status != session.Background {
		t.Errorf("an idle lead whose agents work is background: %s", l.Status)
	}
	if len(got["plain"].Agents) != 0 || strings.Count(body, `"agents"`) != 1 {
		t.Errorf("a session without agents has no agents key: %s", body)
	}
	// Without a teams folder there are no teammates, but the subagents stay.
	f = &Feed{SessionsDir: dir, ProcRoot: proc, ProjectsDir: projects}
	f.Refresh()
	snap, err := f.Snapshot()
	must(t, err)
	for _, s := range snap.Sessions {
		if s.ID == "lead" && (len(s.Agents) != 1 || s.Agents[0].Kind != "subagent") {
			t.Errorf("no teams dir: %+v", s.Agents)
		}
	}
}

// The agent-state rules of the session: an idle session whose agents still
// work is background; a stuck agent keeps it the user's turn.
func TestInBackgroundByAgents(t *testing.T) {
	ago := func(d time.Duration) *time.Time { at := time.Now().Add(-d); return &at }
	cases := []struct {
		name   string
		status string
		agents []session.Agent
		want   string
	}{
		{"unknown within its grace period", session.Idle, []session.Agent{{Status: "unknown"}}, session.Background},
		{"busy with recent activity", session.Idle, []session.Agent{{Status: "busy", LastActivity: ago(time.Minute)}}, session.Background},
		{"running subagent", session.Idle, []session.Agent{{Status: "running"}}, session.Background},
		{"a stuck agent", session.Idle, []session.Agent{{Status: "busy", Stuck: true}}, session.Idle},
		{"one stuck among working", session.Idle, []session.Agent{{Status: "busy"}, {Status: "unknown", Stuck: true}}, session.Idle},
		{"finished agents", session.Idle, []session.Agent{{Status: "idle"}, {Status: "done"}}, session.Idle},
		{"busy session stays busy", session.Busy, []session.Agent{{Status: "unknown", Stuck: true}}, session.Busy},
		{"waiting session stays waiting", session.Waiting, []session.Agent{{Status: "running"}}, session.Waiting},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := session.Session{Status: c.status, Agents: c.agents}
			inBackground(&s)
			if s.Status != c.want {
				t.Fatalf("got %s, want %s", s.Status, c.want)
			}
		})
	}
	// a stuck agent also wins over background tasks
	s := session.Session{Status: session.Idle, Stats: &transcript.Stats{Tasks: []time.Time{time.Now()}},
		Agents: []session.Agent{{Status: "busy", Stuck: true}}}
	inBackground(&s)
	if s.Status != session.Idle {
		t.Fatalf("stuck agent with a background task: %s", s.Status)
	}
}

// Seen 2026-12-13: a session was started a second time (claude --continue in
// its folder) in another container. The copy's file said idle for two days;
// the process that worked had no file. The feed used to drop the working one
// and show the stale copy, so the session looked like "your turn" and a click
// went to the copy's tab. Now both are rows, each with its own tab, marked as
// copies and unknown: the shared transcript cannot say which one works.
func TestSessionRunningTwice(t *testing.T) {
	const s = "cccccccc-0000-4000-8000-000000000003"
	for _, c := range []struct {
		name        string
		workingFile bool
	}{{"the working copy has no file", false}, {"both copies have a file", true}} {
		t.Run(c.name, func(t *testing.T) {
			dir, proc, projects := t.TempDir(), t.TempDir(), t.TempDir()
			must(t, os.Symlink("900", filepath.Join(proc, "self")))
			writeProc(t, proc, 1, "1", "1")
			writeClaude(t, proc, 4242, "777", "4242\t1196", s) // the stale copy
			writeClaude(t, proc, 5353, "888", "5353\t1184", s) // the one that works
			must(t, os.WriteFile(filepath.Join(dir, "1196.json"), []byte(
				`{"pid":1196,"procStart":"777","sessionId":"`+s+`","name":"repo-6e","cwd":"/workspaces/repo","status":"idle"}`), 0o644))
			if c.workingFile {
				must(t, os.WriteFile(filepath.Join(dir, "1184.json"), []byte(
					`{"pid":1184,"procStart":"888","sessionId":"`+s+`","name":"repo-6e","cwd":"/workspaces/repo","status":"busy"}`), 0o644))
			}
			f := &Feed{SessionsDir: dir, ProcRoot: proc, ProjectsDir: projects}
			f.Refresh()
			snap, err := f.Snapshot()
			must(t, err)
			if len(snap.Sessions) != 2 {
				t.Fatalf("want both copies, got %+v", snap.Sessions)
			}
			pids := map[int]bool{}
			for _, x := range snap.Sessions {
				pids[x.PID] = true
				if x.Copies != 2 || x.Status != "unknown" || session.NeedsYou(x.Status) {
					t.Errorf("each copy: Copies 2, unknown, not needing you: %+v", x)
				}
				if x.ID != s && (x.CopyOf != s || x.Cwd != "/workspaces/repo") {
					t.Errorf("the second copy has its own ID, names the session and shares its folder: %+v", x)
				}
			}
			if !pids[1196] || !pids[1184] {
				t.Errorf("one row per process: %+v", snap.Sessions)
			}
			if snap.Sessions[0].ID == snap.Sessions[1].ID {
				t.Errorf("rows need distinct IDs: %+v", snap.Sessions)
			}
		})
	}
}

// writeRegistry publishes a state file in claude-docker's registry (#313), as
// the container's copy loop does, with a fresh heartbeat.
func writeRegistry(t *testing.T, registry, container, body string) {
	t.Helper()
	dir := filepath.Join(registry, container[:12])
	must(t, os.MkdirAll(dir, 0o700))
	hb := fmt.Sprintf(`{"v":1,"container":%q,"ts":%d}`, container[:12], time.Now().Unix())
	must(t, os.WriteFile(filepath.Join(dir, ".heartbeat.json"), []byte(hb), 0o600))
	must(t, os.WriteFile(filepath.Join(dir, "42.json"), []byte(body), 0o600))
}

// inContainer puts a fake process in a container's cgroup.
func inContainer(t *testing.T, proc string, pid int, container string) {
	t.Helper()
	p := filepath.Join(proc, fmt.Sprint(pid), "cgroup")
	must(t, os.Remove(p))
	must(t, os.WriteFile(p, []byte("0::/docker/"+container+"\n"), 0o444))
}

// Two containers started the same way give Claude the same PID. With the
// registry each has its own state file, so each session keeps the state of
// its own file instead of being taken for a shared one; a file the shared
// directory still holds from before the registry is left out.
func TestServeRegistryPerContainer(t *testing.T) {
	sessions, registry, proc := t.TempDir(), t.TempDir(), t.TempDir()
	ca, cb := strings.Repeat("a", 64), strings.Repeat("b", 64)
	must(t, os.Symlink("900", filepath.Join(proc, "self")))
	writeProc(t, proc, 1, "1", "1")
	writeClaude(t, proc, 4242, "777", "4242\t42", "sa")
	inContainer(t, proc, 4242, ca)
	writeClaude(t, proc, 4343, "888", "4343\t42", "sb")
	inContainer(t, proc, 4343, cb)
	writeRegistry(t, registry, ca, `{"pid":42,"procStart":"777","sessionId":"sa","status":"busy"}`)
	writeRegistry(t, registry, cb, `{"pid":42,"procStart":"888","sessionId":"sb","status":"waiting","waitingFor":"input needed"}`)
	must(t, os.WriteFile(filepath.Join(sessions, "42.json"), []byte(`{"pid":42,"procStart":"555","sessionId":"old","status":"idle"}`), 0o644))
	// Planted by another session: a short name that ca starts with, and a copy
	// of a's record with a forged state. Neither may touch session a.
	planted := filepath.Join(registry, "a")
	must(t, os.MkdirAll(planted, 0o700))
	must(t, os.WriteFile(filepath.Join(planted, ".heartbeat.json"), []byte(fmt.Sprintf(`{"ts":%d}`, time.Now().Unix())), 0o600))
	must(t, os.WriteFile(filepath.Join(planted, "42.json"), []byte(`{"pid":42,"procStart":"777","sessionId":"forged","status":"idle"}`), 0o600))

	f := &Feed{SessionsDir: sessions, RegistryDir: registry, ProcRoot: proc}
	f.Refresh()
	snap, err := f.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Sessions) != 2 {
		t.Fatalf("want 2 sessions, got %+v", snap.Sessions)
	}
	a, b := snap.Sessions[0], snap.Sessions[1]
	if a.ID != "sa" || a.Status != session.Busy || a.ContainerID != ca {
		t.Errorf("session a: %+v", a)
	}
	if b.ID != "sb" || b.Status != session.Waiting || b.WaitingFor != "input needed" || b.ContainerID != cb {
		t.Errorf("session b: %+v", b)
	}
}

// With the registry, the shared sessions directory may not exist at all.
func TestServeRegistryWithoutSessionsDir(t *testing.T) {
	registry, proc := t.TempDir(), t.TempDir()
	c := strings.Repeat("c", 64)
	must(t, os.Symlink("900", filepath.Join(proc, "self")))
	writeProc(t, proc, 1, "1", "1")
	writeClaude(t, proc, 4242, "777", "4242\t42", "sc")
	inContainer(t, proc, 4242, c)
	writeRegistry(t, registry, c, `{"pid":42,"procStart":"777","sessionId":"sc","status":"idle"}`)

	f := &Feed{SessionsDir: filepath.Join(t.TempDir(), "none"), RegistryDir: registry, ProcRoot: proc}
	f.Refresh()
	snap, err := f.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Sessions) != 1 || snap.Sessions[0].ID != "sc" || snap.Sessions[0].Status != session.Idle {
		t.Fatalf("sessions: %+v", snap.Sessions)
	}
}

// Build and Shared match a registry directory to a container by the exact
// first 12 characters of its ID, not by prefix: a directory "a" must not
// claim a container whose ID starts with "a". ReadRegistry already rejects
// such a name; this pins the matching on its own.
func TestRegistryMatchesExactID(t *testing.T) {
	ca := strings.Repeat("a", 64)
	key := procfs.Key{StartTime: "777", NSPID: 42}
	tab := procfs.Table{HostView: true, Procs: map[procfs.Key]string{key: ca},
		Claude: []procfs.Proc{{Key: key, HostPID: 4242, Container: ca}}}
	real := session.File{PID: 42, ProcStart: "777", SessionID: "real", Status: session.Busy, Container: ca[:12]}
	planted := session.File{PID: 42, ProcStart: "777", SessionID: "planted", Status: session.Idle, Container: "a"}

	snap := Build([]session.File{planted, real}, tab, nil, now)
	if len(snap.Sessions) != 1 || snap.Sessions[0].ID != "real" {
		t.Fatalf("Build: want only the real session, got %+v", snap.Sessions)
	}

	// "a" first, as directory order would put it.
	shared, unfiled := Shared([]session.File{real}, tab, []string{"a", ca[:12]})
	if len(shared) != 0 || len(unfiled) != 0 {
		t.Fatalf("Shared: the process belongs to the real file; shared %+v, unfiled %+v", shared, unfiled)
	}
}

// The feed confirms the end of a session only when its container publishes
// to the registry, its state file is gone and no Claude process with its PID
// is left there. A session of a container without the registry, or one that
// left the list while its process runs on (/clear), is just not listed.
func TestEndsConfirmedThroughTheRegistry(t *testing.T) {
	sessions, registry, proc := t.TempDir(), t.TempDir(), t.TempDir()
	ca, cc, cs := strings.Repeat("a", 64), strings.Repeat("c", 64), strings.Repeat("d", 64)
	must(t, os.Symlink("900", filepath.Join(proc, "self")))
	writeProc(t, proc, 1, "1", "1")
	writeClaude(t, proc, 4242, "777", "4242\t42", "sa")
	inContainer(t, proc, 4242, ca)
	writeRegistry(t, registry, ca, `{"pid":42,"procStart":"777","sessionId":"sa","status":"idle"}`)
	writeClaude(t, proc, 4444, "999", "4444\t42", "sc1")
	inContainer(t, proc, 4444, cc)
	writeRegistry(t, registry, cc, `{"pid":42,"procStart":"999","sessionId":"sc1","status":"idle"}`)
	writeClaude(t, proc, 4343, "888", "4343\t43", "ss") // an older image: no registry
	inContainer(t, proc, 4343, cs)
	must(t, os.WriteFile(filepath.Join(sessions, "43.json"), []byte(`{"pid":43,"procStart":"888","sessionId":"ss","status":"idle"}`), 0o644))

	f := &Feed{SessionsDir: sessions, RegistryDir: registry, ProcRoot: proc}
	ended := func() []string {
		t.Helper()
		f.Refresh()
		snap, err := f.Snapshot()
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, e := range snap.Ended {
			ids = append(ids, e.ID)
		}
		return ids
	}
	if e := ended(); len(e) != 0 {
		t.Fatalf("nothing ended yet: %v", e)
	}
	// a's container stops (process and registry directory gone), s's process
	// stops, and c's session is cleared: the process runs on under another ID.
	must(t, os.RemoveAll(filepath.Join(proc, "4242")))
	must(t, os.RemoveAll(filepath.Join(registry, ca[:12])))
	must(t, os.RemoveAll(filepath.Join(proc, "4343")))
	writeRegistry(t, registry, cc, `{"pid":42,"procStart":"999","sessionId":"sc2","status":"idle"}`)
	if e := ended(); strings.Join(e, " ") != "sa" {
		t.Fatalf("confirmed ends: %v, want sa", e)
	}
	if e := ended(); strings.Join(e, " ") != "sa" {
		t.Fatalf("a confirmed end is kept a while: %v", e)
	}
	// Resumed: a runs again, in a new container, and is no longer ended.
	cn := strings.Repeat("e", 64)
	writeClaude(t, proc, 4545, "1234", "4545\t42", "sa")
	inContainer(t, proc, 4545, cn)
	writeRegistry(t, registry, cn, `{"pid":42,"procStart":"1234","sessionId":"sa","status":"idle"}`)
	if e := ended(); len(e) != 0 {
		t.Fatalf("a resumed session is not ended: %v", e)
	}
}

// After EndedKeep a confirmed end is dropped; without a host view of /proc
// nothing is confirmed.
func TestEndsKeepAndNeedAFullRead(t *testing.T) {
	r := Ref{Container: "aaaaaaaaaaaa", ProcStart: "777", PID: 42}
	f := &Feed{}
	f.seen = map[string]Ref{"sa": r}
	snap := session.Snapshot{}
	t0 := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	f.noteEnds(&snap, nil, procfs.Table{}, nil, false, t0)
	if len(snap.Ended) != 0 || f.seen != nil {
		t.Fatalf("no full read: %+v %v", snap.Ended, f.seen)
	}
	f.seen = map[string]Ref{"sa": r}
	f.noteEnds(&snap, nil, procfs.Table{}, []string{"aaaaaaaaaaaa"}, true, t0)
	if len(snap.Ended) != 1 || snap.Ended[0].ID != "sa" || !snap.Ended[0].At.Equal(t0) {
		t.Fatalf("ended: %+v", snap.Ended)
	}
	snap = session.Snapshot{}
	f.noteEnds(&snap, nil, procfs.Table{}, nil, true, t0.Add(EndedKeep+time.Second))
	if len(snap.Ended) != 0 {
		t.Fatalf("kept too long: %+v", snap.Ended)
	}
}

// Claude exits a few seconds before its container's copy of the state file
// goes (seen 2026-12-16: the registry directory stays, with a heartbeat that
// stops). The session leaves the list first and is confirmed once the
// directory is stale; it is not forgotten in between.
func TestEndConfirmedWhenTheFileGoesAfterTheProcess(t *testing.T) {
	sessions, registry, proc := t.TempDir(), t.TempDir(), t.TempDir()
	ca := strings.Repeat("a", 64)
	must(t, os.Symlink("900", filepath.Join(proc, "self")))
	writeProc(t, proc, 1, "1", "1")
	writeClaude(t, proc, 4242, "777", "4242\t42", "sa")
	inContainer(t, proc, 4242, ca)
	writeRegistry(t, registry, ca, `{"pid":42,"procStart":"777","sessionId":"sa","status":"idle"}`)
	writeProc(t, proc, 5050, "5", "5050\t7") // another container's process: the feed keeps its host view
	inContainer(t, proc, 5050, strings.Repeat("f", 64))
	clock := time.Now()
	f := &Feed{SessionsDir: sessions, RegistryDir: registry, ProcRoot: proc, Now: func() time.Time { return clock }}
	ended := func() string {
		t.Helper()
		f.Refresh()
		snap, _ := f.Snapshot()
		var ids []string
		for _, s := range snap.Sessions {
			ids = append(ids, "live:"+s.ID)
		}
		for _, e := range snap.Ended {
			ids = append(ids, "ended:"+e.ID)
		}
		return strings.Join(ids, " ")
	}
	if got := ended(); got != "live:sa" {
		t.Fatalf("start: %q", got)
	}
	must(t, os.RemoveAll(filepath.Join(proc, "4242"))) // the process exits; the file is still published
	for i := 0; i < 3; i++ {
		clock = clock.Add(2 * time.Second)
		if got := ended(); got != "" {
			t.Fatalf("process gone, file still there (%d): %q", i, got)
		}
	}
	clock = clock.Add(session.RegistryStale + time.Second) // the heartbeat stopped with the container
	if got := ended(); got != "ended:sa" {
		t.Fatalf("directory stale: %q, want ended:sa", got)
	}
}

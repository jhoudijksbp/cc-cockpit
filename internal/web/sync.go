package web

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"
)

// DefaultSyncTimeout is how long the sync command may run.
const DefaultSyncTimeout = 5 * time.Minute

// SyncStatus is the "sync" part of /state: the shape of the helper's
// sync.status(), without a schedule (Next is always null; the command runs
// when the user clicks "Sync now").
type SyncStatus struct {
	Running bool    `json:"running"`
	LastRun *string `json:"lastRun"`
	Result  *string `json:"result"`
	Error   *string `json:"error"`
	MR      *SyncMR `json:"mr"`
	Next    *string `json:"next"`
}

// SyncMR is the merge request a sync command reports.
type SyncMR struct {
	IID int    `json:"iid"`
	URL string `json:"url"`
}

type syncState struct {
	mu     sync.Mutex
	status SyncStatus
}

// begin marks a sync as running; false when one runs already.
func (st *syncState) begin() bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.status.Running {
		return false
	}
	st.status.Running = true
	return true
}

func (st *syncState) get() SyncStatus {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.status
}

// syncStatus is nil (null in /state) without a sync command.
func (s *Server) syncStatus() *SyncStatus {
	if s.cfg.SyncCommand == "" {
		return nil
	}
	v := s.ext.sync.get()
	return &v
}

func runShell(ctx context.Context, command string) (string, error) {
	cmd := exec.CommandContext(ctx, "sh", "-c", command)
	// The command runs in its own process group, and a timeout stops the whole
	// group: a child that keeps the output open must not hold the request.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 2 * time.Second
	out, err := cmd.Output()
	var ee *exec.ExitError
	if errors.As(err, &ee) && len(ee.Stderr) > 0 {
		return string(out), errors.New(string(ee.Stderr))
	}
	return string(out), err
}

func firstLine(s string) string {
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			return l
		}
	}
	return ""
}

func lastLine(s string) string {
	ls := strings.Split(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(ls[len(ls)-1])
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

// runSync runs the sync command once (begin said it may) and records the outcome. Its last line of
// output is the result shown on the page; when that line is a JSON object
// {"result": "...", "mr": {"iid": 12, "url": "https://..."}} the result and
// the merge request come from it. A failure shows the first line of the
// error output (or the error), at most 300 characters.
func (s *Server) runSync() {
	st := &s.ext.sync

	timeout := s.cfg.SyncTimeout
	if timeout <= 0 {
		timeout = DefaultSyncTimeout
	}
	run := s.cfg.SyncRun
	if run == nil {
		run = runShell
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	out, err := run(ctx, s.cfg.SyncCommand)
	if err == nil && ctx.Err() != nil {
		err = ctx.Err()
	}
	if err == nil {
		s.MigrateUnits() // a pull may have brought unit files with the old keys
	}

	now := s.cfg.Now().Format("2006-01-02T15:04:05")
	st.mu.Lock()
	defer st.mu.Unlock()
	st.status.Running = false
	if err != nil {
		msg := firstLine(err.Error())
		if ctx.Err() == context.DeadlineExceeded {
			msg = "the sync command timed out after " + timeout.String()
		}
		if msg == "" {
			msg = "the sync command failed"
		}
		msg = clip(msg, 300)
		st.status.Error = &msg
		return
	}
	result := clip(lastLine(out), 300)
	var mr *SyncMR
	var parsed struct {
		Result string  `json:"result"`
		MR     *SyncMR `json:"mr"`
	}
	if json.Unmarshal([]byte(lastLine(out)), &parsed) == nil && (parsed.Result != "" || parsed.MR != nil) {
		result, mr = clip(parsed.Result, 300), parsed.MR
	}
	if result == "" {
		result = "done"
	}
	st.status.LastRun, st.status.Result, st.status.Error, st.status.MR = &now, &result, nil, mr
}

// syncNow is POST /sync/now: it runs the command and waits for it.
func (s *Server) syncNow(w http.ResponseWriter, r *http.Request) {
	var body map[string]any
	if !decode(w, r, &body) {
		return
	}
	if s.cfg.SyncCommand == "" {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "reason": "the unit sync is off in this server (no sync_command)"})
		return
	}
	if !s.ext.sync.begin() {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "reason": "a sync is already running"})
		return
	}
	s.runSync()
	snap, err := s.cfg.Fetch()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "state": s.build(snap, err)})
}

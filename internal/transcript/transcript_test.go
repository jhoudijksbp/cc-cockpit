package transcript

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const secret = "SECRET-PROMPT-TEXT"

// Records shaped as Claude Code 2.1.330 writes them (2026-12-04), shortened.
var lines = []string{
	`{"type":"user","message":{"role":"user","content":"` + secret + `"},"gitBranch":"main","sessionId":"s1"}`,
	`{"type":"ai-title","aiTitle":"Add the inbox","sessionId":"s1"}`,
	// One streamed answer in three records: only the last counts.
	`{"type":"assistant","effort":"high","gitBranch":"add-hub","message":{"id":"m1","model":"claude-opus-5-5","content":[{"type":"text","text":"` + secret + `"}],"usage":{"input_tokens":2,"cache_read_input_tokens":100,"cache_creation_input_tokens":10,"cache_creation":{"ephemeral_5m_input_tokens":0,"ephemeral_1h_input_tokens":10},"output_tokens":1}}}`,
	`{"type":"assistant","effort":"high","gitBranch":"add-hub","message":{"id":"m1","model":"claude-opus-5-5","content":[],"usage":{"input_tokens":2,"cache_read_input_tokens":100,"cache_creation_input_tokens":10,"cache_creation":{"ephemeral_5m_input_tokens":0,"ephemeral_1h_input_tokens":10},"output_tokens":5}}}`,
	`{"type":"assistant","effort":"high","gitBranch":"add-hub","message":{"id":"m1","model":"claude-opus-5-5","content":[],"usage":{"input_tokens":2,"cache_read_input_tokens":100,"cache_creation_input_tokens":10,"cache_creation":{"ephemeral_5m_input_tokens":0,"ephemeral_1h_input_tokens":10},"output_tokens":50}}}`,
	// Another model, without the cache breakdown.
	`{"type":"assistant","message":{"id":"m2","model":"claude-haiku-5-5","usage":{"input_tokens":300,"output_tokens":20,"cache_creation_input_tokens":7}}}`,
}

func write(t *testing.T, dir string, ls ...string) string {
	t.Helper()
	p := filepath.Join(dir, "-workspaces-repo", "s1.jsonl")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(strings.Join(ls, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestStats(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, lines...)
	var r Reader
	s, ok := r.Stats(dir, "s1")
	if !ok {
		t.Fatal("no stats")
	}
	if s.Title != "Add the inbox" || s.Branch != "add-hub" || s.Effort != "high" {
		t.Fatalf("labels: %+v", s)
	}
	// The last answer is haiku's: context = input + cache read + cache writes of that answer.
	if s.Model != "claude-haiku-5-5" || s.Context != 307 {
		t.Fatalf("model %q context %d", s.Model, s.Context)
	}
	opus := s.Usage["claude-opus-5-5"]
	if opus != (Usage{Input: 2, Output: 50, CacheRead: 100, CacheWrite1h: 10}) {
		t.Fatalf("opus counted once, last record: %+v", opus)
	}
	if h := s.Usage["claude-haiku-5-5"]; h != (Usage{Input: 300, Output: 20, CacheWrite5m: 7}) {
		t.Fatalf("haiku: %+v", h)
	}
	b, _ := json.Marshal(s)
	if strings.Contains(string(b), secret) {
		t.Fatal("message text in the stats")
	}
}

func TestGrowsAndHalfLines(t *testing.T) {
	dir := t.TempDir()
	p := write(t, dir, lines[:3]...)
	var r Reader
	s, _ := r.Stats(dir, "s1")
	if s.Model != "claude-opus-5-5" || s.Usage["claude-opus-5-5"].Output != 1 {
		t.Fatalf("first read: %+v", s)
	}
	// Claude appends a record, half of it written so far.
	h, _ := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0)
	h.WriteString(lines[4] + "\n" + lines[5][:20])
	h.Close()
	s, _ = r.Stats(dir, "s1")
	if s.Usage["claude-opus-5-5"].Output != 50 || s.Model != "claude-opus-5-5" {
		t.Fatalf("after growth: %+v", s)
	}
	h, _ = os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0)
	h.WriteString(lines[5][20:] + "\n")
	h.Close()
	s, _ = r.Stats(dir, "s1")
	if s.Model != "claude-haiku-5-5" {
		t.Fatalf("the half line was not completed: %+v", s)
	}
}

func TestReplacedFile(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, lines...)
	var r Reader
	r.Stats(dir, "s1")
	// The file is replaced by a shorter one.
	write(t, dir, lines[1])
	s, _ := r.Stats(dir, "s1")
	if s.Model != "" || len(s.Usage) != 0 || s.Title != "Add the inbox" {
		t.Fatalf("after replace: %+v", s)
	}
}

func TestNoTranscript(t *testing.T) {
	var r Reader
	if _, ok := r.Stats(t.TempDir(), "s1"); ok {
		t.Fatal("expected no stats")
	}
}

func TestKeep(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, lines...)
	var r Reader
	r.Stats(dir, "s1")
	r.Keep(map[string]bool{"other": true})
	if len(r.files) != 0 {
		t.Fatal("ended session not forgotten")
	}
}

// The turn state follows prompts, tool results, questions, interruptions and
// turn ends; slash command echoes and subagent records change nothing.
func TestTurn(t *testing.T) {
	at := func(s string) string { return `"timestamp":"2026-12-05T19:` + s + `Z"` }
	steps := []struct {
		line, turn, since string
	}{
		{`{"type":"user",` + at("00:00") + `,"message":{"content":"<command-name>/model</command-name>"}}`, "", ""},
		{`{"type":"user",` + at("01:00") + `,"cwd":"/workspaces/repo","message":{"content":"` + secret + `"}}`, TurnBusy, "01:00"},
		{`{"type":"assistant",` + at("01:05") + `,"message":{"id":"a","content":[{"type":"tool_use","name":"Bash"}]}}`, TurnBusy, "01:00"},
		{`{"type":"user",` + at("01:06") + `,"message":{"content":[{"type":"tool_result","content":"[Request interrupted by user"}]}}`, TurnBusy, "01:00"},
		{`{"type":"assistant",` + at("01:07") + `,"isSidechain":true,"message":{"id":"x","content":[{"type":"tool_use","name":"AskUserQuestion"}]}}`, TurnBusy, "01:00"},
		{`{"type":"assistant",` + at("01:08") + `,"message":{"id":"b","content":[{"type":"tool_use","name":"AskUserQuestion"}]}}`, TurnWaiting, "01:08"},
		{`{"type":"user",` + at("02:00") + `,"message":{"content":[{"type":"tool_result","content":"ok"}]}}`, TurnBusy, "02:00"},
		{`{"type":"system","subtype":"turn_duration",` + at("03:00") + `}`, TurnIdle, "03:00"},
		{`{"type":"user",` + at("04:00") + `,"message":{"content":"next"}}`, TurnBusy, "04:00"},
		{`{"type":"user",` + at("04:30") + `,"message":{"content":[{"type":"text","text":"[Request interrupted by user]"}]}}`, TurnIdle, "04:30"},
		// A slash command runs a turn without a prompt record.
		{`{"type":"assistant",` + at("05:00") + `,"message":{"id":"c","content":[{"type":"text","text":"` + secret + `"}]}}`, TurnBusy, "05:00"},
	}
	dir := t.TempDir()
	var r Reader
	var ls []string
	for i, s := range steps {
		ls = append(ls, s.line)
		write(t, dir, ls...)
		st, _ := r.Stats(dir, "s1")
		since := ""
		if !st.TurnSince.IsZero() {
			since = st.TurnSince.Format("04:05")
		}
		if st.Turn != s.turn || since != s.since {
			t.Fatalf("step %d: turn %q since %q, want %q %q", i, st.Turn, since, s.turn, s.since)
		}
		if i > 0 && st.Cwd != "/workspaces/repo" {
			t.Fatalf("step %d: cwd %q", i, st.Cwd)
		}
		if b, _ := json.Marshal(st); strings.Contains(string(b), secret) || strings.Contains(string(b), "busy") {
			t.Fatalf("served: %s", b)
		}
	}
}

// /name is not in the state file: Claude Code writes a custom-title record,
// next to the ai-title. The last custom title counts.
func TestCustomTitleLastOneWins(t *testing.T) {
	dir := t.TempDir()
	var r Reader
	ls := []string{
		`{"type":"user","message":{"content":"` + secret + `"}}`,
		`{"type":"ai-title","aiTitle":"Shop checkout redesign story","sessionId":"s1"}`,
	}
	write(t, dir, ls...)
	st, _ := r.Stats(dir, "s1")
	if st.Title != "Shop checkout redesign story" || st.CustomTitle != "" {
		t.Fatalf("before /name: %+v", st)
	}
	ls = append(ls, `{"type":"custom-title","customTitle":"Release gate","sessionId":"s1"}`)
	write(t, dir, ls...)
	st, _ = r.Stats(dir, "s1")
	if st.CustomTitle != "Release gate" || st.Title != "Shop checkout redesign story" {
		t.Fatalf("after /name: %+v", st)
	}
	ls = append(ls, `{"type":"custom-title","customTitle":"Release gate 2","sessionId":"s1"}`,
		`{"type":"custom-title","customTitle":"","sessionId":"s1"}`, // an empty one changes nothing
		`{"type":"ai-title","aiTitle":"Another title","sessionId":"s1"}`)
	write(t, dir, ls...)
	st, _ = r.Stats(dir, "s1")
	if st.CustomTitle != "Release gate 2" || st.Title != "Another title" {
		t.Fatalf("last one wins: %+v", st)
	}
	b, _ := json.Marshal(st)
	if !strings.Contains(string(b), `"customTitle":"Release gate 2"`) || strings.Contains(string(b), secret) {
		t.Fatalf("served: %s", b)
	}
	if b, _ := json.Marshal(Stats{}); strings.Contains(string(b), "customTitle") {
		t.Fatalf("an unset custom title is not served: %s", b)
	}
}

// A manual /compact ends with the summary written as a user record with string
// content. It is not a prompt: the session stays idle (seen 2026-12-08).
func TestCompactSummaryDoesNotStartATurn(t *testing.T) {
	at := func(s string) string { return `"timestamp":"2026-12-07T` + s + `Z"` }
	steps := []struct {
		line, turn, since string
	}{
		{`{"type":"user",` + at("20:00:00") + `,"message":{"content":"` + secret + `"}}`, TurnBusy, "00:00"},
		{`{"type":"assistant",` + at("20:22:00") + `,"message":{"id":"a","stop_reason":"end_turn","content":[{"type":"text","text":"done"}]}}`, TurnIdle, "22:00"},
		// /compact: the command echo and its stdout are ignored already.
		{`{"type":"user",` + at("20:48:00") + `,"message":{"content":"<command-name>/compact</command-name>"}}`, TurnIdle, "22:00"},
		{`{"type":"user",` + at("20:48:01") + `,"message":{"content":"<local-command-stdout>Compacted</local-command-stdout>"}}`, TurnIdle, "22:00"},
		// the summary: string content, flagged as compact summary
		{`{"type":"user",` + at("20:48:02") + `,"isCompactSummary":true,"isVisibleInTranscriptOnly":true,"message":{"role":"user","content":"This session is being continued from a previous conversation that ran out of context. ` + secret + `"}}`, TurnIdle, "22:00"},
		{`{"type":"pr-link",` + at("20:48:03") + `,"prNumber":1}`, TurnIdle, "22:00"},
		// either flag alone is enough
		{`{"type":"user",` + at("20:49:00") + `,"isVisibleInTranscriptOnly":true,"message":{"content":"shown only in the transcript"}}`, TurnIdle, "22:00"},
		{`{"type":"user",` + at("20:49:30") + `,"isCompactSummary":true,"message":{"content":"summary"}}`, TurnIdle, "22:00"},
		// a real prompt afterwards still starts a turn, and flags set to false do not matter
		{`{"type":"user",` + at("20:50:00") + `,"isCompactSummary":false,"isVisibleInTranscriptOnly":false,"message":{"content":"next"}}`, TurnBusy, "50:00"},
	}
	dir := t.TempDir()
	var r Reader
	var ls []string
	for i, s := range steps {
		ls = append(ls, s.line)
		write(t, dir, ls...)
		st, _ := r.Stats(dir, "s1")
		since := ""
		if !st.TurnSince.IsZero() {
			since = st.TurnSince.Format("04:05")
		}
		if st.Turn != s.turn || since != s.since {
			t.Fatalf("step %d: turn %q since %q, want %q %q", i, st.Turn, since, s.turn, s.since)
		}
	}
}

// Claude Code does not always write turn_duration. An answer with stop_reason
// end_turn ends the turn anyway; one that asks the user a question still waits.
func TestTurnEndsOnEndTurnWithoutTurnDuration(t *testing.T) {
	at := func(s string) string { return `"timestamp":"2026-12-05T19:` + s + `Z"` }
	steps := []struct {
		line, turn, since string
	}{
		{`{"type":"user",` + at("01:00") + `,"message":{"content":"` + secret + `"}}`, TurnBusy, "01:00"},
		// A streamed answer: the first records have no stop reason yet.
		{`{"type":"assistant",` + at("01:05") + `,"message":{"id":"a","stop_reason":null,"content":[{"type":"tool_use","name":"Bash"}]}}`, TurnBusy, "01:00"},
		{`{"type":"assistant",` + at("01:30") + `,"message":{"id":"b","stop_reason":null,"content":[{"type":"text","text":"` + secret + `"}]}}`, TurnBusy, "01:00"},
		{`{"type":"assistant",` + at("01:31") + `,"message":{"id":"b","stop_reason":"end_turn","content":[]}}`, TurnIdle, "01:31"},
		// More records of the same turn change nothing, not even the time.
		{`{"type":"assistant",` + at("01:32") + `,"message":{"id":"b","stop_reason":"end_turn","content":[]}}`, TurnIdle, "01:31"},
		{`{"type":"system","subtype":"turn_duration",` + at("01:33") + `}`, TurnIdle, "01:31"},
		{`{"type":"user",` + at("02:00") + `,"message":{"content":"again"}}`, TurnBusy, "02:00"},
		// A question to the user stays waiting, also with end_turn on the record.
		{`{"type":"assistant",` + at("02:10") + `,"message":{"id":"c","stop_reason":"end_turn","content":[{"type":"tool_use","name":"AskUserQuestion"}]}}`, TurnWaiting, "02:10"},
		{`{"type":"user",` + at("02:20") + `,"message":{"content":[{"type":"tool_result","content":"ok"}]}}`, TurnBusy, "02:20"},
		{`{"type":"assistant",` + at("02:30") + `,"message":{"id":"d","stop_reason":"end_turn","content":[{"type":"tool_use","name":"ExitPlanMode"}]}}`, TurnWaiting, "02:30"},
		// A sidechain (sub-agent) answer does not end the main turn.
		{`{"type":"user",` + at("03:00") + `,"message":{"content":"more"}}`, TurnBusy, "03:00"},
		{`{"type":"assistant",` + at("03:05") + `,"isSidechain":true,"message":{"id":"e","stop_reason":"end_turn","content":[]}}`, TurnBusy, "03:00"},
		// A slash command's answer without a prompt record, ending at once.
		{`{"type":"assistant",` + at("03:10") + `,"message":{"id":"f","stop_reason":"end_turn","content":[{"type":"text","text":"x"}]}}`, TurnIdle, "03:10"},
		{`{"type":"assistant",` + at("04:00") + `,"message":{"id":"g","stop_reason":"tool_use","content":[{"type":"tool_use","name":"Bash"}]}}`, TurnBusy, "04:00"},
	}
	dir := t.TempDir()
	var r Reader
	var ls []string
	for i, s := range steps {
		ls = append(ls, s.line)
		write(t, dir, ls...)
		st, _ := r.Stats(dir, "s1")
		since := ""
		if !st.TurnSince.IsZero() {
			since = st.TurnSince.Format("04:05")
		}
		if st.Turn != s.turn || since != s.since {
			t.Fatalf("step %d: turn %q since %q, want %q %q", i, st.Turn, since, s.turn, s.since)
		}
	}
}

// Background tasks run from the tool result that launched them until their
// notification reaches Claude, as Claude Code 2.1.322 writes them (2026-12-05,
// shortened). A notification only queued has not reached Claude yet.
func TestBackgroundTasks(t *testing.T) {
	at := func(s string) string { return `"timestamp":"2026-12-05T20:` + s + `Z"` }
	notif := func(id string) string {
		return `<task-notification>\n<task-id>` + id + `</task-id>\n<tool-use-id>toolu_x</tool-use-id>\n<status>completed</status>\n<summary>` + secret + `</summary>\n</task-notification>`
	}
	steps := []struct {
		line  string
		tasks []string // start times of the tasks that run
	}{
		// A shell command and an agent, both in the background.
		{`{"type":"user",` + at("00:00") + `,"message":{"content":[{"type":"tool_result","tool_use_id":"toolu_1","content":"` + secret + `"}]},"toolUseResult":{"stdout":"","stderr":"","interrupted":false,"backgroundTaskId":"b2yt7pi0k"}}`, []string{"00:00"}},
		{`{"type":"user",` + at("01:00") + `,"message":{"content":[{"type":"tool_result","tool_use_id":"toolu_2","content":[]}]},"toolUseResult":{"isAsync":true,"status":"async_launched","agentId":"a56f55c177fe0d2e0","prompt":"` + secret + `"}}`, []string{"00:00", "01:00"}},
		// A foreground result, and one whose result is a string, change nothing.
		{`{"type":"user",` + at("01:30") + `,"message":{"content":[{"type":"tool_result","content":"ok"}]},"toolUseResult":{"stdout":"<task-id>b2yt7pi0k</task-id>"}}`, []string{"00:00", "01:00"}},
		{`{"type":"user",` + at("01:31") + `,"message":{"content":[{"type":"tool_result","content":"no"}]},"toolUseResult":"Error: no"}`, []string{"00:00", "01:00"}},
		// Queued while the turn runs: not yet; then taken in mid-turn.
		{`{"type":"queue-operation","operation":"enqueue",` + at("02:00") + `,"content":"` + notif("b2yt7pi0k") + `"}`, []string{"00:00", "01:00"}},
		{`{"type":"queue-operation","operation":"remove","reason":"absorbed_mid_turn",` + at("02:01") + `,"content":"` + notif("b2yt7pi0k") + `"}`, []string{"01:00"}},
		// A subagent's records change nothing.
		{`{"type":"user","isSidechain":true,` + at("02:30") + `,"message":{"content":"` + notif("a56f55c177fe0d2e0") + `"}}`, []string{"01:00"}},
		// The agent's notification starts a new turn.
		{`{"type":"user",` + at("03:00") + `,"origin":{"kind":"task-notification"},"message":{"content":"` + notif("a56f55c177fe0d2e0") + `"}}`, nil},
		// Another task, stopped with TaskStop.
		{`{"type":"user",` + at("04:00") + `,"message":{"content":[{"type":"tool_result","content":"` + secret + `"}]},"toolUseResult":{"backgroundTaskId":"bho9h8pxh","timedOutAfterMs":120000}}`, []string{"04:00"}},
		{`{"type":"user",` + at("05:00") + `,"message":{"content":[{"type":"tool_result","content":"stopped"}]},"toolUseResult":{"message":"` + secret + `","task_id":"bho9h8pxh","task_type":"local_bash"}}`, nil},
		// One more, delivered as an attachment.
		{`{"type":"user",` + at("06:00") + `,"message":{"content":[{"type":"tool_result","content":""}]},"toolUseResult":{"backgroundTaskId":"bumyz1tpz"}}`, []string{"06:00"}},
		{`{"type":"attachment",` + at("07:00") + `,"attachment":{"type":"queued_command","prompt":"` + notif("bumyz1tpz") + `"}}`, nil},
	}
	dir := t.TempDir()
	var r Reader
	var ls []string
	for i, s := range steps {
		ls = append(ls, s.line)
		write(t, dir, ls...)
		st, _ := r.Stats(dir, "s1")
		var got []string
		for _, at := range st.Tasks {
			got = append(got, at.Format("04:05"))
		}
		if strings.Join(got, ",") != strings.Join(s.tasks, ",") {
			t.Fatalf("step %d: tasks %v, want %v", i, got, s.tasks)
		}
		if b, _ := json.Marshal(st); strings.Contains(string(b), secret) {
			t.Fatalf("served: %s", b)
		}
	}
}

// /clear starts a new transcript in the same process; its attachment records
// name the session the process started with. Current follows that to the
// newest one, and ignores session_id keys nested in an attachment.
func TestCurrentAfterClear(t *testing.T) {
	dir := t.TempDir()
	folder := filepath.Join(dir, "-workspaces-repo")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	const first = "aaaaaaaa-0000-4000-8000-000000000001"
	put := func(id string, at time.Time, ls ...string) {
		t.Helper()
		p := filepath.Join(folder, id+".jsonl")
		if err := os.WriteFile(p, []byte(strings.Join(ls, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
	}
	att := func(origin, self string) string {
		return `{"attachment":{"type":"date"},"type":"attachment","session_id":"` + origin + `","sessionId":"` + self + `"}`
	}
	t0 := time.Date(2026, 12, 5, 21, 0, 0, 0, time.UTC)
	var r Reader
	put(first, t0, att(first, first))
	if got := r.Current(dir, first); got != first {
		t.Fatalf("no /clear yet: %q", got)
	}
	if got := r.Current(dir, "bbbbbbbb-0000-4000-8000-000000000009"); got != "bbbbbbbb-0000-4000-8000-000000000009" {
		t.Fatalf("no transcript: %q", got)
	}
	// Right after /clear: no attachment yet, so still the first.
	put("c1", t0.Add(time.Minute), `{"type":"user","message":{"content":"<command-name>/clear</command-name>"}}`)
	if got := r.Current(dir, first); got != first {
		t.Fatalf("new transcript without attachment: %q", got)
	}
	put("c1", t0.Add(2*time.Minute), `{"type":"user","message":{"content":"<command-name>/clear</command-name>"}}`, att(first, "c1"))
	// Another process's session in the same folder, and one whose
	// attachment only nests a session_id.
	put("other", t0.Add(3*time.Minute), att("cccccccc-0000-4000-8000-000000000003", "other"))
	put("nested", t0.Add(4*time.Minute), `{"attachment":{"hook":{"session_id":"`+first+`"}},"type":"attachment","sessionId":"nested"}`)
	// Older than the first transcript: not started by its /clear.
	put("old", t0.Add(-time.Hour), att(first, "old"))
	if got := r.Current(dir, first); got != "c1" {
		t.Fatalf("after /clear: %q", got)
	}
	put("c2", t0.Add(5*time.Minute), att(first, "c2"))
	if got := r.Current(dir, first); got != "c2" {
		t.Fatalf("after a second /clear: %q", got)
	}
	r.Keep(map[string]bool{}) // used in this round: kept
	if len(r.origins) == 0 {
		t.Fatal("Keep dropped searches used since the last Keep")
	}
	r.Keep(map[string]bool{})
	if len(r.origins) != 0 {
		t.Fatalf("Keep left unused searches: %v", r.origins)
	}
}

// The prompt cache lives from the last answer: a main-chain record with usage
// of a real model.
func TestLastAnswer(t *testing.T) {
	dir := t.TempDir()
	var r Reader
	answer := func(at, model, extra string) string {
		return `{"type":"assistant","timestamp":"2026-12-07T` + at + `Z",` + extra + `"message":{"id":"` + at + `","model":"` + model + `","usage":{"input_tokens":5}}}`
	}
	ls := []string{`{"type":"user","timestamp":"2026-12-07T19:00:00Z","message":{"content":"` + secret + `"}}`}
	write(t, dir, ls...)
	st, _ := r.Stats(dir, "s1")
	if b, _ := json.Marshal(st); !st.LastAnswer.IsZero() || strings.Contains(string(b), "lastAnswer") {
		t.Fatalf("no answer yet: %s", b)
	}
	ls = append(ls, answer("20:00:00", "claude-opus-5-5", ""),
		answer("21:00:00", "claude-opus-5-5", `"isSidechain":true,`),
		`{"type":"assistant","timestamp":"2026-12-07T22:00:00Z","message":{"id":"e","model":"<synthetic>","usage":{"input_tokens":0}}}`,
		`{"type":"user","timestamp":"2026-12-07T23:00:00Z","message":{"content":"more"}}`)
	write(t, dir, ls...)
	st, _ = r.Stats(dir, "s1")
	if want := time.Date(2026, 12, 7, 20, 0, 0, 0, time.UTC); !st.LastAnswer.Equal(want) || st.Context != 5 {
		t.Fatalf("last answer: %v, context %d", st.LastAnswer, st.Context)
	}
	if b, _ := json.Marshal(st); !strings.Contains(string(b), `"lastAnswer":"2026-12-07T20:00:00Z"`) {
		t.Fatalf("served: %s", b)
	}
}

// After a compaction the context is what it left, until the next answer.
func TestContextAfterCompaction(t *testing.T) {
	dir := t.TempDir()
	var r Reader
	ls := []string{`{"type":"assistant","timestamp":"2026-12-07T20:00:00Z","message":{"id":"a","model":"claude-opus-5-5","usage":{"cache_read_input_tokens":355000}}}`}
	check := func(line string, want int64) {
		t.Helper()
		ls = append(ls, line)
		write(t, dir, ls...)
		if st, _ := r.Stats(dir, "s1"); st.Context != want {
			t.Fatalf("after %s: context %d, want %d", line, st.Context, want)
		}
	}
	check(`{"type":"system","subtype":"compact_boundary","compactMetadata":{"trigger":"manual"}}`, 355000)
	check(`{"type":"system","subtype":"compact_boundary","isSidechain":true,"compactMetadata":{"postTokens":5}}`, 355000)
	check(`{"type":"system","subtype":"compact_boundary","compactMetadata":{"trigger":"manual","postTokens":20000}}`, 20000)
	check(`{"type":"assistant","message":{"id":"b","model":"claude-opus-5-5","usage":{"cache_read_input_tokens":65000}}}`, 65000)
}

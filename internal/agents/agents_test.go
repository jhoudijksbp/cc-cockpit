package agents

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"cc-cockpit/internal/session"
)

var now = time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)

const secret = "SECRET-MESSAGE-TEXT"

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// put writes a file, creating its folder, with the given modification time.
func put(t *testing.T, path, content string, mod time.Time) {
	t.Helper()
	must(t, os.MkdirAll(filepath.Dir(path), 0o755))
	must(t, os.WriteFile(path, []byte(content), 0o644))
	must(t, os.Chtimes(path, mod, mod))
}

func ago(d time.Duration) time.Time { return now.Add(-d) }

func rec(at time.Time, extra string) string {
	return `{"type":"assistant","isSidechain":true,"timestamp":"` + at.Format("2006-01-02T15:04:05.000Z") + `"` + extra + "}\n"
}

// env is a project folder with a lead transcript, and a teams folder.
type env struct {
	t                           *testing.T
	projects, teams, transcript string
	r                           Reader
}

func newEnv(t *testing.T) *env {
	dir := t.TempDir()
	e := &env{t: t, projects: filepath.Join(dir, "projects", "-workspaces-repo"), teams: filepath.Join(dir, "teams")}
	e.transcript = filepath.Join(e.projects, "lead-session.jsonl")
	put(t, e.transcript, rec(ago(time.Hour), ""), ago(time.Hour))
	must(t, os.MkdirAll(e.teams, 0o755))
	return e
}

func (e *env) subagent(id, kind, desc string, finished bool, last time.Time, lines ...string) {
	dir := filepath.Join(strings.TrimSuffix(e.transcript, ".jsonl"), "subagents")
	m := fmt.Sprintf(`{"agentType":%q,"description":%q,"requestShape":"foreground","finished":%v}`, kind, desc, finished)
	put(e.t, filepath.Join(dir, "agent-"+id+".meta.json"), m, last)
	body := `{"type":"user","isSidechain":true,"agentId":"` + id + `","timestamp":"` + last.Add(-time.Hour).Format(time.RFC3339) +
		`","message":{"role":"user","content":"` + secret + `"}}` + "\n"
	if len(lines) == 0 {
		lines = []string{rec(last, `,"agentId":"`+id+`"`)}
	}
	body += strings.Join(lines, "")
	put(e.t, filepath.Join(dir, "agent-"+id+".jsonl"), body, last)
}

func (e *env) team(name, lead string, mod time.Time, members string) {
	cfg := fmt.Sprintf(`{"name":%q,"leadSessionId":%q,"members":[%s]}`, name, lead, members)
	put(e.t, filepath.Join(e.teams, name, "config.json"), cfg, mod)
}

func (e *env) agents(s Session) []sessionAgent {
	e.t.Helper()
	e.r.Begin(e.teams)
	defer e.r.End(now)
	if s.Transcript == "" {
		s.Transcript = e.transcript
	}
	if s.ID == "" {
		s.ID = "lead-session"
	}
	if s.SameCwd == 0 {
		s.SameCwd = 1
	}
	var out []sessionAgent
	for _, a := range e.r.For(now, s) {
		out = append(out, sessionAgent(a))
	}
	return out
}

func find(as []sessionAgent, id string) (sessionAgent, bool) {
	for _, a := range as {
		if a.ID == id {
			return a, true
		}
	}
	return sessionAgent{}, false
}

const lead = `{"agentId":"team-lead@session-1","name":"team-lead","agentType":"team-lead","cwd":"/workspaces/repo"}`

func TestSubagentsRunningAndRecentlyFinished(t *testing.T) {
	e := newEnv(t)
	e.subagent("run", "web-fetch", "Fetch the docs", false, ago(30*time.Second))
	e.subagent("done", "tech-lead", "Review", true, ago(5*time.Minute))
	e.subagent("old", "tech-lead", "Old review", true, ago(11*time.Minute))
	e.subagent("ancient", "tech-lead", "Never finished", false, ago(25*time.Hour))
	e.subagent("quiet", "Explore", "Long job", false, ago(2*time.Hour)) // unfinished, silent for two hours: still listed

	got := e.agents(Session{})
	var ids []string
	for _, a := range got {
		ids = append(ids, a.ID)
	}
	if strings.Join(ids, ",") != "quiet,run,done" { // running first, longest silent first; then finished
		t.Fatalf("agents: %v", ids)
	}
	run, _ := find(got, "run")
	if run.Kind != "subagent" || run.Type != "web-fetch" || run.Description != "Fetch the docs" ||
		run.Status != "running" || !run.Since.Equal(ago(30*time.Second)) {
		t.Fatalf("running: %+v", run)
	}
	done, _ := find(got, "done")
	if done.Status != "done" || done.Type != "tech-lead" || !done.Since.Equal(ago(5*time.Minute)) {
		t.Fatalf("done: %+v", done)
	}
	if b, _ := json.Marshal(got); strings.Contains(string(b), secret) {
		t.Fatalf("message text served: %s", b)
	}
}

func TestSubagentLastActivityIsTheLastRecordWithATimestamp(t *testing.T) {
	e := newEnv(t)
	last := ago(2 * time.Minute)
	e.subagent("a", "x", "d", false, last.Add(time.Minute), rec(last, ""), `{"type":"summary","summary":"no timestamp here"}`+"\n")
	got := e.agents(Session{})
	if len(got) != 1 || got[0].LastActivity == nil || !got[0].LastActivity.Equal(last) || !got[0].Since.Equal(last.Add(time.Minute)) {
		t.Fatalf("lastActivity: %+v, want %s, since the meta file's time", got, last)
	}
	// the file grows: the cache is refreshed by its modification time
	later := ago(10 * time.Second)
	f := filepath.Join(strings.TrimSuffix(e.transcript, ".jsonl"), "subagents", "agent-a.jsonl")
	h, err := os.OpenFile(f, os.O_APPEND|os.O_WRONLY, 0o644)
	must(t, err)
	_, err = h.WriteString(rec(later, ""))
	must(t, err)
	must(t, h.Close())
	must(t, os.Chtimes(f, now, now))
	if got := e.agents(Session{}); len(got) != 1 || !got[0].LastActivity.Equal(later) || !got[0].Since.Equal(last.Add(time.Minute)) {
		t.Fatalf("after growth: %+v, want lastActivity %s and since unchanged", got, later)
	}
}

func TestSubagentWithoutTimestampsUsesTheFileTime(t *testing.T) {
	e := newEnv(t)
	dir := filepath.Join(strings.TrimSuffix(e.transcript, ".jsonl"), "subagents")
	put(t, filepath.Join(dir, "agent-z.meta.json"), `{"agentType":"x","description":"d","finished":false}`, ago(time.Minute))
	got := e.agents(Session{})
	if len(got) != 1 || got[0].ID != "z" || !got[0].Since.Equal(ago(time.Minute)) || got[0].Status != "unknown" || got[0].LastActivity != nil {
		t.Fatalf("no jsonl: %+v", got)
	}
}

func TestBadAndMissingFilesAreSkipped(t *testing.T) {
	e := newEnv(t)
	dir := filepath.Join(strings.TrimSuffix(e.transcript, ".jsonl"), "subagents")
	put(t, filepath.Join(dir, "agent-bad.meta.json"), `not json`, ago(time.Minute))
	e.subagent("ok", "x", "d", false, ago(time.Minute))
	if got := e.agents(Session{}); len(got) != 1 || got[0].ID != "ok" {
		t.Fatalf("%+v", got)
	}
	if got := e.agents(Session{Transcript: filepath.Join(e.projects, "no-such.jsonl")}); len(got) != 0 {
		t.Fatalf("no transcript, no subagents: %+v", got)
	}
}

func TestTeammatesOfTheTeamTheSessionLeads(t *testing.T) {
	e := newEnv(t)
	e.team("session-1", "lead-session", ago(time.Hour), lead+","+
		`{"agentId":"builder-a@session-1","name":"builder-a","model":"sonnet","isActive":false,"joinedAt":`+fmt.Sprint(ago(3*time.Hour).UnixMilli())+`},`+
		`{"agentId":"builder-b@session-1","name":"builder-b","model":null,"isActive":true,"joinedAt":`+fmt.Sprint(ago(2*time.Hour).UnixMilli())+`},`+
		`{"agentId":"builder-c@session-1","name":"builder-c","joinedAt":0}`)
	e.team("session-2", "someone-else", ago(time.Hour), lead+`,{"agentId":"x@session-2","name":"x","model":"opus","isActive":true}`)
	got := e.agents(Session{Cwd: "/workspaces/other"})
	if len(got) != 3 {
		t.Fatalf("want 3 teammates, got %+v", got)
	}
	// None wrote a transcript: joined, nothing seen since, so unknown (not
	// idle), since they joined, and stuck after five minutes of that.
	a, _ := find(got, "builder-a@session-1")
	if a.Kind != "teammate" || a.Type != "builder-a" || a.Description != "sonnet" || a.Status != "unknown" ||
		!a.Since.Equal(time.UnixMilli(ago(3*time.Hour).UnixMilli())) || a.LastActivity != nil || !a.Stuck {
		t.Fatalf("builder-a: %+v", a)
	}
	b, _ := find(got, "builder-b@session-1")
	if b.Status != "unknown" || b.Description != "" {
		t.Fatalf("builder-b: %+v", b)
	}
	c, _ := find(got, "builder-c@session-1")
	if c.Status != "unknown" || !c.Since.Equal(ago(time.Hour)) { // no joinedAt: the config's time
		t.Fatalf("builder-c: %+v", c)
	}
	if _, ok := find(got, "team-lead@session-1"); ok {
		t.Fatal("the lead is the session itself")
	}
	if _, ok := find(got, "x@session-2"); ok {
		t.Fatal("another session's team")
	}
}

func TestTeammateLastActivityIsFromItsOwnTranscript(t *testing.T) {
	e := newEnv(t)
	joined := ago(3 * time.Hour)
	e.team("session-1", "lead-session", ago(time.Hour), lead+`,{"agentId":"builder-a@session-1","name":"builder-a","model":"sonnet","isActive":true,"joinedAt":`+fmt.Sprint(joined.UnixMilli())+`}`)
	mine := `{"type":"user","agentName":"builder-a","teamName":"session-1","timestamp":"` + ago(2*time.Hour).Format(time.RFC3339) + `","message":{"content":"` + secret + `"}}` + "\n" +
		rec(ago(4*time.Minute), `,"agentName":"builder-a","teamName":"session-1"`)
	put(t, filepath.Join(e.projects, "t-mine.jsonl"), mine, ago(4*time.Minute))
	// not its transcripts: another member, another team, the same name written before it joined, the lead
	put(t, filepath.Join(e.projects, "t-other-member.jsonl"), rec(ago(time.Minute), `,"agentName":"builder-b","teamName":"session-1"`), ago(time.Minute))
	put(t, filepath.Join(e.projects, "t-other-team.jsonl"), rec(ago(time.Minute), `,"agentName":"builder-a","teamName":"session-9"`), ago(time.Minute))
	put(t, filepath.Join(e.projects, "t-before.jsonl"), rec(ago(5*time.Hour), `,"agentName":"builder-a","teamName":"session-1"`), ago(5*time.Hour))
	put(t, filepath.Join(e.projects, "t-plain.jsonl"), rec(ago(time.Minute), ""), ago(time.Minute))
	got := e.agents(Session{})
	at := ago(4 * time.Minute).Truncate(time.Millisecond)
	if len(got) != 1 || got[0].Status != "busy" || !got[0].LastActivity.Equal(at) || !got[0].Since.Equal(at) || got[0].Stuck {
		t.Fatalf("teammate: %+v, want busy, lastActivity and since %s", got, at)
	}
	if b, _ := json.Marshal(got); strings.Contains(string(b), secret) {
		t.Fatalf("message text served: %s", b)
	}
	// found once, then followed: a later record moves since without another search
	f := filepath.Join(e.projects, "t-mine.jsonl")
	h, err := os.OpenFile(f, os.O_APPEND|os.O_WRONLY, 0o644)
	must(t, err)
	_, err = h.WriteString(rec(ago(time.Second), `,"agentName":"builder-a","teamName":"session-1"`))
	must(t, err)
	must(t, h.Close())
	must(t, os.Chtimes(f, now, now))
	// found once, then followed: a later record moves lastActivity without
	// another search; the status did not change, so since stays
	if got := e.agents(Session{}); len(got) != 1 || !got[0].LastActivity.Equal(ago(time.Second).Truncate(time.Millisecond)) || !got[0].Since.Equal(at) {
		t.Fatalf("followed: %+v", got)
	}
}

// After a --continue the team still names the earlier session's ID.
func TestTeamFallbackByCwd(t *testing.T) {
	members := lead + `,{"agentId":"b@t","name":"b","model":"sonnet","isActive":true}`
	cwd := "/workspaces/repo"
	start := ago(2 * time.Hour)           // the session's process started two hours ago
	joined := func(at time.Time) string { // the team's second member, joined at the given time
		return lead + `,{"agentId":"b@t","name":"b","model":"sonnet","isActive":true,"joinedAt":` + fmt.Sprint(at.UnixMilli()) + `}`
	}
	cases := []struct {
		name    string
		setup   func(e *env)
		session Session
		want    int
	}{
		{"exactly one recent team in the cwd", func(e *env) { e.team("t", "old-session", ago(time.Hour), members) }, Session{Cwd: cwd, Started: start}, 1},
		{"two such teams: do not guess", func(e *env) {
			e.team("t", "old-1", ago(time.Hour), members)
			e.team("u", "old-2", ago(2*time.Hour), strings.ReplaceAll(members, "@t", "@u"))
		}, Session{Cwd: cwd, Started: start}, 0},
		{"config older than 24 hours", func(e *env) { e.team("t", "old-session", ago(25*time.Hour), members) }, Session{Cwd: cwd, Started: start}, 0},
		{"another cwd", func(e *env) { e.team("t", "old-session", ago(time.Hour), members) }, Session{Cwd: "/workspaces/other", Started: start}, 0},
		{"no cwd", func(e *env) { e.team("t", "old-session", ago(time.Hour), members) }, Session{}, 0},
		{"two live sessions share the cwd", func(e *env) { e.team("t", "old-session", ago(time.Hour), members) }, Session{Cwd: cwd, SameCwd: 2, Started: start}, 0},
		{"another live session leads it", func(e *env) { e.team("t", "other-live", ago(time.Hour), members) },
			Session{Cwd: cwd, Started: start, LiveIDs: map[string]bool{"other-live": true, "lead-session": true}}, 0},
		{"the leadSessionId match wins over the heuristic", func(e *env) {
			e.team("t", "lead-session", ago(time.Hour), members)
			e.team("u", "old-2", ago(time.Hour), strings.ReplaceAll(members, "@t", "@u"))
		}, Session{Cwd: "/workspaces/elsewhere", Started: start}, 1},
		{"one matching and one old team: the recent one", func(e *env) {
			e.team("t", "old-1", ago(time.Hour), members)
			e.team("u", "old-2", ago(48*time.Hour), strings.ReplaceAll(members, "@t", "@u"))
		}, Session{Cwd: cwd, Started: start}, 1},
		// the team of an earlier session in the same folder: its config and members are older than this process
		{"stale team from an earlier session", func(e *env) { e.team("t", "old-session", ago(3*time.Hour), joined(ago(4*time.Hour))) }, Session{Cwd: cwd, Started: start}, 0},
		// a continued session started before the team was made: the team is newer than the process
		{"continued session that started before the team", func(e *env) { e.team("t", "old-session", ago(time.Hour), joined(ago(time.Hour))) }, Session{Cwd: cwd, Started: ago(5 * time.Hour)}, 1},
		{"config older than the process, a member joined after it started", func(e *env) { e.team("t", "old-session", ago(3*time.Hour), joined(ago(time.Hour))) }, Session{Cwd: cwd, Started: start}, 1},
		{"config exactly at the process start", func(e *env) { e.team("t", "old-session", start, members) }, Session{Cwd: cwd, Started: start}, 1},
		{"process start unknown: no fallback", func(e *env) { e.team("t", "old-session", ago(time.Hour), members) }, Session{Cwd: cwd}, 0},
		{"the leadSessionId match needs no start time", func(e *env) { e.team("t", "lead-session", ago(3*time.Hour), members) }, Session{Cwd: cwd}, 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			c.setup(e)
			if got := e.agents(c.session); len(got) != c.want {
				t.Fatalf("%+v", got)
			}
		})
	}
}

func TestTeamsAreReadAgainOnlyWhenTheConfigChanges(t *testing.T) {
	e := newEnv(t)
	put(t, filepath.Join(e.projects, "t-a.jsonl"), rec(ago(2*time.Minute), `,"agentName":"a","teamName":"session-1"`), ago(2*time.Minute))
	e.team("session-1", "lead-session", ago(time.Hour), lead+`,{"agentId":"a@s","name":"a","model":"m","isActive":false}`)
	if got := e.agents(Session{}); len(got) != 1 || got[0].Status != "idle" {
		t.Fatalf("%+v", got)
	}
	e.team("session-1", "lead-session", ago(time.Minute), lead+`,{"agentId":"a@s","name":"a","model":"m","isActive":true}`)
	if got := e.agents(Session{}); len(got) != 1 || got[0].Status != "busy" {
		t.Fatalf("after the config changed: %+v", got)
	}
	put(t, filepath.Join(e.teams, "session-1", "config.json"), "broken", ago(time.Second))
	if got := e.agents(Session{}); len(got) != 0 {
		t.Fatalf("a broken config gives no teammates: %+v", got)
	}
}

func TestNoTeamsDirAndNoTranscript(t *testing.T) {
	e := newEnv(t)
	e.team("session-1", "lead-session", ago(time.Hour), lead+`,{"agentId":"a@s","name":"a","isActive":true}`)
	e.r.Begin("")
	if got := e.r.For(now, Session{ID: "lead-session", Transcript: e.transcript, SameCwd: 1}); len(got) != 0 {
		t.Fatalf("no teams dir: %+v", got)
	}
	e.r.End(now)
	got := e.agents(Session{Transcript: filepath.Join(e.projects, "nope", "x.jsonl")})
	if len(got) != 1 { // a transcript path nothing is under: still the teammates, with the config time
		t.Fatalf("%+v", got)
	}
}

// A transcript whose first records carry no agentName yet is not forgotten for
// good: when the file grows and the name appears, the teammate is found.
func TestEmptyIdentIsReadAgainWhenTheFileChanges(t *testing.T) {
	e := newEnv(t)
	joined := ago(3 * time.Hour)
	e.team("session-1", "lead-session", ago(time.Hour), lead+`,{"agentId":"builder-a@session-1","name":"builder-a","model":"sonnet","isActive":true,"joinedAt":`+fmt.Sprint(joined.UnixMilli())+`}`)
	f := filepath.Join(e.projects, "t-mine.jsonl")
	put(t, f, `{"type":"queue-operation","timestamp":"`+ago(2*time.Hour).Format(time.RFC3339)+`"}`+"\n", ago(2*time.Hour))
	got := e.agents(Session{})
	if len(got) != 1 || !got[0].Since.Equal(joined.Truncate(time.Millisecond)) {
		t.Fatalf("before its name is written: %+v", got) // since falls back to joinedAt
	}
	// Past the rescan interval, the file now names the teammate.
	h, err := os.OpenFile(f, os.O_APPEND|os.O_WRONLY, 0o644)
	must(t, err)
	_, err = h.WriteString(rec(ago(time.Minute), `,"agentName":"builder-a","teamName":"session-1"`))
	must(t, err)
	must(t, h.Close())
	must(t, os.Chtimes(f, ago(time.Minute), ago(time.Minute)))
	e.r.Begin(e.teams)
	later := now.Add(time.Minute)
	out := e.r.For(later, Session{ID: "lead-session", Transcript: e.transcript, SameCwd: 1})
	e.r.End(later)
	if len(out) != 1 || !out[0].Since.Equal(ago(time.Minute).Truncate(time.Millisecond)) {
		t.Fatalf("after its name is written: %+v", out)
	}
}

// End uses the time it is given, not the clock.
func TestEndForgetsSearchesByTheGivenTime(t *testing.T) {
	var r Reader
	r.Begin("")
	r.scanned["a"], r.scanned["b"] = now.Add(-2*time.Hour), now.Add(-time.Minute)
	r.End(now)
	if _, ok := r.scanned["a"]; ok {
		t.Fatal("a search over an hour old is kept")
	}
	if _, ok := r.scanned["b"]; !ok {
		t.Fatal("a recent search is forgotten")
	}
}

// sessionAgent is session.Agent, so the tests read well.
type sessionAgent = session.Agent

// A teammate of the tmux backend writes its transcript like an in-process one,
// in the lead's project folder, with agentName and teamName on its records.
func TestTmuxBackendTeammate(t *testing.T) {
	e := newEnv(t)
	joined := ago(time.Hour)
	e.team("session-1", "lead-session", ago(time.Hour), lead+`,{"agentId":"reviewer@session-1","name":"reviewer","backendType":"tmux","tmuxPaneId":"%3","isActive":true,"joinedAt":`+fmt.Sprint(joined.UnixMilli())+`}`)
	got := e.agents(Session{})
	if len(got) != 1 || got[0].Status != "unknown" || !got[0].Stuck {
		t.Fatalf("no transcript an hour after joining: %+v", got)
	}
	put(t, filepath.Join(e.projects, "t-rev.jsonl"), rec(ago(30*time.Second), `,"agentName":"reviewer","teamName":"session-1"`), ago(30*time.Second))
	e.r.scanned = map[string]time.Time{} // skip the rescan pause
	got = e.agents(Session{})
	at := ago(30 * time.Second).Truncate(time.Millisecond)
	if len(got) != 1 || got[0].Status != "busy" || got[0].Stuck || !got[0].LastActivity.Equal(at) {
		t.Fatalf("working: %+v", got)
	}
	if !got[0].Since.Equal(at) {
		t.Fatalf("since is the change from unknown to busy, dated by its activity: %+v", got[0])
	}
}

func TestStuckAfterFiveMinutesOfSilence(t *testing.T) {
	cases := []struct {
		name string
		a    sessionAgent
		want bool
	}{
		{"busy, active a minute ago", sessionAgent{Status: "busy", LastActivity: ptr(ago(time.Minute))}, false},
		{"busy, silent six minutes", sessionAgent{Status: "busy", LastActivity: ptr(ago(6 * time.Minute))}, true},
		{"running, silent six minutes", sessionAgent{Status: "running", LastActivity: ptr(ago(6 * time.Minute))}, true},
		{"running without activity", sessionAgent{Status: "running", Since: ago(time.Hour)}, false},
		{"unknown, joined two minutes ago", sessionAgent{Status: "unknown", Since: ago(2 * time.Minute)}, false},
		{"unknown, joined eleven minutes ago", sessionAgent{Status: "unknown", Since: ago(11 * time.Minute)}, true},
		{"idle long ago", sessionAgent{Status: "idle", LastActivity: ptr(ago(time.Hour))}, false},
		{"done long ago", sessionAgent{Status: "done", LastActivity: ptr(ago(time.Hour))}, false},
	}
	for _, c := range cases {
		if got := stuck(now, c.a); got != c.want {
			t.Errorf("%s: stuck %v, want %v", c.name, got, c.want)
		}
	}
}

// Since is the time of the last status change, not of the last record.
func TestSinceIsTheLastStatusChange(t *testing.T) {
	e := newEnv(t)
	put(t, filepath.Join(e.projects, "t-a.jsonl"), rec(ago(20*time.Minute), `,"agentName":"a","teamName":"session-1"`), ago(20*time.Minute))
	member := func(active bool) string {
		return lead + `,{"agentId":"a@s","name":"a","isActive":` + fmt.Sprint(active) + `,"joinedAt":` + fmt.Sprint(ago(time.Hour).UnixMilli()) + `}`
	}
	e.team("session-1", "lead-session", ago(30*time.Minute), member(true))
	first := e.agents(Session{})
	if len(first) != 1 || first[0].Status != "busy" || !first[0].Since.Equal(ago(20*time.Minute).Truncate(time.Millisecond)) {
		t.Fatalf("first seen: %+v", first)
	}
	// more records while still busy: since stays
	f := filepath.Join(e.projects, "t-a.jsonl")
	put(t, f, rec(ago(20*time.Minute), `,"agentName":"a","teamName":"session-1"`)+rec(ago(2*time.Minute), `,"agentName":"a","teamName":"session-1"`), ago(2*time.Minute))
	if got := e.agents(Session{}); !got[0].Since.Equal(first[0].Since) {
		t.Fatalf("still busy: %+v", got)
	}
	// its turn ends: idle since its last record
	e.team("session-1", "lead-session", ago(time.Minute), member(false))
	if got := e.agents(Session{}); got[0].Status != "idle" || !got[0].Since.Equal(ago(2*time.Minute).Truncate(time.Millisecond)) {
		t.Fatalf("idle: %+v", got)
	}
}

func ptr(t time.Time) *time.Time { return &t }

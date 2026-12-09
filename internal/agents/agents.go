// Package agents finds the subagents and teammates of a session, from the small
// files Claude Code keeps next to its transcripts. Only the fields named here
// are read; message text is never kept. Everything is cached by modification
// time, so a pass over unchanged files costs a stat each.
package agents

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"cc-cockpit/internal/session"
)

const (
	// doneWindow is how long a finished subagent stays listed.
	doneWindow = 10 * time.Minute
	// staleAfter hides a subagent that never finished but has been silent this
	// long: its process is gone, and nothing would ever mark it done.
	staleAfter = 24 * time.Hour
	// teamWindow is how recent a team's config must be for the cwd match.
	teamWindow = 24 * time.Hour
	// tailBytes is how much of a transcript's end is searched for the last timestamp.
	tailBytes = 256 << 10
	// headBytes is how much of a transcript's start is searched for the agent's name.
	headBytes = 256 << 10
	// rescan limits how often a project folder is searched for a teammate's transcript.
	rescan = 10 * time.Second
)

// team is the part of teams/<name>/config.json that is used.
type team struct {
	Name          string   `json:"name"`
	LeadSessionID string   `json:"leadSessionId"`
	Members       []member `json:"members"`
	mod           time.Time
	size          int64
}

type member struct {
	Name      string `json:"name"`
	AgentID   string `json:"agentId"`
	AgentType string `json:"agentType"`
	Model     string `json:"model"`
	IsActive  *bool  `json:"isActive"`
	Cwd       string `json:"cwd"`
	JoinedAt  int64  `json:"joinedAt"` // milliseconds
}

// activeSince tells whether the team's config changed, or a member joined, at
// or after the given time.
func (t *team) activeSince(at time.Time) bool {
	if !t.mod.Before(at) {
		return true
	}
	for _, m := range t.Members {
		if m.JoinedAt > 0 && !time.UnixMilli(m.JoinedAt).Before(at) {
			return true
		}
	}
	return false
}

func (m member) isLead() bool {
	return m.Name == "team-lead" || m.AgentType == "team-lead" || strings.HasPrefix(m.AgentID, "team-lead@")
}

type meta struct {
	AgentType   string `json:"agentType"`
	Description string `json:"description"`
	Finished    bool   `json:"finished"`
}

type metaEntry struct {
	mod  time.Time
	size int64
	val  meta
}

type tailEntry struct {
	mod  time.Time
	size int64
	at   time.Time
}

type ident struct{ agent, team string }

// identEntry is whoWrote's answer for a transcript as it was when read. An
// empty answer is not final: the agentName record may not have been written
// yet, so it holds only until the file changes.
type identEntry struct {
	mod  time.Time
	size int64
	id   ident
}

// Reader keeps the caches. Not safe for concurrent use; the feed calls it from
// one goroutine, between Begin and End.
type Reader struct {
	metas   map[string]*metaEntry
	tails   map[string]*tailEntry
	configs map[string]*team
	idents  map[string]*identEntry // transcript path -> who wrote it
	found   map[string]string      // team + "\x00" + member -> the teammate's transcript
	scanned map[string]time.Time   // project folder + team -> last search
	touched map[string]bool
	teams   []*team
}

// Begin reads the teams once for a pass over all sessions.
func (r *Reader) Begin(teamsDir string) {
	if r.metas == nil {
		r.metas, r.tails, r.configs = map[string]*metaEntry{}, map[string]*tailEntry{}, map[string]*team{}
		r.idents, r.found, r.scanned = map[string]*identEntry{}, map[string]string{}, map[string]time.Time{}
	}
	r.touched = map[string]bool{}
	r.teams = r.teams[:0]
	if teamsDir == "" {
		return
	}
	paths, _ := filepath.Glob(filepath.Join(teamsDir, "*", "config.json"))
	for _, p := range paths {
		info, err := os.Stat(p)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		r.touched[p] = true
		t := r.configs[p]
		if t == nil || !t.mod.Equal(info.ModTime()) || t.size != info.Size() {
			data, err := os.ReadFile(p)
			if err != nil {
				continue
			}
			t = &team{}
			if json.Unmarshal(data, t) != nil {
				delete(r.configs, p)
				continue
			}
			t.mod, t.size = info.ModTime(), info.Size()
			r.configs[p] = t
		}
		r.teams = append(r.teams, t)
	}
}

// End forgets what the pass did not touch.
func (r *Reader) End(now time.Time) {
	for p := range r.metas {
		if !r.touched[p] {
			delete(r.metas, p)
		}
	}
	for p := range r.tails {
		if !r.touched[p] {
			delete(r.tails, p)
		}
	}
	for p := range r.configs {
		if !r.touched[p] {
			delete(r.configs, p)
		}
	}
	for p := range r.idents {
		if !r.touched[p] {
			delete(r.idents, p)
		}
	}
	for k, p := range r.found {
		if !r.touched[p] {
			delete(r.found, k)
		}
	}
	for k, at := range r.scanned {
		if now.Sub(at) > time.Hour {
			delete(r.scanned, k)
		}
	}
}

// Session describes the session a list of agents is wanted for.
type Session struct {
	ID         string
	Cwd        string
	Transcript string          // path of its transcript, "" when unknown
	Started    time.Time       // when its process started, zero when unknown
	SameCwd    int             // how many live sessions share Cwd
	LiveIDs    map[string]bool // IDs of all live sessions
}

// For returns the session's subagents and teammates.
func (r *Reader) For(now time.Time, s Session) []session.Agent {
	var out []session.Agent
	if s.Transcript != "" {
		out = append(out, r.subagents(now, s.Transcript)...)
	}
	if t := r.teamOf(now, s); t != nil {
		out = append(out, r.teammates(now, t, s.Transcript)...)
	}
	rank := func(a session.Agent) int {
		if a.Status == "running" || a.Status == "active" {
			return 0
		}
		return 1
	}
	sort.SliceStable(out, func(i, j int) bool {
		if rank(out[i]) != rank(out[j]) {
			return rank(out[i]) < rank(out[j])
		}
		if !out[i].Since.Equal(out[j].Since) {
			return out[i].Since.Before(out[j].Since)
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// subagents lists <session>/subagents/agent-<id>.meta.json: those not finished,
// and those finished in the last ten minutes.
func (r *Reader) subagents(now time.Time, transcript string) []session.Agent {
	dir := strings.TrimSuffix(transcript, ".jsonl") + string(filepath.Separator) + "subagents"
	paths, _ := filepath.Glob(filepath.Join(dir, "agent-*.meta.json"))
	var out []session.Agent
	for _, p := range paths {
		info, err := os.Stat(p)
		if err != nil || now.Sub(info.ModTime()) > staleAfter {
			continue // nothing in it can be running or just finished
		}
		r.touched[p] = true
		e := r.metas[p]
		if e == nil || !e.mod.Equal(info.ModTime()) || e.size != info.Size() {
			data, err := os.ReadFile(p)
			if err != nil {
				continue
			}
			e = &metaEntry{mod: info.ModTime(), size: info.Size()}
			if json.Unmarshal(data, &e.val) != nil {
				continue
			}
			r.metas[p] = e
		}
		id := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(p), "agent-"), ".meta.json")
		since := r.lastTimestamp(strings.TrimSuffix(p, ".meta.json") + ".jsonl")
		if since.IsZero() {
			since = e.mod
		}
		age := now.Sub(since)
		status := "running"
		if e.val.Finished {
			status = "done"
			if age > doneWindow {
				continue
			}
		} else if age > staleAfter {
			continue
		}
		out = append(out, session.Agent{ID: id, Kind: "subagent", Type: e.val.AgentType,
			Description: e.val.Description, Status: status, Since: since})
	}
	return out
}

// teamOf finds the team a session leads. Normally its leadSessionId is the
// session's ID. After a --continue the team can still name the earlier session
// ID, so as a fallback: the one team (and only if no other live session
// shares the folder) that has a member working in the session's cwd, whose
// config changed in the last 24 hours, that no other live session leads, and
// that is not older than the session's process: its config changed, or a
// member joined, at or after the process started. Without a start time there
// is no fallback. A team of an earlier session in the same folder fails that
// test; a continued session that started before its team passes it.
func (r *Reader) teamOf(now time.Time, s Session) *team {
	for _, t := range r.teams {
		if t.LeadSessionID == s.ID {
			return t
		}
	}
	if s.Cwd == "" || s.SameCwd != 1 || s.Started.IsZero() {
		return nil
	}
	var found *team
	for _, t := range r.teams {
		if now.Sub(t.mod) > teamWindow || s.LiveIDs[t.LeadSessionID] || !t.activeSince(s.Started) {
			continue
		}
		for _, m := range t.Members {
			if m.Cwd == s.Cwd {
				if found != nil {
					return nil // not exactly one: do not guess
				}
				found = t
				break
			}
		}
	}
	return found
}

// teammates lists the team's members other than the lead (the session itself).
func (r *Reader) teammates(now time.Time, t *team, transcript string) []session.Agent {
	var out []session.Agent
	for _, m := range t.Members {
		if m.isLead() {
			continue
		}
		status := "idle"
		if m.IsActive != nil && *m.IsActive {
			status = "active"
		}
		since := r.lastTimestamp(r.teammateTranscript(now, t, m, transcript))
		if since.IsZero() && m.JoinedAt > 0 {
			since = time.UnixMilli(m.JoinedAt)
		}
		if since.IsZero() {
			since = t.mod
		}
		id := m.AgentID
		if id == "" {
			id = m.Name + "@" + t.Name
		}
		out = append(out, session.Agent{ID: id, Kind: "teammate", Type: m.Name, Description: m.Model,
			Status: status, Since: since})
	}
	return out
}

// teammateTranscript finds the transcript a teammate writes, in the lead's
// project folder: its records carry agentName and teamName.
func (r *Reader) teammateTranscript(now time.Time, t *team, m member, leadTranscript string) string {
	if leadTranscript == "" {
		return ""
	}
	key := t.Name + "\x00" + m.Name
	if p, ok := r.found[key]; ok {
		if _, err := os.Stat(p); err == nil {
			r.touched[p] = true
			return p
		}
		delete(r.found, key)
	}
	dir := filepath.Dir(leadTranscript)
	scanKey := dir + "\x00" + key
	if at, ok := r.scanned[scanKey]; ok && now.Sub(at) < rescan {
		return ""
	}
	r.scanned[scanKey] = now
	joined := time.UnixMilli(m.JoinedAt)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	best, bestMod := "", time.Time{}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".jsonl") {
			continue
		}
		p := filepath.Join(dir, e.Name())
		if p == leadTranscript {
			continue
		}
		info, err := e.Info()
		if err != nil || (m.JoinedAt > 0 && info.ModTime().Before(joined)) {
			continue // written to before the teammate joined: not its transcript
		}
		e := r.idents[p]
		if e == nil || !e.mod.Equal(info.ModTime()) || e.size != info.Size() {
			e = &identEntry{mod: info.ModTime(), size: info.Size(), id: whoWrote(p)}
			r.idents[p] = e
		}
		id := e.id
		r.touched[p] = true
		if id.agent == m.Name && id.team == t.Name && info.ModTime().After(bestMod) {
			best, bestMod = p, info.ModTime()
		}
	}
	if best != "" {
		r.found[key] = best
	}
	return best
}

// whoWrote reads the start of a transcript for the agentName and teamName on its records.
func whoWrote(path string) ident {
	h, err := os.Open(path)
	if err != nil {
		return ident{}
	}
	defer h.Close()
	rd := bufio.NewReaderSize(io.LimitReader(h, headBytes), 64<<10)
	for {
		line, err := rd.ReadBytes('\n')
		if bytes.Contains(line, []byte(`"agentName":"`)) {
			var rec struct {
				AgentName string `json:"agentName"`
				TeamName  string `json:"teamName"`
			}
			if json.Unmarshal(line, &rec) == nil && rec.AgentName != "" {
				return ident{rec.AgentName, rec.TeamName}
			}
		}
		if err != nil {
			return ident{}
		}
	}
}

// lastTimestamp is the timestamp of the last record that has one, read from
// the end of the file; zero when there is none. Cached by modification time.
func (r *Reader) lastTimestamp(path string) time.Time {
	if path == "" {
		return time.Time{}
	}
	info, err := os.Stat(path)
	if err != nil {
		return time.Time{}
	}
	r.touched[path] = true
	if e := r.tails[path]; e != nil && e.mod.Equal(info.ModTime()) && e.size == info.Size() {
		return e.at
	}
	at := readTail(path, info.Size())
	r.tails[path] = &tailEntry{mod: info.ModTime(), size: info.Size(), at: at}
	return at
}

func readTail(path string, size int64) time.Time {
	h, err := os.Open(path)
	if err != nil {
		return time.Time{}
	}
	defer h.Close()
	start := max(size-tailBytes, 0)
	buf := make([]byte, size-start)
	if _, err := h.ReadAt(buf, start); err != nil && err != io.EOF {
		return time.Time{}
	}
	lines := bytes.Split(buf, []byte{'\n'})
	if start > 0 && len(lines) > 0 {
		lines = lines[1:] // a partial line
	}
	for i := len(lines) - 1; i >= 0; i-- {
		if !bytes.Contains(lines[i], []byte(`"timestamp"`)) {
			continue
		}
		var rec struct {
			Timestamp time.Time `json:"timestamp"`
		}
		if json.Unmarshal(lines[i], &rec) == nil && !rec.Timestamp.IsZero() {
			return rec.Timestamp
		}
	}
	return time.Time{}
}

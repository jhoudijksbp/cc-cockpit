// Package transcript takes the stats of a session from Claude Code's
// transcript (/root/.claude/projects/<folder>/<sessionId>.jsonl): model,
// effort, branch, Claude's short title, context in use and tokens per model
// (design S1-S3). It also tells where the session is in its turn, for when
// the state file cannot be trusted (see the feed), and which background tasks
// Claude started that have not finished yet.
//
// Only those fields are decoded: a record's message text has no field to land
// in, so it can never reach the feed's response or logs. Files are read
// incrementally, since they grow to megabytes.
package transcript

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Turn states, as far as the transcript tells them.
const (
	TurnBusy    = "busy"    // a prompt or tool result came in, no end yet
	TurnIdle    = "idle"    // the turn ended or was interrupted
	TurnWaiting = "waiting" // Claude asked the user a question (AskUserQuestion, ExitPlanMode)
)

// Usage is a number of tokens by kind.
type Usage struct {
	Input        int64 `json:"input"`
	Output       int64 `json:"output"`
	CacheRead    int64 `json:"cacheRead"`
	CacheWrite5m int64 `json:"cacheWrite5m"`
	CacheWrite1h int64 `json:"cacheWrite1h"`
}

func (u *Usage) add(o Usage) {
	u.Input += o.Input
	u.Output += o.Output
	u.CacheRead += o.CacheRead
	u.CacheWrite5m += o.CacheWrite5m
	u.CacheWrite1h += o.CacheWrite1h
}

// Stats of one session.
type Stats struct {
	Model  string `json:"model,omitempty"`
	Effort string `json:"effort,omitempty"`
	Branch string `json:"branch,omitempty"`
	Title  string `json:"title,omitempty"`
	// CustomTitle is the name the user gave the session with /name; Claude Code
	// writes it as a custom-title record. The last one counts.
	CustomTitle string           `json:"customTitle,omitempty"`
	Context     int64            `json:"context"`
	Usage       map[string]Usage `json:"usage,omitempty"` // per model
	// LastAnswer is when the last answer came; the prompt cache lives from it.
	LastAnswer time.Time `json:"lastAnswer,omitzero"`

	// Turn is one of the Turn* states, "" before the first prompt; TurnSince
	// is when it began. Cwd is the last working directory. Not served: the
	// feed uses them for sessions whose state file is shared.
	Turn      string    `json:"-"`
	TurnSince time.Time `json:"-"`
	Cwd       string    `json:"-"`

	// Tasks holds when each background task that still runs was started,
	// oldest first. Not served: the feed counts them.
	Tasks []time.Time `json:"-"`
}

// record holds only the fields cc-cockpit uses.
type record struct {
	Type        string    `json:"type"`
	Subtype     string    `json:"subtype"`
	Operation   string    `json:"operation"`
	Timestamp   time.Time `json:"timestamp"`
	Cwd         string    `json:"cwd"`
	IsSidechain bool      `json:"isSidechain"`
	IsMeta      bool      `json:"isMeta"`
	// A /compact writes its summary as a user record with these set; it is
	// not a prompt and starts no turn.
	IsCompactSummary          bool   `json:"isCompactSummary"`
	IsVisibleInTranscriptOnly bool   `json:"isVisibleInTranscriptOnly"`
	AITitle                   string `json:"aiTitle"`
	CustomTitle               string `json:"customTitle"`
	Effort                    string `json:"effort"`
	GitBranch                 string `json:"gitBranch"`
	Message                   *struct {
		ID         string    `json:"id"`
		Model      string    `json:"model"`
		StopReason string    `json:"stop_reason"`
		Usage      *rawUsage `json:"usage"`
		// Content stays raw: only its shape is looked at, never kept.
		Content json.RawMessage `json:"content"`
	} `json:"message"`
	// Raw: an object for most tools, a string for some errors.
	ToolUseResult json.RawMessage `json:"toolUseResult"`
	// Set on a compact_boundary record: the context the compaction left.
	CompactMetadata *struct {
		PostTokens int64 `json:"postTokens"`
	} `json:"compactMetadata"`
}

// launch holds the only fields of a tool result that tell a background task:
// started (a shell command's task ID, an agent launched async) or stopped
// (TaskStop).
type launch struct {
	BackgroundTaskID string `json:"backgroundTaskId"`
	Status           string `json:"status"`
	AgentID          string `json:"agentId"`
	StoppedTaskID    string `json:"task_id"`
}

// taskID finds the task named in a task notification. Only the ID is kept.
var taskID = regexp.MustCompile(`<task-id>([A-Za-z0-9_-]{1,64})</task-id>`)

// toolUses holds the names of the tools an answer calls, nothing else.
type toolUses []struct {
	Type string `json:"type"`
	Name string `json:"name"`
}

// asksUser tells whether an answer asks the user something (AskUserQuestion, ExitPlanMode).
// Such an answer rarely shows an open question: Claude Code writes it only once
// the user has answered, right before the reply (seen 2026-12-16, Claude Code
// 2.1.346). While the question is open the transcript looks busy; only the
// state file shows it waiting.
func (u toolUses) asksUser() bool {
	for _, t := range u {
		if t.Type == "tool_use" && (t.Name == "AskUserQuestion" || t.Name == "ExitPlanMode") {
			return true
		}
	}
	return false
}

type rawUsage struct {
	Input         int64 `json:"input_tokens"`
	Output        int64 `json:"output_tokens"`
	CacheRead     int64 `json:"cache_read_input_tokens"`
	CacheCreation int64 `json:"cache_creation_input_tokens"`
	Breakdown     *struct {
		M5 int64 `json:"ephemeral_5m_input_tokens"`
		H1 int64 `json:"ephemeral_1h_input_tokens"`
	} `json:"cache_creation"`
}

func (r rawUsage) usage() Usage {
	u := Usage{Input: r.Input, Output: r.Output, CacheRead: r.CacheRead}
	if r.Breakdown != nil {
		u.CacheWrite5m, u.CacheWrite1h = r.Breakdown.M5, r.Breakdown.H1
	} else {
		u.CacheWrite5m = r.CacheCreation
	}
	return u
}

type answer struct {
	model string
	usage Usage
}

// file is what is known of one transcript so far.
type file struct {
	path    string
	info    os.FileInfo
	offset  int64
	answers map[string]answer    // per message ID, last record wins
	stats   Stats                // everything but Usage and Tasks, made on demand
	tasks   map[string]time.Time // background tasks that run, per task ID
}

// Reader keeps the state of the transcripts it has read. Not safe for
// concurrent use; the feed calls it from one goroutine.
type Reader struct {
	files   map[string]*file   // per session ID
	origins map[string]*origin // per transcript path, for Current
	touched map[string]bool    // origins used since the last Keep
}

// origin is how far a transcript was searched for the session its process
// started with, and what was found ("" while nothing yet).
type origin struct {
	info   os.FileInfo
	offset int64
	id     string
}

// attachment holds the session_id Claude Code puts on attachment records: the
// session the process started with, also in the transcripts /clear starts.
type attachment struct {
	Type      string `json:"type"`
	SessionID string `json:"session_id"`
}

// markers of the only records worth decoding; others are skipped unread.
var markers = [][]byte{[]byte(`"type":"assistant"`), []byte(`"type":"ai-title"`), []byte(`"type":"custom-title"`),
	[]byte(`"type":"user"`), []byte(`"subtype":"turn_duration"`), []byte(`"subtype":"compact_boundary"`), []byte(`<task-id>`)}

// Stats returns the stats of a session, reading what was added to its
// transcript since the last call. ok is false when there is no transcript.
func (r *Reader) Stats(projectsDir, sessionID string) (Stats, bool) {
	if r.files == nil {
		r.files = map[string]*file{}
	}
	f := r.files[sessionID]
	if f == nil || !exists(f.path) {
		matches, _ := filepath.Glob(filepath.Join(projectsDir, "*", sessionID+".jsonl"))
		if len(matches) == 0 {
			delete(r.files, sessionID)
			return Stats{}, false
		}
		f = &file{path: matches[0]}
		r.files[sessionID] = f
	}
	if err := f.read(); err != nil {
		return Stats{}, false
	}
	s := f.stats
	s.Usage = map[string]Usage{}
	for _, a := range f.answers {
		u := s.Usage[a.model]
		u.add(a.usage)
		s.Usage[a.model] = u
	}
	for _, at := range f.tasks {
		s.Tasks = append(s.Tasks, at)
	}
	sort.Slice(s.Tasks, func(i, j int) bool { return s.Tasks[i].Before(s.Tasks[j]) })
	return s, true
}

// Path returns the transcript of a session as far as Stats found it, "" when none.
func (r *Reader) Path(sessionID string) string {
	if f := r.files[sessionID]; f != nil {
		return f.path
	}
	return ""
}

// Keep forgets every session not in ids, and the searches Current did not
// use since the last Keep.
func (r *Reader) Keep(ids map[string]bool) {
	for id := range r.files {
		if !ids[id] {
			delete(r.files, id)
		}
	}
	for p := range r.origins {
		if !r.touched[p] {
			delete(r.origins, p)
		}
	}
	r.touched = nil
}

// Current returns the session a process runs now, given the one it started
// with (the ID its open files tell). /clear starts a new session and a new
// transcript in the same process, but the process keeps the first session's
// folder open, and the state file of a shared PID cannot tell. The new
// transcript names the first session on its attachment records, so the
// newest transcript in the same folder that does is the current session.
// Without one, the session is still the first.
func (r *Reader) Current(projectsDir, startID string) string {
	matches, _ := filepath.Glob(filepath.Join(projectsDir, "*", startID+".jsonl"))
	if len(matches) == 0 {
		return startID
	}
	first, err := os.Stat(matches[0])
	if err != nil {
		return startID
	}
	entries, err := os.ReadDir(filepath.Dir(matches[0]))
	if err != nil {
		return startID
	}
	if r.origins == nil {
		r.origins = map[string]*origin{}
	}
	if r.touched == nil {
		r.touched = map[string]bool{}
	}
	cur, newest := startID, first.ModTime()
	for _, e := range entries {
		name := e.Name()
		id, ok := strings.CutSuffix(name, ".jsonl")
		if !ok || id == startID || e.IsDir() {
			continue
		}
		info, err := e.Info()
		// Started by /clear after the first, so written last.
		if err != nil || info.ModTime().Before(first.ModTime()) {
			continue
		}
		p := filepath.Join(filepath.Dir(matches[0]), name)
		r.touched[p] = true
		if r.originOf(p) == startID && !info.ModTime().Before(newest) {
			cur, newest = id, info.ModTime()
		}
	}
	return cur
}

// originOf searches a transcript, from where it left off, for the session its
// process started with. Once found, the file is not read again.
func (r *Reader) originOf(path string) string {
	o := r.origins[path]
	h, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer h.Close()
	info, err := h.Stat()
	if err != nil {
		return ""
	}
	if o == nil || !os.SameFile(o.info, info) || info.Size() < o.offset {
		o = &origin{}
		r.origins[path] = o
	}
	o.info = info
	if o.id != "" || info.Size() == o.offset {
		return o.id
	}
	if _, err := h.Seek(o.offset, io.SeekStart); err != nil {
		return ""
	}
	buf, err := io.ReadAll(io.LimitReader(h, info.Size()-o.offset))
	if err != nil {
		return ""
	}
	end := bytes.LastIndexByte(buf, '\n')
	if end < 0 {
		return ""
	}
	for _, line := range bytes.Split(buf[:end], []byte{'\n'}) {
		if !bytes.Contains(line, []byte(`"type":"attachment"`)) || !bytes.Contains(line, []byte(`"session_id":"`)) {
			continue
		}
		var a attachment
		if json.Unmarshal(line, &a) == nil && a.Type == "attachment" && a.SessionID != "" {
			o.id = a.SessionID
			break
		}
	}
	o.offset += int64(end + 1)
	return o.id
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

// read takes in the whole lines added since the last read. A file that got
// shorter, or is another file now, is read again from the start.
func (f *file) read() error {
	h, err := os.Open(f.path)
	if err != nil {
		return err
	}
	defer h.Close()
	info, err := h.Stat()
	if err != nil {
		return err
	}
	if f.info == nil || !os.SameFile(f.info, info) || info.Size() < f.offset {
		f.offset, f.answers, f.stats, f.tasks = 0, map[string]answer{}, Stats{}, map[string]time.Time{}
	}
	f.info = info
	if info.Size() == f.offset {
		return nil
	}
	if _, err := h.Seek(f.offset, io.SeekStart); err != nil {
		return err
	}
	buf, err := io.ReadAll(io.LimitReader(h, info.Size()-f.offset))
	if err != nil {
		return err
	}
	end := bytes.LastIndexByte(buf, '\n')
	if end < 0 {
		return nil // no whole line yet
	}
	for _, line := range bytes.Split(buf[:end], []byte{'\n'}) {
		f.take(line)
	}
	f.offset += int64(end + 1)
	return nil
}

func (f *file) take(line []byte) {
	wanted := false
	for _, m := range markers {
		if bytes.Contains(line, m) {
			wanted = true
			break
		}
	}
	if !wanted {
		return
	}
	var rec record
	if json.Unmarshal(line, &rec) != nil {
		return
	}
	if rec.IsSidechain {
		return
	}
	if rec.Cwd != "" {
		f.stats.Cwd = rec.Cwd
	}
	f.background(rec, line)
	switch rec.Type {
	case "system":
		if rec.Subtype == "turn_duration" {
			f.turn(TurnIdle, rec.Timestamp)
		}
		// Until the next answer, else the size from before still counts.
		if c := rec.CompactMetadata; rec.Subtype == "compact_boundary" && c != nil && c.PostTokens > 0 {
			f.stats.Context = c.PostTokens
		}
	case "user":
		if rec.IsMeta || rec.IsCompactSummary || rec.IsVisibleInTranscriptOnly || rec.Message == nil {
			return
		}
		f.turn(userTurn(rec.Message.Content, line), rec.Timestamp)
	case "ai-title":
		if rec.AITitle != "" {
			f.stats.Title = rec.AITitle
		}
	case "custom-title":
		if rec.CustomTitle != "" {
			f.stats.CustomTitle = rec.CustomTitle
		}
	case "assistant":
		if rec.Effort != "" {
			f.stats.Effort = rec.Effort
		}
		if rec.GitBranch != "" {
			f.stats.Branch = rec.GitBranch
		}
		m := rec.Message
		if m == nil {
			return
		}
		// An answer means a turn runs, also one a slash command started
		// without a prompt record; a question to the user makes it wait, for
		// the moment until its reply is read (see asksUser). An
		// answer that ends with end_turn ends the turn: Claude Code does not
		// always write turn_duration (about one in ten turns of a long
		// session), and without this the session would stay busy for good.
		var uses toolUses
		asks := json.Unmarshal(m.Content, &uses) == nil && uses.asksUser()
		switch {
		case asks:
			f.turn(TurnWaiting, rec.Timestamp)
		case m.StopReason == "end_turn":
			f.turn(TurnIdle, rec.Timestamp)
		default:
			if f.stats.Turn == "" || f.stats.Turn == TurnIdle {
				f.turn(TurnBusy, rec.Timestamp)
			}
		}
		if m.Usage == nil {
			return
		}
		u := m.Usage.usage()
		// A synthetic record (an API error) is no answer: its usage is zero.
		if m.Model != "" && m.Model != "<synthetic>" {
			f.stats.Model = m.Model
			f.stats.LastAnswer = rec.Timestamp
			f.stats.Context = u.Input + u.CacheRead + u.CacheWrite5m + u.CacheWrite1h
			if m.ID != "" {
				f.answers[m.ID] = answer{model: m.Model, usage: u}
			}
		}
	}
}

// background keeps track of the background tasks Claude started. A task starts
// with the tool result that launched it and ends when its notification reaches
// Claude: delivered as a prompt or attachment, or taken from the queue. Not on
// enqueue: between that and the delivery the state file still says idle, and
// the session would flash "your turn". TaskStop ends a task too.
func (f *file) background(rec record, line []byte) {
	switch {
	case rec.Type == "user" && len(rec.ToolUseResult) > 0 && rec.ToolUseResult[0] == '{':
		var l launch
		if json.Unmarshal(rec.ToolUseResult, &l) != nil {
			return
		}
		if l.BackgroundTaskID != "" {
			f.tasks[l.BackgroundTaskID] = rec.Timestamp
		}
		if l.Status == "async_launched" && l.AgentID != "" {
			f.tasks[l.AgentID] = rec.Timestamp
		}
		if l.StoppedTaskID != "" {
			delete(f.tasks, l.StoppedTaskID)
		}
	case rec.Type == "user", rec.Type == "attachment",
		rec.Type == "queue-operation" && rec.Operation != "enqueue":
		if !bytes.Contains(line, []byte(`<task-id>`)) {
			return
		}
		for _, m := range taskID.FindAllSubmatch(line, -1) {
			delete(f.tasks, string(m[1]))
		}
	}
}

// turn records a new turn state; the time only changes with the state.
func (f *file) turn(state string, at time.Time) {
	if state == "" || state == f.stats.Turn {
		return
	}
	f.stats.Turn, f.stats.TurnSince = state, at
}

// userTurn tells what a user record does to the turn: a prompt or a tool
// result keeps Claude busy, an interruption ends the turn, and a slash
// command's echo changes nothing ("").
func userTurn(content json.RawMessage, line []byte) string {
	c := bytes.TrimSpace(content)
	if len(c) > 0 && c[0] == '"' {
		for _, p := range []string{`"<command-name>`, `"<command-message>`, `"<local-command`} {
			if bytes.HasPrefix(c, []byte(p)) {
				return ""
			}
		}
		return TurnBusy
	}
	if bytes.Contains(line, []byte(`"type":"tool_result"`)) {
		return TurnBusy
	}
	if bytes.Contains(c, []byte(`[Request interrupted by user`)) {
		return TurnIdle
	}
	return TurnBusy
}

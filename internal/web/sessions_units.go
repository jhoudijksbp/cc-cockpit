package web

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"cc-cockpit/internal/ghostty"
	"cc-cockpit/internal/history"
	"cc-cockpit/internal/hub"
	"cc-cockpit/internal/jump"
	"cc-cockpit/internal/launches"
	"cc-cockpit/internal/presets"
	"cc-cockpit/internal/session"
	"cc-cockpit/internal/units"
)

// Limits of a launch typed into a shell, as in the helper.
const (
	maxFolders = 8
	maxFlags   = 20
	// MaxPrompt is the longest first prompt, in characters.
	MaxPrompt = 4000
	// NewSessionBody is the largest /sessions/new body: a 4000-character
	// prompt, up to 4 bytes per character.
	NewSessionBody = 32 << 10
	// PromptMaxAge is how long a prompt file the shell never read stays.
	PromptMaxAge = 24 * time.Hour
	// launchRetry is how long a session whose launcher was not found is left alone.
	launchRetry = 10 * time.Minute
)

// flagRe is a claude-docker flag: --name or --name=value.
var flagRe = regexp.MustCompile(`^--?[A-Za-z0-9][A-Za-z0-9-]*(=[A-Za-z0-9._/@:+~-]+)?$`)

// unitExt is the state of the unit features that Server carries.
type unitExt struct {
	storeMu sync.Mutex
	store   *units.Store

	launchMu sync.Mutex
	launch   map[string]procLaunch // session ID -> launcher found for its current process
	tried    map[string]time.Time  // procKey -> last lookup

	sync syncState
}

// unitStore is the one Store of the units folder (writes are serialised in
// it), made again when the folder or template in the config changes.
func (s *Server) unitStore() *units.Store {
	s.ext.storeMu.Lock()
	defer s.ext.storeMu.Unlock()
	if st := s.ext.store; st == nil || st.Dir != s.cfg.UnitsDir || st.Template != s.cfg.UnitTemplate || st.StatePath != s.cfg.UnitState {
		s.ext.store = units.NewStore(s.cfg.UnitsDir, s.cfg.UnitTemplate)
		s.ext.store.StatePath = s.cfg.UnitState
	}
	return s.ext.store
}

// MigrateUnits moves the runtime keys of the unit files into the unit state
// (see units.Store.Migrate), then each legacy <slug>.md into <slug>/index.md
// (units.Store.MigrateFolders) and the frontmatter links to the page
// (units.Store.MigrateLinks), and logs what it did. It runs at start and after
// a sync, which may have brought unit files from elsewhere.
func (s *Server) MigrateUnits() {
	if s.cfg.UnitsDir == "" {
		return
	}
	n, err := s.unitStore().Migrate()
	if err != nil {
		fmt.Fprintln(os.Stderr, "cockpit: could not move the session state out of the unit files:", err)
	}
	if n > 0 {
		fmt.Fprintf(os.Stderr, "cockpit: moved the session state of %d unit files to %s\n", n, s.cfg.UnitState)
	}
	n, err = s.unitStore().MigrateFolders()
	if err != nil {
		fmt.Fprintln(os.Stderr, "cockpit: could not move unit files into folders:", err)
	}
	if n > 0 {
		fmt.Fprintf(os.Stderr, "cockpit: moved %d unit files into folders (<slug>/index.md)\n", n)
	}
	n, err = s.unitStore().MigrateLinks()
	if err != nil {
		fmt.Fprintln(os.Stderr, "cockpit: could not move the links of the unit files:", err)
	}
	if n > 0 {
		fmt.Fprintf(os.Stderr, "cockpit: moved the links of %d unit files to ## References on their page\n", n)
	}
}

// unitInput is what a unit write needs to know about the feed.
func unitInput(snap session.Snapshot, feedErr error) units.Input {
	in := units.Input{FeedOK: feedErr == nil}
	if feedErr == nil {
		for _, x := range snap.Sessions {
			repo, _ := session.Place(x.Cwd)
			in.Live = append(in.Live, units.Live{ID: x.ID, Repo: repo, Status: x.Status, Since: x.Since})
		}
	}
	return in
}

// rekey tells the history (and Config.Rekey) which keys became unit files.
func (s *Server) rekey(rks []units.Rekey) {
	if len(rks) == 0 {
		return
	}
	if s.cfg.History != nil {
		m := map[string]string{}
		for _, r := range rks {
			m[r.From] = r.To
		}
		s.cfg.History.Rekey(m)
	}
	if s.cfg.Rekey != nil {
		s.cfg.Rekey(rks)
	}
}

// registerSessionsUnits adds the routes of the unit features: resume, the
// session routes of the /cu:update command and "Sync now".
func (s *Server) registerSessionsUnits() {
	s.mux.HandleFunc("/sessions/resume", s.api(http.MethodPost, s.resume))
	s.mux.HandleFunc("/sync/now", s.api(http.MethodPost, s.syncNow))
	s.mux.HandleFunc("/fs", s.api(http.MethodGet, s.fsList))
	s.mux.HandleFunc("/session/tasks", s.sessionAPI(http.MethodGet, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, s.sessionTasks(r.URL.Query().Get("id")))
	}))
	for route, limit := range units.SessionRoutes {
		route, limit := route, limit
		if route == "/session/page/edit" {
			s.mux.HandleFunc(route, s.sessionAPI(http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
				var body map[string]any
				if !decodeMax(w, r, &body, limit) {
					return
				}
				if body == nil {
					fail(w, http.StatusBadRequest, "bad request")
					return
				}
				writeJSON(w, http.StatusOK, s.pageEdit(body))
			}))
			continue
		}
		s.mux.HandleFunc(route, s.sessionAPI(http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
			var body map[string]any
			if !decodeMax(w, r, &body, limit) {
				return
			}
			if body == nil {
				fail(w, http.StatusBadRequest, "bad request")
				return
			}
			writeJSON(w, http.StatusOK, s.sessionWrite(route, body))
		}))
	}
}

// sessionHost lets a session route be reached as host.docker.internal: the
// Claude session runs in a container, the server on the Mac.
func (s *Server) sessionHost(r *http.Request) bool {
	if r.URL.Path != "/session/tasks" && !strings.HasPrefix(r.URL.Path, "/session/tasks/") &&
		r.URL.Path != "/session/context" && r.URL.Path != "/session/page/edit" &&
		r.URL.Path != "/session/units" && r.URL.Path != "/session/assign" {
		return false
	}
	return strings.ToLower(r.Host) == "host.docker.internal:"+fmt.Sprint(s.cfg.Port)
}

// sessionAPI wraps a route of the /cu:update command: no Origin at all (a
// browser always sends one, so no web page can call it) and, like every
// route, a local Host. The session must be live in the feed.
func (s *Server) sessionAPI(method string, h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, has := r.Header["Origin"]; has {
			fail(w, http.StatusForbidden, "forbidden")
			return
		}
		if s.cfg.UnitsDir == "" {
			http.NotFound(w, r)
			return
		}
		if r.Method != method {
			w.Header().Set("Allow", method)
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		h(w, r)
	}
}

func taskView(t units.Task) UnitTask {
	ut := UnitTask{Text: t.Text, Owner: t.Owner, Waiting: t.Waiting, Line: t.Line, Raw: t.Raw, Sessions: []string{}}
	if t.Due != "" {
		d := t.Due
		ut.Due = &d
	}
	return ut
}

// sessionTasks is GET /session/tasks: the unit of a live session and its open tasks.
func (s *Server) sessionTasks(sid string) map[string]any {
	reject := func(reason string) map[string]any { return map[string]any{"ok": false, "reason": reason} }
	if sid == "" {
		return reject("'id' is missing: pass the session ID ($CLAUDE_CODE_SESSION_ID)")
	}
	snap, err := s.cfg.Fetch()
	if err != nil {
		return reject("the session feed is unreachable")
	}
	us, _, err := s.unitStore().Load()
	if err != nil {
		return reject("could not read the unit files: " + err.Error())
	}
	slug, err := units.SessionUnit(units.Compute(us, unitInput(snap, nil).Live), sid)
	if err != nil {
		return reject(err.Error())
	}
	for _, u := range us {
		if u.Slug != slug {
			continue
		}
		tasks := []UnitTask{}
		for _, t := range u.Tasks {
			tasks = append(tasks, taskView(t))
		}
		return map[string]any{"ok": true, "unit": u.Name, "slug": slug, "tasks": tasks}
	}
	return reject("this session is not in a context unit yet: assign it on the cockpit page first")
}

// sessionWrite is POST /session/tasks/add|done|update; it answers like the GET afterwards.
func (s *Server) sessionWrite(route string, body map[string]any) map[string]any {
	snap, ferr := s.cfg.Fetch()
	if _, err := s.unitStore().Apply(route, body, unitInput(snap, ferr)); err != nil {
		return map[string]any{"ok": false, "reason": err.Error()}
	}
	id, _ := body["id"].(string)
	return s.sessionTasks(id)
}

// pageEdit is POST /session/page/edit: the approved changes to the page of the
// session's unit. The answer is the new page.
func (s *Server) pageEdit(body map[string]any) map[string]any {
	snap, ferr := s.cfg.Fetch()
	var page string
	req := map[string]any{"id": body["id"], "edits": body["edits"], "out": &page}
	if _, err := s.unitStore().Apply("/session/page/edit", req, unitInput(snap, ferr)); err != nil {
		return map[string]any{"ok": false, "reason": err.Error()}
	}
	return map[string]any{"ok": true, "page": page, "bytes": len(page)}
}

// --- history: observing and the "recent" list of a group

// RecentSession is an ended session of a unit that can be resumed.
type RecentSession struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	EndedAt   string `json:"endedAt"`
	Task      string `json:"task"`
	Resumable bool   `json:"resumable"`
	// Confirmed: the feed saw it end for certain, so it may be resumed at once.
	Confirmed bool `json:"confirmed"`
	// Launch is how it was started (folders with ~), for the Resume form; nil when unknown.
	Launch *LaunchView `json:"launch"`
	// Cache says what resuming costs; nil when unknown.
	Cache *CacheView `json:"cache"`
}

// CacheView is the prompt cache of an ended session: when it runs or ran out,
// and what loading the context again costs. Large: as big as the mark warns for.
type CacheView struct {
	At      time.Time `json:"at"`
	Context int64     `json:"context"`
	Large   bool      `json:"large"`
	Cost    *float64  `json:"cost"` // null without a price
}

func (s *Server) cacheView(c *history.Cache) *CacheView {
	if c == nil {
		return nil
	}
	return &CacheView{At: c.Expires().UTC(), Context: c.Context, Large: c.Context >= coldContext, Cost: s.reloadCost(*c)}
}

// LaunchView is a launch as the page shows it: folders with ~, and flags.
type LaunchView struct {
	Folders []string `json:"folders"`
	Flags   []string `json:"flags"`
}

func (s *Server) launchView(l *history.Launch) *LaunchView {
	if l == nil || len(l.Folders) == 0 {
		return nil
	}
	return &LaunchView{Folders: s.tildes(l.Folders), Flags: orEmpty(append([]string{}, l.Flags...))}
}

// liveLaunch is how the launcher of a live session was started, when known.
func (s *Server) liveLaunch(id string) *LaunchView {
	if l := s.knownLaunch(id); l != nil {
		return s.launchView(l)
	}
	if s.cfg.History != nil {
		if e, ok := s.cfg.History.Get(id); ok {
			return s.launchView(e.Launch)
		}
	}
	return nil
}

// observe remembers the live sessions with their groups (also those of parked
// units), when the feed works.
func (s *Server) observe(res units.Result, views map[string]SessionView, caches map[string]*history.Cache) {
	if s.cfg.History == nil {
		return
	}
	var seen []history.Seen
	for _, gs := range [][]units.Group{res.Groups, res.Parked} {
		for _, g := range gs {
			if g.Key == units.Ambiguous {
				continue
			}
			for _, id := range g.Sessions {
				v := views[id]
				seen = append(seen, history.Seen{ID: id, Title: v.Title, Unit: g.Key, Repo: v.Repo, Worktree: v.Worktree, Launch: s.knownLaunch(id), Cache: caches[id]})
			}
		}
	}
	s.cfg.History.Observe(seen)
}

func (s *Server) knownLaunch(id string) *history.Launch {
	s.ext.launchMu.Lock()
	defer s.ext.launchMu.Unlock()
	return s.ext.launch[id].launch
}

// procLaunch is the launcher found for one process of a session.
type procLaunch struct {
	proc   string // procKey
	launch *history.Launch
}

// procKey names the process a session runs in: a resumed session keeps its
// ID but runs in a new process (and container), with its own launch.
func procKey(x session.Session) string {
	return fmt.Sprintf("%s/%d/%s", x.ContainerID, x.PID, x.ProcStart)
}

// recent lists the ended sessions of a group, newest first.
func (s *Server) recent(g units.Group, u *units.Unit, live map[string]bool, resolve func(history.Entry, *units.Unit) *history.Launch) []RecentSession {
	out := []RecentSession{}
	if s.cfg.History == nil || g.Key == units.Ambiguous {
		return out
	}
	open := map[string]bool{}
	if u != nil {
		for _, t := range u.Tasks {
			open[t.Text] = true
		}
	}
	for _, e := range s.cfg.History.EndedIn(g.Key, live) {
		task := ""
		if u != nil && open[u.TaskSessions[e.ID]] {
			task = u.TaskSessions[e.ID]
		}
		title := e.Entry.Title
		if title == "" {
			title = e.ID
		}
		l := resolve(e.Entry, u)
		out = append(out, RecentSession{ID: e.ID, Title: title, EndedAt: e.Entry.LastSeen, Task: task, Resumable: l != nil, Confirmed: s.cfg.History.Confirmed(e.ID), Launch: s.launchView(l), Cache: s.cacheView(e.Entry.Cache)})
	}
	return out
}

// resumeResolver returns how to resume an entry: the launcher it was seen
// with, else a launch of its unit whose main folder is the session's repo
// (the best guess of how it ran): the unit's old `launch` key, or one of its
// presets. The presets file is read at most once.
func (s *Server) resumeResolver() func(history.Entry, *units.Unit) *history.Launch {
	var f *presets.File
	return func(e history.Entry, u *units.Unit) *history.Launch {
		if e.Launch != nil {
			return e.Launch
		}
		if u == nil || e.Repo == "" || e.Worktree != "" {
			return nil
		}
		if l := u.Launch; l != nil && filepath.Base(l.Folders[0]) == e.Repo {
			return &history.Launch{Folders: l.Folders, Flags: l.Flags}
		}
		if len(u.Presets) == 0 {
			return nil
		}
		if f == nil {
			pf := s.loadFile()
			f = &pf
		}
		for _, name := range u.Presets {
			for _, p := range f.Presets {
				if p.Name != name && p.Label() != name {
					continue
				}
				if filepath.Base(filepath.Clean(p.Folder)) == e.Repo {
					return launchOf(p.Folder, s.expandAll(p.Options))
				}
			}
		}
		return nil
	}
}

// endedIDs are the sessions whose end the feed confirmed.
func endedIDs(snap session.Snapshot) []string {
	ids := make([]string, 0, len(snap.Ended))
	for _, e := range snap.Ended {
		ids = append(ids, e.ID)
	}
	return ids
}

// launchOf is a folder and options (flags and extra folders) as a Launch.
func launchOf(folder string, options []string) *history.Launch {
	l := &history.Launch{Flags: []string{}, Folders: []string{folder}}
	for _, o := range options {
		if strings.HasPrefix(o, "-") {
			l.Flags = append(l.Flags, o)
		} else {
			l.Folders = append(l.Folders, o)
		}
	}
	return l
}

// Observe is one history pass without a page asking for /state: it finds the
// launchers of new sessions, hands names and units to the sessions of tabs
// the server opened, and remembers every live session. It does nothing
// without a units folder and a history, or when the feed is down.
func (s *Server) Observe() {
	if s.cfg.History == nil || s.cfg.UnitsDir == "" {
		return
	}
	snap, err := s.cfg.Fetch()
	if err != nil {
		return
	}
	s.resolvePending(snap)
	s.lookupLaunches(snap)
	s.build(snap, nil)
}

// lookupLaunches finds how the launcher of each live session was started,
// once per process of the session (and again after launchRetry when it was
// not found), by the terminal the session runs on. A resume keeps the session
// ID, so a new process is looked up again and its launch replaces the one in
// the history (through observe): the page shows what the session runs with
// now, not what its first process ran with.
func (s *Server) lookupLaunches(snap session.Snapshot) {
	now := s.cfg.Now()
	s.ext.launchMu.Lock()
	if s.ext.launch == nil {
		s.ext.launch, s.ext.tried = map[string]procLaunch{}, map[string]time.Time{}
	}
	live := map[string]string{} // session ID -> procKey
	liveProcs := map[string]bool{}
	var need []session.Session
	for _, x := range snap.Sessions {
		if x.ID == "" {
			continue
		}
		key := procKey(x)
		live[x.ID], liveProcs[key] = key, true
		if s.ext.launch[x.ID].proc == key || (x.ContainerID == "" && s.cfg.LaunchOf == nil) {
			continue
		}
		if t, ok := s.ext.tried[key]; ok && now.Sub(t) < launchRetry {
			continue
		}
		s.ext.tried[key] = now
		need = append(need, x)
	}
	for id, pl := range s.ext.launch {
		if live[id] != pl.proc { // ended, or runs in another process now
			delete(s.ext.launch, id)
		}
	}
	for k := range s.ext.tried {
		if !liveProcs[k] {
			delete(s.ext.tried, k)
		}
	}
	s.ext.launchMu.Unlock()
	if len(need) == 0 {
		return
	}
	var running []launches.Launch
	if s.cfg.LaunchOf == nil && s.cfg.Runner != nil {
		launcher := s.cfg.Launcher
		if launcher == "" {
			launcher = launches.Launcher
		}
		running, _ = launches.Running(s.cfg.Runner, launcher, s.cfg.Home)
	}
	for _, x := range need {
		var l *history.Launch
		if s.cfg.LaunchOf != nil {
			l = s.cfg.LaunchOf(x)
		} else {
			l = s.launchByTTY(x, running)
		}
		if l == nil {
			continue
		}
		if _, _, err := s.checkLaunch(l); err != nil {
			continue
		}
		s.ext.launchMu.Lock()
		s.ext.launch[x.ID] = procLaunch{proc: procKey(x), launch: l}
		s.ext.launchMu.Unlock()
	}
}

// launchByTTY matches a session to a running launcher by the terminal of its
// container: the tmux pane's tty, or the Ghostty tab's.
func (s *Server) launchByTTY(x session.Session, running []launches.Launch) *history.Launch {
	if s.cfg.Runner == nil || x.ContainerID == "" || len(running) == 0 {
		return nil
	}
	tty := ""
	if s.terminal() == "ghostty" {
		tty, _ = s.ttyOf(x.ContainerID)
	} else if p, err := jump.Find(s.cfg.Runner, x.ContainerID, s.cfg.Now()); err == nil {
		tty, _ = ghostty.NormaliseTTY(p.TTY)
	}
	if tty == "" {
		return nil
	}
	for _, l := range running {
		if l.TTY == tty {
			return launchOf(l.Folder, l.Options)
		}
	}
	return nil
}

// --- launch checks, prompts

// roots are the folders a session may start in: home first, then ExtraRoots.
func (s *Server) roots() []string {
	home := s.cfg.Home
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	if home == "" {
		return nil
	}
	var out []string
	for _, r := range append([]string{home}, s.cfg.ExtraRoots...) {
		if r == "" || !filepath.IsAbs(r) {
			continue
		}
		if real, err := filepath.EvalSymlinks(r); err == nil {
			r = real
		}
		if r = filepath.Clean(r); !contains(out, r) {
			out = append(out, r)
		}
	}
	return out
}

// checkLaunch validates a launch like the helper's _check_folders: 1 to 8
// existing folders inside the home folder (symlinks followed) and flags that
// look like --name or --name=value.
func (s *Server) checkLaunch(l *history.Launch) (folders, flags []string, err error) {
	if len(l.Folders) < 1 || len(l.Folders) > maxFolders {
		return nil, nil, fmt.Errorf("give 1 to %d folders", maxFolders)
	}
	if len(l.Flags) > maxFlags {
		return nil, nil, fmt.Errorf("at most %d flags", maxFlags)
	}
	for _, f := range l.Flags {
		if !flagRe.MatchString(f) {
			return nil, nil, errors.New("a flag looks like --name or --name=value")
		}
	}
	for _, f := range l.Folders {
		real, _, err := s.checkFolder(f)
		if err != nil {
			return nil, nil, err
		}
		if !contains(folders, real) {
			folders = append(folders, real)
		}
	}
	return folders, append([]string{}, l.Flags...), nil
}

// Why a folder was refused (GET /fs answers it as "code").
const (
	folderInvalid = "invalid"
	folderMissing = "missing"
	folderNotDir  = "notdir"
	folderOutside = "outside"
)

// checkFolder resolves one folder of a launch: absolute or ~/..., existing, a
// folder, inside the roots once symlinks are followed. It returns the
// resolved path, or the reason with a code.
func (s *Server) checkFolder(f string) (real, code string, err error) {
	if f == "" || len(f) > 1024 || strings.ContainsFunc(f, func(r rune) bool { return r < 32 || r == 127 }) {
		return "", folderInvalid, errors.New("the folder is missing or invalid")
	}
	f = s.expand(f)
	if !filepath.IsAbs(f) {
		return "", folderInvalid, errors.New("the folder must be an absolute path or start with ~/")
	}
	real, err = filepath.EvalSymlinks(f)
	if err != nil {
		return "", folderMissing, errors.New("that folder does not exist")
	}
	if fi, err := os.Stat(real); err != nil || !fi.IsDir() {
		return "", folderNotDir, errors.New("that is not a folder")
	}
	roots := s.roots()
	inside := false
	for _, r := range roots {
		inside = inside || real == r || strings.HasPrefix(real, r+string(filepath.Separator))
	}
	if !inside {
		return "", folderOutside, fmt.Errorf("the folder must be inside %s", strings.Join(roots, " or "))
	}
	return real, "", nil
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

// checkPrompt is the optional first prompt: free text typed into a shell, so
// strict. Newlines become spaces.
func checkPrompt(v string) (string, error) {
	if utf8.RuneCountInString(v) > MaxPrompt {
		return "", fmt.Errorf("the prompt can be at most %d characters", MaxPrompt)
	}
	for _, r := range v {
		if (unicode.Is(unicode.Cc, r) && r != '\n') || unicode.Is(unicode.Zl, r) || unicode.Is(unicode.Zp, r) || r == utf8.RuneError {
			return "", errors.New("the prompt must not contain control characters")
		}
	}
	return strings.TrimSpace(strings.ReplaceAll(v, "\n", " ")), nil
}

func shQuote(s string) string {
	if s != "" && strings.Trim(s, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789@%+=:,./-_") == "" {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func (s *Server) promptDir() string {
	if s.cfg.PromptDir != "" {
		return s.cfg.PromptDir
	}
	return filepath.Join(os.TempDir(), "cc-cockpit-prompts")
}

// promptTail is what follows the command for a first prompt: everything after
// `--` is for Claude itself, and the prompt is one argument. Ghostty types the
// line into the new tab before the shell reads it, and macOS cuts such a line
// at 1024 bytes, so the prompt is not in the line: it is written to a private
// file that the shell reads and removes (which also keeps it out of the shell
// history). file is that file, for removal when no tab opens.
func (s *Server) promptTail(prompt string) (tail, file string, err error) {
	dir := s.promptDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", "", fmt.Errorf("could not save the prompt for the new tab: %w", err)
	}
	s.SweepPrompts()
	f, err := os.CreateTemp(dir, "prompt-*.txt") // mode 0600
	if err != nil {
		return "", "", fmt.Errorf("could not save the prompt for the new tab: %w", err)
	}
	_, werr := f.WriteString(prompt)
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		_ = os.Remove(f.Name())
		return "", "", fmt.Errorf("could not save the prompt for the new tab: %w", werr)
	}
	q := shQuote(f.Name())
	return `-- "$(cat ` + q + `; rm -f ` + q + `)"`, f.Name(), nil
}

// SweepPrompts removes prompt files a tab never read (Ghostty closed, shell
// failed). Run it at start-up; it also runs before each new prompt file.
func (s *Server) SweepPrompts() {
	files, _ := filepath.Glob(filepath.Join(s.promptDir(), "prompt-*.txt"))
	for _, f := range files {
		if fi, err := os.Stat(f); err == nil && time.Since(fi.ModTime()) > PromptMaxAge {
			_ = os.Remove(f)
		}
	}
}

// --- opening a session

// liveBefore is the sessions that run now: a start's name or unit goes to the
// first session that is not among them.
func (s *Server) liveBefore() map[string]bool {
	before := map[string]bool{}
	if snap, err := s.cfg.Fetch(); err == nil {
		for _, x := range snap.Sessions {
			before[x.ID] = true
		}
	}
	return before
}

// openSession opens the terminal for the preset and types the command (and
// tail) there. window names the tmux window.
func (s *Server) openSession(p presets.Preset, window, tail string) (where, pane, tty string, err error) {
	if s.terminal() == "ghostty" {
		tty, err = ghostty.OpenTab(s.cfg.Runner, p.Folder, hub.CommandTail(p, tail))
		return "a new Ghostty tab", "", tty, err
	}
	pane, err = hub.LaunchTail(s.cfg.Runner, p, window, tail)
	return "tmux window " + window, pane, "", err
}

// addPending waits for the session of a start: it gets the name and goes to
// the unit (linked to the task) once it shows up in the pane or on the tty.
func (s *Server) addPending(pane, tty, name, unit, task, folder string, before map[string]bool) {
	repo := ""
	if folder != "" {
		repo, _ = session.Place(filepath.Clean(s.expand(folder)))
	}
	s.mu.Lock()
	s.pending = append(s.pending, pendingName{pane: pane, tty: tty, name: name, unit: unit, task: task, repo: repo, since: s.cfg.Now(), before: before})
	s.mu.Unlock()
}

// --- resume

// resume is POST /sessions/resume {id, folders?, flags?}: open a terminal that
// resumes an ended session (`claude --resume <id>`) with the folders and flags
// it was started with, or with the given ones (to restart it with more
// permissions, say). It goes back to the unit it was last seen in, with its task.
func (s *Server) resume(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID      string   `json:"id"`
		Folders []string `json:"folders"`
		Flags   []string `json:"flags"`
		Restart bool     `json:"restart"` // the user quit it to restart it: no wait after it left the feed
	}
	if !decode(w, r, &req) {
		return
	}
	if s.cfg.UnitsDir == "" || s.cfg.History == nil {
		http.NotFound(w, r)
		return
	}
	no := func(reason string) {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "reason": reason})
	}
	if req.ID == "" {
		fail(w, http.StatusBadRequest, "id is required")
		return
	}
	if s.cfg.Runner == nil {
		fail(w, http.StatusInternalServerError, errNoRunner.Error())
		return
	}
	snap, ferr := s.cfg.Fetch()
	if ferr != nil {
		no("the feed is unreachable, so I can't tell whether this session still runs")
		return
	}
	for _, x := range snap.Sessions {
		if x.ID == req.ID {
			no("this session is still running; click it to go to its tab")
			return
		}
	}
	s.cfg.History.Confirm(endedIDs(snap))
	entry, why := s.cfg.History.StartResume(req.ID, req.Restart)
	if why != "" {
		no(why)
		return
	}
	us, _, _ := s.unitStore().Load()
	var u *units.Unit
	for i := range us {
		if us[i].Slug == entry.Unit {
			u = &us[i]
		}
	}
	var l *history.Launch
	known := s.resumeResolver()(entry, u)
	if req.Folders != nil || req.Flags != nil {
		// Every folder may change, the first too: Claude Code finds a conversation
		// by its ID in any project folder of the shared ~/.claude.
		l = &history.Launch{Folders: req.Folders, Flags: orEmpty(req.Flags)}
	} else {
		l = known
	}
	if l == nil {
		no("I don't know which folders this session was started in; start it from a terminal with: claude-docker <folders> -- --resume " + req.ID)
		return
	}
	folders, flags, err := s.checkLaunch(l)
	if err != nil {
		no(err.Error())
		return
	}
	f := s.loadFile()
	p := presets.Preset{Folder: folders[0], Options: append(flags, folders[1:]...)}
	for _, x := range f.Presets { // the env lines of the preset it was started from go with it
		if filepath.Clean(s.expand(x.Folder)) == p.Folder && sameWords(s.expandAll(x.Options), p.Options) {
			p.Env = x.Env
			break
		}
	}
	if p.Env == nil {
		p.Env = starEnv(f.Env)
	}
	slug, task := "", ""
	if u != nil && u.Status == "active" {
		slug = u.Slug
		open := map[string]bool{}
		for _, t := range u.Tasks {
			open[t.Text] = true
		}
		if open[u.TaskSessions[req.ID]] {
			task = u.TaskSessions[req.ID]
		}
	}
	before := s.liveBefore()
	where, pane, tty, err := s.openSession(p, label(p.Folder, s.tildes(p.Options)), "-- --resume "+req.ID)
	if err != nil {
		no(err.Error())
		return
	}
	s.cfg.History.MarkResumed(req.ID, &history.Launch{Folders: folders, Flags: orEmpty(flags)})
	if slug != "" {
		if pane == "" && tty == "" {
			where += " (Ghostty did not say which terminal, so the session cannot be assigned to its unit)"
		} else {
			s.addPending(pane, tty, "", slug, task, p.Folder, before)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "where": where, "state": s.build(snap, nil)})
}

// claim puts the session of a start into its unit and links its task.
func (s *Server) claim(p pendingName, sid string) error {
	return s.unitStore().Claim(p.unit, sid, p.task)
}

// --- presets of a unit

// UnitPresets is what the New session dialog shows for a unit: the unit's own
// presets first, in its order, then the others, and the unit's `launch` (the
// last start from the page, or an old hand-written key) as a suggestion. A
// preset that starts exactly that launch goes first among the unit's presets
// instead, so the dialog selects it. Repos are the unit's repos (of an auto
// group: its repo), for a default when the unit has neither.
type UnitPresets struct {
	Key     string          `json:"key"`
	Presets []PresetView    `json:"presets"`
	Other   []PresetView    `json:"other"`
	Launch  *SuggestionView `json:"launch"`
	Repos   []string        `json:"repos"`
}

func (s *Server) presetView(p presets.Preset) PresetView {
	env := p.Env
	if env == nil {
		env = []string{}
	}
	return PresetView{Line: p.Line, Raw: p.Raw, Name: p.Name, Label: p.Label(), Folder: s.tilde(p.Folder), Options: s.tildes(p.Options), Env: env}
}

// unitOf is the unit with this key (slug), nil for a group without a file.
func (s *Server) unitOf(key string) *units.Unit {
	if s.cfg.UnitsDir == "" || key == "" {
		return nil
	}
	us, _, _ := s.unitStore().Load()
	for i := range us {
		if us[i].Slug == key {
			return &us[i]
		}
	}
	return nil
}

func (s *Server) unitPresets(key string, all []presets.Preset) *UnitPresets {
	up := &UnitPresets{Key: key, Presets: []PresetView{}, Other: []PresetView{}, Repos: []string{}}
	u := s.unitOf(key)
	var launch *units.Launch // the last launch: of the unit, or of an auto group (in the state)
	if u != nil {
		launch = u.Launch
	} else if strings.HasPrefix(key, units.AutoPrefix) && s.cfg.UnitsDir != "" {
		launch = s.unitStore().LaunchOf(key)
	}
	used := map[int]bool{}
	var mine []int
	if u != nil {
		up.Repos = append(up.Repos, u.Repos...)
		for _, name := range u.Presets {
			for i, p := range all {
				if !used[i] && (p.Name == name || p.Label() == name) {
					used[i] = true
					mine = append(mine, i)
				}
			}
		}
	} else if strings.HasPrefix(key, units.AutoPrefix) {
		up.Repos = append(up.Repos, strings.TrimPrefix(key, units.AutoPrefix))
	}
	if launch != nil {
		folder, options := splitLaunch(launch)
		covering := -1
		for i, p := range all {
			if covering < 0 && s.sameLaunch(p.Folder, p.Options, folder, options) {
				covering = i
			}
		}
		if covering < 0 {
			opts := s.tildes(options)
			up.Launch = &SuggestionView{Label: label(folder, opts), Folder: s.tilde(folder), Options: opts, Sessions: 0}
		} else {
			// The preset of the launch goes first, also when the unit lists it further down.
			rest := []int{covering}
			for _, i := range mine {
				if i != covering {
					rest = append(rest, i)
				}
			}
			mine = rest
			used[covering] = true
		}
	}
	for _, i := range mine {
		up.Presets = append(up.Presets, s.presetView(all[i]))
	}
	for i, p := range all {
		if !used[i] {
			up.Other = append(up.Other, s.presetView(p))
		}
	}
	return up
}

// splitLaunch is a unit's launch as a preset's folder and options.
func splitLaunch(l *units.Launch) (string, []string) {
	return l.Folders[0], append(append([]string{}, l.Flags...), l.Folders[1:]...)
}

// sameLaunch says whether two folder-and-options start the same session: the
// same folders and the same flags, each in their order; where the flags sit
// among the extra folders does not matter.
func (s *Server) sameLaunch(folderA string, optsA []string, folderB string, optsB []string) bool {
	split := func(opts []string) (flags, folders []string) {
		for _, o := range opts {
			if strings.HasPrefix(o, "-") {
				flags = append(flags, o)
			} else {
				folders = append(folders, filepath.Clean(s.expand(o)))
			}
		}
		return
	}
	fa, da := split(optsA)
	fb, db := split(optsB)
	return filepath.Clean(s.expand(folderA)) == filepath.Clean(s.expand(folderB)) && sameWords(fa, fb) && sameWords(da, db)
}

// unitLaunchIs says whether folder and options are the `launch` of the unit
// (or of the auto group, from the state).
func (s *Server) unitLaunchIs(key, folder string, options []string) bool {
	var launch *units.Launch
	if u := s.unitOf(key); u != nil {
		launch = u.Launch
	} else if strings.HasPrefix(key, units.AutoPrefix) && s.cfg.UnitsDir != "" {
		launch = s.unitStore().LaunchOf(key)
	}
	if launch == nil {
		return false
	}
	f, o := splitLaunch(launch)
	return s.sameLaunch(f, o, folder, options)
}

// unitFailed answers a refused unit write like the unit routes: 200 with the
// reason for a refusal, 500 for anything else.
func (s *Server) unitFailed(w http.ResponseWriter, err error) {
	var rj *units.Reject
	var we *units.WriteError
	if errors.As(err, &rj) || errors.As(err, &we) {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "reason": err.Error()})
		return
	}
	fail(w, http.StatusInternalServerError, err.Error())
}

// savedForUnit finishes a preset save that names a unit: the preset (by its
// name, or its label when it has none) joins the unit's presets.
func (s *Server) savedForUnit(w http.ResponseWriter, key, line, name, folder string, options []string) {
	f := s.loadFile()
	pname := name
	if pname == "" {
		pname = label(s.expand(folder), s.tildes(options))
		for _, p := range f.Presets {
			if p.Raw == line {
				pname = p.Label()
			}
		}
	}
	snap, ferr := s.cfg.Fetch()
	res, err := s.unitStore().AddPreset(unitInput(snap, ferr), key, pname)
	if err != nil {
		var rj *units.Reject
		var we *units.WriteError
		if errors.As(err, &rj) || errors.As(err, &we) {
			writeJSON(w, http.StatusOK, map[string]any{"ok": false,
				"reason":  "the preset was saved, but could not be added to the unit: " + err.Error(),
				"presets": s.presetsBody()})
			return
		}
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.rekey(res.Rekeys)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "presets": s.presetsBody(), "state": s.build(snap, ferr)})
}

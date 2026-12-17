package web

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"cc-cockpit/internal/history"
	"cc-cockpit/internal/jump"
	"cc-cockpit/internal/launches"
	"cc-cockpit/internal/names"
	"cc-cockpit/internal/presets"
	"cc-cockpit/internal/session"
	"cc-cockpit/internal/units"
)

// PendingFor is how long a name typed at a start waits for its session; the
// first start of claude-docker can build its image first (as in the inbox).
const PendingFor = 10 * time.Minute

var errNoRunner = errors.New("this server has no way to run commands")

// PresetView is a preset as the page shows it.
type PresetView struct {
	Line    int      `json:"line"`
	Raw     string   `json:"raw"`
	Name    string   `json:"name"`
	Label   string   `json:"label"`
	Folder  string   `json:"folder"`
	Options []string `json:"options"`
	Env     []string `json:"env"`
}

// EnvView is one env line.
type EnvView struct {
	Line   int    `json:"line"`
	Raw    string `json:"raw"`
	Target string `json:"target"`
	Name   string `json:"name"`
	Value  string `json:"value"`
}

// SuggestionView is the launch of a running session that no preset covers.
type SuggestionView struct {
	Label    string   `json:"label"`
	Folder   string   `json:"folder"`
	Options  []string `json:"options"`
	Sessions int      `json:"sessions"`
}

// PresetsBody is what GET /presets answers.
type PresetsBody struct {
	Path        string           `json:"path"`
	Terminal    string           `json:"terminal"`
	Presets     []PresetView     `json:"presets"`
	Env         []EnvView        `json:"env"`
	Suggestions []SuggestionView `json:"suggestions"`
	Errors      []string         `json:"errors"`
	// Unit is set when the request names a unit (?unit=<key>): its presets
	// first and the others after.
	Unit *UnitPresets `json:"unit,omitempty"`
}

func (s *Server) terminal() string {
	if s.cfg.Terminal == "ghostty" {
		return "ghostty"
	}
	return "tmux"
}

func (s *Server) tilde(p string) string { return presets.Tilde(p, s.cfg.Home) }

func (s *Server) tildes(ps []string) []string {
	out := make([]string, 0, len(ps))
	for _, p := range ps {
		out = append(out, s.tilde(p))
	}
	return out
}

func (s *Server) expand(p string) string {
	if s.cfg.Home == "" {
		return p
	}
	if p == "~" {
		return s.cfg.Home
	}
	if strings.HasPrefix(p, "~/") {
		return filepath.Join(s.cfg.Home, p[2:])
	}
	return p
}

func (s *Server) expandAll(ps []string) []string {
	out := make([]string, 0, len(ps))
	for _, p := range ps {
		out = append(out, s.expand(p))
	}
	return out
}

func sameWords(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// loadFile reads the presets file; a missing file is an empty one.
func (s *Server) loadFile() presets.File {
	f, err := presets.LoadFile(s.cfg.PresetsPath)
	if err != nil && !os.IsNotExist(err) {
		f.Errors = append(f.Errors, err)
	}
	return f
}

// suggestions are the running launches no preset covers, with how many
// sessions run each. A preset matches on folder and options after "~" is
// expanded.
func (s *Server) suggestions(ps []presets.Preset) []launches.Launch {
	if s.cfg.Runner == nil {
		return nil
	}
	launcher := s.cfg.Launcher
	if launcher == "" {
		launcher = launches.Launcher
	}
	ls, err := launches.Running(s.cfg.Runner, launcher, s.cfg.Home)
	if err != nil {
		return nil
	}
	var out []launches.Launch
	for _, l := range ls {
		covered := false
		for _, p := range ps {
			if filepath.Clean(p.Folder) == l.Folder && sameWords(p.Options, l.Options) {
				covered = true
				break
			}
		}
		if !covered {
			out = append(out, l)
		}
	}
	return out
}

func label(folder string, options []string) string {
	return strings.Join(append([]string{filepath.Base(filepath.Clean(folder))}, options...), " ")
}

func (s *Server) presetsBody() PresetsBody {
	f := s.loadFile()
	b := PresetsBody{
		Path: s.tilde(s.cfg.PresetsPath), Terminal: s.terminal(),
		Presets: []PresetView{}, Env: []EnvView{}, Suggestions: []SuggestionView{}, Errors: []string{},
	}
	for _, p := range f.Presets {
		env := p.Env
		if env == nil {
			env = []string{}
		}
		b.Presets = append(b.Presets, PresetView{
			Line: p.Line, Raw: p.Raw, Name: p.Name, Label: p.Label(),
			Folder: s.tilde(p.Folder), Options: s.tildes(p.Options), Env: env,
		})
	}
	for _, e := range f.Env {
		b.Env = append(b.Env, EnvView{Line: e.Line, Raw: e.Raw, Target: e.Target, Name: e.Name, Value: e.Value})
	}
	for _, e := range f.Errors {
		b.Errors = append(b.Errors, e.Error())
	}
	type key struct{ folder, options string }
	count := map[key]*SuggestionView{}
	var order []key
	for _, l := range s.suggestions(f.Presets) {
		k := key{l.Folder, strings.Join(l.Options, "\x00")}
		if v, ok := count[k]; ok {
			v.Sessions++
			continue
		}
		opts := s.tildes(l.Options)
		count[k] = &SuggestionView{Label: label(l.Folder, opts), Folder: s.tilde(l.Folder), Options: opts, Sessions: 1}
		order = append(order, k)
	}
	for _, k := range order {
		b.Suggestions = append(b.Suggestions, *count[k])
	}
	sort.SliceStable(b.Suggestions, func(i, j int) bool { return b.Suggestions[i].Sessions > b.Suggestions[j].Sessions })
	return b
}

func (s *Server) getPresets(w http.ResponseWriter, r *http.Request) {
	b := s.presetsBody()
	if key := r.URL.Query().Get("unit"); key != "" {
		b.Unit = s.unitPresets(key, s.loadFile().Presets)
	}
	writeJSON(w, http.StatusOK, b)
}

// ok answers a change with the fresh presets.
func (s *Server) ok(w http.ResponseWriter) {
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "presets": s.presetsBody()})
}

// stale answers 409 with the reloaded presets.
func (s *Server) stale(w http.ResponseWriter) {
	writeJSON(w, http.StatusConflict, map[string]any{"ok": false, "reason": presets.ErrChanged.Error(), "presets": s.presetsBody()})
}

// done answers the result of a file edit.
func (s *Server) done(w http.ResponseWriter, err error) {
	switch {
	case err == nil:
		s.ok(w)
	case errors.Is(err, presets.ErrChanged):
		s.stale(w)
	default:
		fail(w, http.StatusInternalServerError, err.Error())
	}
}

// guardArgs checks line and raw: both or neither.
func guardArgs(w http.ResponseWriter, line int, raw string, required bool) (edit, ok bool) {
	switch {
	case line == 0 && raw == "" && !required:
		return false, true
	case line <= 0 || raw == "":
		fail(w, http.StatusBadRequest, "line (above 0) and raw are both required")
		return false, false
	}
	return true, true
}

func badOptions(w http.ResponseWriter, options []string) bool {
	for _, o := range options {
		if o == "" {
			fail(w, http.StatusBadRequest, "an option cannot be empty")
			return true
		}
	}
	return false
}

func (s *Server) savePreset(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Line    int      `json:"line"`
		Raw     string   `json:"raw"`
		Name    string   `json:"name"`
		Folder  string   `json:"folder"`
		Options []string `json:"options"`
		// Unit adds the saved preset to that unit's presets.
		Unit string `json:"unit"`
	}
	if !decode(w, r, &req) {
		return
	}
	if req.Unit != "" && s.cfg.UnitsDir == "" {
		fail(w, http.StatusBadRequest, "there are no units")
		return
	}
	edit, ok := guardArgs(w, req.Line, req.Raw, false)
	if !ok || badOptions(w, req.Options) {
		return
	}
	line, err := presets.FormatPreset(req.Name, req.Folder, req.Options)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	f := s.loadFile()
	var old *presets.Preset
	if edit {
		for i := range f.Presets {
			if f.Presets[i].Line == req.Line && f.Presets[i].Raw == req.Raw {
				old = &f.Presets[i]
			}
		}
		if old == nil {
			s.stale(w) // before asking anything on the Mac
			return
		}
	}
	if why := s.presetRisks(f, old, req.Name, req.Folder, req.Options); len(why) > 0 {
		text := "Save this preset?\n\n" + line + "\n\n" + strings.Join(why, "\n")
		if !s.ask(w, text) {
			return
		}
	}
	if edit {
		err = presets.ReplacePreset(s.cfg.PresetsPath, req.Line, req.Raw, req.Name, req.Folder, req.Options)
	} else {
		err = presets.AddPreset(s.cfg.PresetsPath, req.Name, req.Folder, req.Options)
	}
	if err == nil && req.Unit != "" {
		s.savedForUnit(w, req.Unit, line, req.Name, req.Folder, req.Options)
		return
	}
	s.done(w, err)
}

// presetRisks says what in a preset save the user must see on the Mac, in
// two narrow cases (a page, or a script on a site that embeds it, must not do
// these unseen):
//   - the preset carries env lines of its own (a token, say) and is new, gets
//     another name, or gets another folder: the token would go to another
//     folder;
//   - it gets a folder among its options that it did not have: claude-docker
//     mounts it (think ~/.ssh) in the container.
//
// A flag such as --gh, or a plain rename of a preset without env lines, asks
// nothing.
func (s *Server) presetRisks(f presets.File, old *presets.Preset, name, folder string, options []string) []string {
	var why []string
	// The env lines the preset has after the save: those of its new name, and
	// those of its old name, which a rename takes along.
	var env []string
	seen := map[string]bool{}
	for _, e := range f.Env {
		mine := name != "" && e.Target == name
		takes := old != nil && old.Name != "" && old.Name != name && e.Target == old.Name
		if (mine || takes) && !seen[e.Raw] {
			seen[e.Raw] = true
			env = append(env, e.Name)
		}
	}
	moved := old == nil || old.Name != name ||
		filepath.Clean(s.expand(old.Folder)) != filepath.Clean(s.expand(folder))
	if len(env) > 0 && moved {
		why = append(why, "Its env lines ("+strings.Join(env, ", ")+") go with it to "+s.tilde(s.expand(folder))+".")
	}
	had := map[string]bool{}
	if old != nil {
		for _, o := range old.Options {
			had[filepath.Clean(s.expand(o))] = true
		}
	}
	var added []string
	for _, o := range options {
		if strings.HasPrefix(o, "-") {
			continue
		}
		if !had[filepath.Clean(s.expand(o))] {
			added = append(added, o)
		}
	}
	if len(added) > 0 {
		why = append(why, "It mounts more folders in the container: "+strings.Join(added, ", ")+".")
	}
	return why
}

// EnvQuestion is the Mac's question before an env line is saved; the line follows.
const EnvQuestion = "Save this env line? It is set at every start, and $(…) in it runs a command:\n\n"

// ask shows text in a dialog on the Mac and says whether the user chose
// Save. When not, it has answered the request already.
func (s *Server) ask(w http.ResponseWriter, text string) bool {
	if s.cfg.Confirm == nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "reason": "not confirmed on the Mac"})
		return false
	}
	yes, err := s.cfg.Confirm(text)
	switch {
	case err != nil:
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "reason": "could not ask on the Mac: " + err.Error()})
		return false
	case !yes:
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "reason": "not confirmed on the Mac"})
		return false
	}
	return true
}

func (s *Server) deletePreset(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Line int    `json:"line"`
		Raw  string `json:"raw"`
	}
	if !decode(w, r, &req) {
		return
	}
	if _, ok := guardArgs(w, req.Line, req.Raw, true); !ok {
		return
	}
	s.done(w, presets.DeletePreset(s.cfg.PresetsPath, req.Line, req.Raw))
}

func (s *Server) saveEnv(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Line       int    `json:"line"`
		Raw        string `json:"raw"`
		Target     string `json:"target"`
		Assignment string `json:"assignment"`
	}
	if !decodeMax(w, r, &req, MaxEnvBody) {
		return
	}
	edit, ok := guardArgs(w, req.Line, req.Raw, false)
	if !ok {
		return
	}
	line, err := presets.FormatEnv(req.Target, req.Assignment)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	f := s.loadFile()
	if req.Target != "*" {
		found := false
		for _, p := range f.Presets {
			found = found || p.Name == req.Target
		}
		if !found {
			fail(w, http.StatusBadRequest, fmt.Sprintf("there is no preset named %q; use * for all presets", req.Target))
			return
		}
	}
	changed := true
	if edit {
		var old *presets.Env
		for i := range f.Env {
			if f.Env[i].Line == req.Line && f.Env[i].Raw == req.Raw {
				old = &f.Env[i]
			}
		}
		if old == nil {
			s.stale(w) // before asking anything on the Mac
			return
		}
		// A line that reads the same after the edit needs no confirmation.
		if same, err := presets.FormatEnv(old.Target, old.Name+"="+old.Value); err == nil && same == line {
			changed = false
		}
	}
	if changed && !s.ask(w, EnvQuestion+line) {
		return
	}
	if edit {
		s.done(w, presets.ReplaceEnv(s.cfg.PresetsPath, req.Line, req.Raw, req.Target, req.Assignment))
		return
	}
	s.done(w, presets.AddEnv(s.cfg.PresetsPath, req.Target, req.Assignment))
}

func (s *Server) deleteEnv(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Line int    `json:"line"`
		Raw  string `json:"raw"`
	}
	if !decode(w, r, &req) {
		return
	}
	if _, ok := guardArgs(w, req.Line, req.Raw, true); !ok {
		return
	}
	s.done(w, presets.DeleteEnv(s.cfg.PresetsPath, req.Line, req.Raw))
}

// starEnv is what `env *` gives a preset: the last value of each variable.
func starEnv(envs []presets.Env) []string {
	var names []string
	vals := map[string]string{}
	for _, e := range envs {
		if e.Target != "*" {
			continue
		}
		if _, ok := vals[e.Name]; !ok {
			names = append(names, e.Name)
		}
		vals[e.Name] = e.Value
	}
	var out []string
	for _, n := range names {
		out = append(out, n+"="+vals[n])
	}
	return out
}

// startedLaunch is a preset's folder and options as a unit's launch: absolute
// folders (the preset's first), and the flags. nil when an option is neither a
// flag nor an absolute folder (the value of `--model opus`, say): a launch
// keeps flags and folders apart, so it would come back in another order.
func (s *Server) startedLaunch(p presets.Preset) *units.Launch {
	l := &units.Launch{Folders: []string{filepath.Clean(s.expand(p.Folder))}, Flags: []string{}}
	for _, o := range p.Options {
		if strings.HasPrefix(o, "-") {
			l.Flags = append(l.Flags, o)
			continue
		}
		f := s.expand(o)
		if !filepath.IsAbs(f) {
			return nil
		}
		l.Folders = append(l.Folders, filepath.Clean(f))
	}
	return l
}

func (s *Server) newSession(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Preset *struct {
			Line int    `json:"line"`
			Raw  string `json:"raw"`
		} `json:"preset"`
		Suggestion *struct {
			Folder  string   `json:"folder"`
			Options []string `json:"options"`
		} `json:"suggestion"`
		Name string `json:"name"`
		// Unit puts the new session in that unit (a group key); Task, an open
		// task {line, raw} of it, links the session to the task. Prompt is the
		// first message to Claude.
		Unit   string `json:"unit"`
		Task   any    `json:"task"`
		Prompt string `json:"prompt"`
	}
	if !decodeMax(w, r, &req, NewSessionBody) {
		return
	}
	if (req.Preset == nil) == (req.Suggestion == nil) {
		fail(w, http.StatusBadRequest, "give either a preset or a suggestion")
		return
	}
	if s.cfg.Runner == nil {
		fail(w, http.StatusInternalServerError, errNoRunner.Error())
		return
	}
	f := s.loadFile()
	var p presets.Preset
	window, confirm := "", "" // confirm: the question for the Mac before a launch typed in the form starts
	if req.Preset != nil {
		if _, ok := guardArgs(w, req.Preset.Line, req.Preset.Raw, true); !ok {
			return
		}
		found := false
		for _, x := range f.Presets {
			if x.Line == req.Preset.Line && x.Raw == req.Preset.Raw {
				p, found = x, true
			}
		}
		if !found {
			s.stale(w)
			return
		}
		window = p.Label()
	} else {
		if req.Suggestion.Folder == "" || badOptions(w, req.Suggestion.Options) {
			if req.Suggestion.Folder == "" {
				fail(w, http.StatusBadRequest, "the folder is empty")
			}
			return
		}
		folder := filepath.Clean(s.expand(req.Suggestion.Folder))
		opts := s.expandAll(req.Suggestion.Options)
		found := false
		for _, l := range s.suggestions(f.Presets) {
			if l.Folder == folder && sameWords(l.Options, opts) {
				found = true
				break
			}
		}
		found = found || (req.Unit != "" && s.unitLaunchIs(req.Unit, folder, opts)) // the unit's launch
		if !found {
			// A launch typed in the form (or one whose session ended since the page
			// loaded): checked like a resume's, then started only once the user said
			// yes on the Mac, so no page or embedding site starts one unseen.
			l := &history.Launch{Folders: []string{folder}, Flags: []string{}}
			for _, o := range opts {
				if !strings.HasPrefix(o, "-") {
					l.Folders = append(l.Folders, o)
					continue
				}
				// A flag value may not name a path: folders are the words the roots
				// check sees; a preset in the file can still carry such a flag.
				if _, v, ok := strings.Cut(o, "="); ok && strings.ContainsAny(v, "/~") {
					writeJSON(w, http.StatusOK, map[string]any{"ok": false, "reason": "a flag value with a path (" + o + ") starts only from a preset"})
					return
				}
				l.Flags = append(l.Flags, o)
			}
			if _, _, err := s.checkLaunch(l); err != nil {
				writeJSON(w, http.StatusOK, map[string]any{"ok": false, "reason": err.Error()})
				return
			}
			confirm = "Start this session?\n\nclaude-docker " + strings.Join(append([]string{s.tilde(folder)}, s.tildes(opts)...), " ")
		}
		p = presets.Preset{Folder: folder, Options: opts, Env: starEnv(f.Env)}
		window = label(folder, s.tildes(opts))
	}
	name := names.Clean(req.Name)
	if name != "" {
		window = name
	}
	prompt, err := checkPrompt(req.Prompt)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "reason": err.Error()})
		return
	}
	if req.Unit != "" && s.cfg.UnitsDir == "" {
		fail(w, http.StatusBadRequest, "there are no units")
		return
	}
	if confirm != "" {
		// A unit that is not there is refused before the Mac asks anything.
		if req.Unit != "" && !strings.HasPrefix(req.Unit, units.AutoPrefix) && s.unitOf(req.Unit) == nil {
			writeJSON(w, http.StatusOK, map[string]any{"ok": false, "reason": "unknown unit"})
			return
		}
		// One question at a time: a page cannot stack dialogs, or slip one in
		// right behind a start the user meant.
		if !s.asking.CompareAndSwap(false, true) {
			writeJSON(w, http.StatusOK, map[string]any{"ok": false, "reason": "another start waits for an answer on the Mac"})
			return
		}
		ok := s.ask(w, confirm)
		s.asking.Store(false)
		if !ok {
			return
		}
	}
	// What the new session's snapshot already holds: the name and the unit go
	// to the first session that is not among them.
	before := s.liveBefore()
	// The unit is checked and written before anything opens: a failed write
	// must never leave a started session behind.
	var start units.StartInfo
	if req.Unit != "" {
		snap, ferr := s.cfg.Fetch()
		var res units.WriteResult
		start, res, err = s.unitStore().PrepareStart(unitInput(snap, ferr), req.Unit, req.Task, s.startedLaunch(p))
		if err != nil {
			s.unitFailed(w, err)
			return
		}
		s.rekey(res.Rekeys)
	} else if req.Task != nil {
		fail(w, http.StatusBadRequest, "a task needs a unit")
		return
	}
	tail, promptFile := "", ""
	if prompt != "" {
		if tail, promptFile, err = s.promptTail(prompt); err != nil {
			writeJSON(w, http.StatusOK, map[string]any{"ok": false, "reason": err.Error()})
			return
		}
	}
	where, pane, tty, err := s.openSession(p, window, tail)
	if err != nil {
		if promptFile != "" { // no tab will read it
			_ = os.Remove(promptFile)
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "reason": err.Error()})
		return
	}
	if name != "" || start.Slug != "" {
		if pane == "" && tty == "" {
			what := "the name cannot be given to the session"
			if start.Slug != "" {
				what = "the session cannot be assigned to its unit"
			}
			where += " (Ghostty did not say which terminal, so " + what + ")"
		} else {
			s.addPending(pane, tty, name, start.Slug, start.Task, p.Folder, before)
		}
	}
	out := map[string]any{"ok": true, "where": where}
	if start.Slug != "" {
		snap, ferr := s.cfg.Fetch()
		out["state"] = s.build(snap, ferr)
	}
	writeJSON(w, http.StatusOK, out)
}

// pendingName is a name typed at a start. The session it is for is the first
// new one that runs in the pane (tmux) or on the tty (Ghostty) of the start.
type pendingName struct {
	pane, tty string
	name      string
	// unit is the unit file the session goes to, with the text of the task it
	// was started for ("" without one).
	unit, task string
	// repo is the repo of the start's first folder: a session asking for its
	// context before the feed lists it is matched by it.
	repo string
	// asked is the session that got this start's unit and task from
	// /session/context before the feed listed it; no other session gets them.
	asked  string
	since  time.Time
	before map[string]bool // sessions that were there already
}

func (s *Server) paneOf(container string) (string, error) {
	if s.cfg.PaneOf != nil {
		return s.cfg.PaneOf(container)
	}
	if s.cfg.Runner == nil {
		return "", errNoRunner
	}
	p, err := jump.Find(s.cfg.Runner, container, s.cfg.Now())
	return p.ID, err
}

func (s *Server) ttyOf(container string) (string, error) {
	if s.cfg.TTYOf != nil {
		return s.cfg.TTYOf(container)
	}
	if s.cfg.Runner == nil {
		return "", errNoRunner
	}
	created, err := jump.Created(s.cfg.Runner, container)
	if err != nil {
		return "", err
	}
	ls, err := jump.TTYLaunches(s.cfg.Runner, s.cfg.Now())
	if err != nil {
		return "", err
	}
	return jump.MatchTTY(created, ls)
}

// resolvePending gives each waiting name to its session, and drops the ones
// that waited too long. Only sessions without a name are looked up, and only
// while a name waits; a session that runs nowhere we can name is not looked
// up again.
func (s *Server) resolvePending(snap session.Snapshot) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.cfg.Now()
	kept := s.pending[:0:0]
	for _, p := range s.pending {
		if now.Sub(p.since) < PendingFor {
			kept = append(kept, p)
		}
	}
	s.pending = kept
	if len(s.pending) == 0 {
		s.looked = nil
		return
	}
	if s.cfg.Names == nil && !s.pendingUnit() {
		return
	}
	for _, x := range snap.Sessions {
		if x.ID == "" || x.ContainerID == "" {
			continue
		}
		named := s.cfg.Names != nil && s.cfg.Names.Get(x.ID) != ""
		for i := 0; i < len(s.pending); i++ {
			p := s.pending[i]
			// A name never overwrites one; a unit still gets its session.
			if p.before[x.ID] || (named && p.unit == "") || (p.name == "" && p.unit == "") {
				continue
			}
			where, ok := s.where(x, p.pane != "")
			if !ok || where != p.pane+p.tty {
				continue
			}
			if p.name != "" && !named && s.cfg.Names != nil {
				if err := s.cfg.Names.Set(x.ID, p.name); err != nil {
					break
				}
			}
			if p.unit != "" && s.cfg.UnitsDir != "" {
				if err := s.claim(p, x.ID); err != nil {
					break // try again on the next pass
				}
			}
			s.pending = append(s.pending[:i:i], s.pending[i+1:]...)
			break
		}
	}
}

// pendingUnit says whether a start waits to be put in a unit (s.mu held).
func (s *Server) pendingUnit() bool {
	for _, p := range s.pending {
		if p.unit != "" {
			return true
		}
	}
	return false
}

// where is the pane (or tty) that runs the session, looked up once. ok is
// false when it is unclear for now.
func (s *Server) where(x session.Session, pane bool) (string, bool) {
	key, find := "tty:"+x.ID, s.ttyOf
	if pane {
		key, find = "pane:"+x.ID, s.paneOf
	}
	if s.looked == nil {
		s.looked = map[string]string{}
	}
	if v, ok := s.looked[key]; ok {
		return v, v != ""
	}
	v, err := find(x.ContainerID)
	switch {
	case err == nil:
		s.looked[key] = v
		return v, true
	case errors.Is(err, jump.ErrNoPane), errors.Is(err, jump.ErrNoTerminal), errors.Is(err, jump.ErrNoID):
		s.looked[key] = "" // runs elsewhere: do not look again
	}
	return "", false
}

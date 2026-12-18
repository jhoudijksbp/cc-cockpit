package units

import (
	"os"
	"path/filepath"
	"strings"
)

// MaxSessionTasks is the most tasks one /session/tasks/add may hold.
const MaxSessionTasks = 20

// SessionRoutes are the routes of the /cu:update command in a Claude session,
// with their body limit in bytes. Apply handles them like the page's routes;
// the web package serves them without an Origin (see web/sessions_units.go).
var SessionRoutes = map[string]int64{
	"/session/tasks/add": 32 << 10, "/session/tasks/done": 4 << 10, "/session/tasks/update": 64 << 10,
	"/session/page/edit": 700 << 10, // 20 edits of 2 x 16 KB, as JSON
}

func init() {
	ops["/session/tasks/add"] = opSessionAdd
	ops["/session/tasks/done"] = opSessionDone
	ops["/session/tasks/update"] = opSessionUpdate
	ops["/session/page/edit"] = opPageEdit
	ops["/internal/start"] = opStart
	ops["/internal/claim"] = opClaim
	ops["/internal/preset"] = opAddPreset
}

// SessionUnit is the slug of the context unit a live session is in (a parked
// unit counts), or the reason it has none.
func SessionUnit(res Result, sid string) (string, error) {
	if sid == "" {
		return "", reject("'id' is missing: pass the session ID ($CLAUDE_CODE_SESSION_ID)")
	}
	for _, gs := range [][]Group{res.Groups, res.Parked} {
		for _, g := range gs {
			for _, id := range g.Sessions {
				if id != sid {
					continue
				}
				if g.Key == Ambiguous || g.Auto || g.Slug == "" {
					return "", reject("this session is not in a context unit yet: assign it on the cockpit page first")
				}
				return g.Slug, nil
			}
		}
	}
	return "", reject("the feed does not list this session")
}

func sessionUnitOf(e *Edit, c *opCtx, body map[string]any) (string, error) {
	sid, _ := body["id"].(string)
	if sid != "" && !c.feedOK {
		return "", reject("the session feed is unreachable")
	}
	slug, err := SessionUnit(c.res, sid)
	if err != nil {
		return "", err
	}
	if e.docs[slug] == nil {
		return "", reject("this session is not in a context unit yet: assign it on the cockpit page first")
	}
	return slug, nil
}

func opSessionAdd(e *Edit, c *opCtx, body map[string]any) error {
	slug, err := sessionUnitOf(e, c, body)
	if err != nil {
		return err
	}
	raw, ok := body["tasks"].([]any)
	if !ok || len(raw) < 1 || len(raw) > MaxSessionTasks {
		return reject("'tasks' must be a list of 1 to %d tasks", MaxSessionTasks)
	}
	var items []string
	for i, t := range raw {
		item, err := taskItem(t)
		if err != nil {
			return reject("task %d: %s", i+1, err.Error())
		}
		items = append(items, item)
	}
	return addItems(e, slug, items)
}

func opSessionDone(e *Edit, c *opCtx, body map[string]any) error {
	slug, err := sessionUnitOf(e, c, body)
	if err != nil {
		return err
	}
	return tick(e, slug, body)
}

func opSessionUpdate(e *Edit, c *opCtx, body map[string]any) error {
	slug, err := sessionUnitOf(e, c, body)
	if err != nil {
		return err
	}
	return update(e, slug, body["changes"])
}

// StartInfo is what PrepareStart found out.
type StartInfo struct {
	// Slug is the unit file the new session goes to; "" when it starts in an
	// auto group, which has no file and no pin: the session's repo puts it there.
	Slug string
	// Task is the text of the open task the session is started for, "" without one.
	Task string
}

// PrepareStart validates the unit key and the optional task {line, raw} a new
// session is started for. A launch
// (absolute folders) becomes the unit's `launch`, so the next New session in
// the unit starts from the same folders and flags. It must run before the
// session is opened: a failed write must not leave a started session behind.
// An auto group stays without a file: only its launch is kept, in the state
// under its key. (A launch goes to the unit state, not to the file.)
func (s *Store) PrepareStart(in Input, key string, task any, launch *Launch) (StartInfo, WriteResult, error) {
	out := &StartInfo{}
	res, err := s.Apply("/internal/start", map[string]any{"key": key, "task": task, "launch": launch, "out": out}, in)
	return *out, res, err
}

func opStart(e *Edit, c *opCtx, body map[string]any) error {
	if !c.feedOK {
		return reject("the feed is unreachable, so a new session could not be assigned to this unit")
	}
	key, err := c.key(body["key"])
	if err != nil {
		return err
	}
	text, err := checkTask(e, key, body["task"])
	if err != nil {
		return err
	}
	slug := key
	if _, ok := e.docs[key]; !ok {
		slug = "" // an auto group stays an auto group
	}
	if l, _ := body["launch"].(*Launch); l != nil && len(l.Folders) > 0 {
		// The state; the unit file is not touched.
		e.state.entry(key).Launch = &Launch{Folders: append([]string(nil), l.Folders...), Flags: append([]string{}, l.Flags...)}
	}
	out := body["out"].(*StartInfo)
	out.Slug, out.Task = slug, text
	return nil
}

// Claim puts a session that appeared in a tab the cockpit opened into the
// unit (the state's `sessions`), and links it to the task it was started for.
func (s *Store) Claim(slug, sid, task string) error {
	_, err := s.Apply("/internal/claim", map[string]any{"slug": slug, "id": sid, "task": task}, Input{})
	return err
}

func opClaim(e *Edit, c *opCtx, body map[string]any) error {
	slug, _ := body["slug"].(string)
	sid, _ := body["id"].(string)
	if e.docs[slug] == nil {
		return reject("unknown unit")
	}
	e.assignSession(sid, slug)
	if task, _ := body["task"].(string); task != "" {
		e.linkTask(slug, sid, task)
	}
	return nil
}

// AddPreset adds a preset (its name or label) to the unit's `presets`; an auto
// group becomes a unit file first (the owner gave it content).
func (s *Store) AddPreset(in Input, key, preset string) (WriteResult, error) {
	return s.Apply("/internal/preset", map[string]any{"key": key, "preset": preset}, in)
}

func opAddPreset(e *Edit, c *opCtx, body map[string]any) error {
	key, err := c.key(body["key"])
	if err != nil {
		return err
	}
	name, _ := body["preset"].(string)
	if strings.TrimSpace(name) == "" {
		return reject("the preset has no name")
	}
	slug := e.materialise(key, nil)
	if slug != key {
		e.Rekeys = append(e.Rekeys, Rekey{key, slug})
	}
	l := e.listed(slug, "presets")
	if !hasString(l, name) {
		l.Items = append(l.Items, name)
	}
	return nil
}

// readLaunch reads the `launch` key: {folders, flags}, or {cwd, args}
// from before folders were listed (split like the launcher's arguments).
func readLaunch(v any) *Launch {
	m, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	if f, has := m["folders"]; has {
		fl, _ := m["flags"].([]any)
		if !allStrings(f) || !allStrings(fl) || len(f.([]any)) == 0 {
			return nil
		}
		return &Launch{Folders: strs(f), Flags: strs(fl)}
	}
	cwd, _ := m["cwd"].(string)
	if _, isList := m["args"].([]any); cwd == "" || !isList || !allStrings(m["args"]) {
		return nil
	}
	home, _ := os.UserHomeDir()
	l := &Launch{}
	for _, a := range strs(m["args"]) {
		if strings.HasPrefix(a, "-") {
			l.Flags = append(l.Flags, a)
			continue
		}
		if a == "~" || strings.HasPrefix(a, "~/") {
			a = home + a[1:]
		}
		if !filepath.IsAbs(a) {
			a = filepath.Join(cwd, a)
		}
		f := filepath.Clean(a)
		if !inStrings(l.Folders, f) {
			l.Folders = append(l.Folders, f)
		}
	}
	if len(l.Folders) == 0 {
		l.Folders = []string{filepath.Clean(cwd)}
	}
	return l
}

func allStrings(v any) bool {
	l, ok := v.([]any)
	if v == nil {
		return true
	}
	if !ok {
		return false
	}
	for _, it := range l {
		if _, ok := it.(string); !ok {
			return false
		}
	}
	return true
}

func inStrings(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

// LaunchOf is the last launch kept in the state under a key: a unit's slug, or
// the key of an auto group ("repo:<name>"), which has no unit file.
func (s *Store) LaunchOf(key string) *Launch {
	s.mu.Lock()
	defer s.mu.Unlock()
	u := s.readState().State.Units[key]
	if u == nil || u.Launch == nil || len(u.Launch.Folders) == 0 {
		return nil
	}
	return &Launch{Folders: append([]string(nil), u.Launch.Folders...), Flags: append([]string{}, u.Launch.Flags...)}
}

package units

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Reserved names and prefixes, as in the helper.
const (
	// Ambiguous is the key of the "Which unit?" group.
	Ambiguous = "ambiguous"
	// AutoPrefix starts the key of the auto group of a repo.
	AutoPrefix = "repo:"
)

// writeSlugRe is what a unit file name may be when writing (the helper's SLUG_RE).
var writeSlugRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)

func reservedSlug(s string) bool { return s == Ambiguous || s == "index" }

// Rekey says a group key now is a unit file: the session history of the old
// key moves to the new slug.
type Rekey struct{ From, To string }

func hasString(v any, s string) bool {
	l, ok := v.(*List)
	if !ok {
		return false
	}
	for _, it := range l.Items {
		if it == any(s) {
			return true
		}
	}
	return false
}

func (l *List) removeFirst(v any) {
	for i, it := range l.Items {
		if it == v {
			l.Items = append(l.Items[:i:i], l.Items[i+1:]...)
			return
		}
	}
}

// Edit is one write: the loaded unit files, the changes, and what to write.
type Edit struct {
	dir      string
	template string // template text; "" when there is none
	docs     map[string]*doc
	order    []string
	dirty    map[string]bool
	removed  map[string]bool
	// Rekeys are the group keys that became unit files, for the session history.
	Rekeys []Rekey
	// pages are bodies to put behind the unchanged frontmatter of a unit file
	// (a page edit): slug -> body. See setPage.
	pages map[string]string
	// state is the unit state the operations change (a copy of what was read);
	// stateRaw is the text of the file it was read from (nil: no file),
	// stateStatus and stateErr say what reading it found.
	state       *State
	statePath   string
	stateRaw    []byte
	stateStatus StateStatus
	stateErr    error
	now         func() time.Time
}

func newEdit(dir, templateText string, docs []*doc, sf stateFile, statePath string) *Edit {
	e := &Edit{dir: dir, template: templateText, docs: map[string]*doc{}, dirty: map[string]bool{}, removed: map[string]bool{},
		state: sf.State.clone(), statePath: statePath, stateRaw: sf.Raw, stateStatus: sf.Status, stateErr: sf.Err, now: time.Now}
	for _, d := range docs {
		e.docs[d.Slug] = d
		e.order = append(e.order, d.Slug)
	}
	return e
}

func (e *Edit) remove(slug string) {
	e.removed[slug] = true
	delete(e.dirty, slug)
	delete(e.state.Units, slug)
}

func (e *Edit) meta(slug string) *Map {
	e.dirty[slug] = true
	return e.docs[slug].Meta
}

func (e *Edit) nextPriority() int {
	max := 0
	for _, d := range e.docs {
		if p, ok := d.Meta.Val("priority").(Int); ok {
			if n, err := strconv.Atoi(string(p)); err == nil && n > max {
				max = n
			}
		}
	}
	return max + 1
}

func (e *Edit) create(name string, repos []string) string {
	base := kebab(name)
	slug, n := base, 2
	for {
		_, taken := e.docs[slug]
		if !taken && !reservedSlug(slug) {
			_, errFile := os.Stat(filepath.Join(e.dir, slug+".md"))
			_, errDir := os.Lstat(filepath.Join(e.dir, slug))
			if errFile != nil && errDir != nil {
				break
			}
		}
		slug, n = base+"-"+strconv.Itoa(n), n+1
	}
	meta := NewMap()
	meta.Set("name", name)
	meta.Set("parents", StrList())
	meta.Set("priority", Int(strconv.Itoa(e.nextPriority())))
	meta.Set("status", "active")
	meta.Set("repos", StrList(repos...))
	templateKeys(meta, e.template)
	delete(e.state.Units, slug) // a slug used before never hands its old pins to a new unit
	e.docs[slug] = &doc{Slug: slug, Meta: meta, Body: newUnitBody(e.template, name)}
	e.order = append(e.order, slug)
	e.dirty[slug] = true
	return slug
}

// ownedKeys are the frontmatter keys the cockpit sets and changes itself. A
// template cannot set them; every other key of a template is the owner's.
var ownedKeys = map[string]bool{
	"name": true, "parents": true, "priority": true, "status": true,
	"repos": true, "ongoing": true, "links": true, "presets": true,
	// runtime state lives in the unit state file, never in a unit file
	"sessions": true, "task_sessions": true, "launch": true,
}

// templateKeys copies the template's frontmatter keys that the cockpit does
// not own into meta, after the cockpit's keys and in the template's order.
// Comments in the template are dropped, empty values are skipped, and a
// template whose frontmatter cannot be read adds nothing.
func templateKeys(meta *Map, templateText string) {
	m := frontRe.FindStringSubmatch(normalizeNewlines(templateText))
	if m == nil {
		return
	}
	front, err := ParseFront(m[1])
	if err != nil {
		return
	}
	for i, k := range front.Keys {
		key, ok := k.(string)
		if !ok || ownedKeys[key] || front.Vals[i] == nil {
			continue
		}
		meta.Set(key, front.Vals[i])
	}
}

// materialise is the slug of the file for a key; an auto group becomes a file.
// Call it only where the owner gives the group content or a status that needs
// a page: an auto group never becomes a unit as a side effect of a session
// starting in it or moving to it. What the state holds under the group's key
// (the last launch) moves to the new slug.
func (e *Edit) materialise(key string, name *string) string {
	if _, ok := e.docs[key]; ok {
		if name != nil {
			e.meta(key).Set("name", *name)
		}
		return key
	}
	repo := strings.TrimPrefix(key, AutoPrefix)
	n := repo
	if name != nil && *name != "" {
		n = *name
	}
	slug := e.create(n, []string{repo})
	if st := e.state.Units[key]; st != nil {
		e.state.Units[slug] = st
		delete(e.state.Units, key)
	}
	return slug
}

// unassignSession takes a session out of every unit's state `sessions`, with
// its task link, so its repo puts it in a group again.
func (e *Edit) unassignSession(sid string) {
	for _, u := range e.state.Units {
		u.dropSession(sid)
		delete(u.TaskSessions, sid)
	}
}

// listed is the list under a field of the unit, created when it is missing.
func (e *Edit) listed(slug, field string) *List {
	meta := e.meta(slug)
	l, ok := meta.Val(field).(*List)
	if !ok {
		l = &List{Items: []any{}}
		meta.Set(field, l)
	}
	return l
}

// assignSession puts a session ID in one unit's state `sessions` and takes it
// out of every other (with its task link there: the task stays behind).
func (e *Edit) assignSession(sid, slug string) {
	if synthetic(sid) {
		return
	}
	for other, u := range e.state.Units {
		if other == slug {
			continue
		}
		u.dropSession(sid)
		delete(u.TaskSessions, sid)
	}
	if u := e.state.entry(slug); !u.hasSession(sid) {
		u.Sessions = append(u.Sessions, sid)
	}
}

// unlinkSession drops the task link of a session in one unit.
func (e *Edit) unlinkSession(slug, sid string) {
	if u := e.state.Units[slug]; u != nil {
		delete(u.TaskSessions, sid)
	}
}

// unlinkEverywhere drops the task link of a session, wherever it is.
func (e *Edit) unlinkEverywhere(sid string) {
	for _, u := range e.state.Units {
		delete(u.TaskSessions, sid)
	}
}

// linkTask remembers that session sid was started for the task with this text.
func (e *Edit) linkTask(slug, sid, text string) {
	if synthetic(sid) {
		return
	}
	u := e.state.entry(slug)
	if u.TaskSessions == nil {
		u.TaskSessions = map[string]string{}
	}
	u.TaskSessions[sid] = text
}

// relinkTasks moves or drops the links of task texts that changed (old -> new)
// or whose task is done or removed (old -> nil), in one pass.
func (e *Edit) relinkTasks(slug string, changes map[string]*string) {
	u := e.state.Units[slug]
	if u == nil {
		return
	}
	for id, text := range u.TaskSessions {
		if c, ok := changes[text]; ok {
			if c == nil {
				delete(u.TaskSessions, id)
				continue
			}
			text = *c
		}
		if text == "" {
			delete(u.TaskSessions, id)
			continue
		}
		u.TaskSessions[id] = text
	}
}

func (e *Edit) setBody(slug, body string) {
	e.dirty[slug] = true
	e.docs[slug].Body = body
}

// write puts the changes on disk: removed files go, changed files are
// written atomically, files whose text did not change are left alone.
func (e *Edit) write() error {
	if err := os.MkdirAll(e.dir, 0o755); err != nil {
		return err
	}
	root, err := filepath.EvalSymlinks(e.dir)
	if err != nil {
		return err
	}
	// target is the page file of a unit: the folder's index.md, else the
	// legacy <slug>.md, else (a new unit) the index.md to create.
	target := func(slug string) (string, error) {
		if !writeSlugRe.MatchString(slug) {
			return "", reject("invalid unit name")
		}
		t := pageFile(root, slug)
		if r, err := filepath.EvalSymlinks(t); err == nil {
			t = r
		}
		parent := root
		if filepath.Base(t) == pageName && filepath.Base(filepath.Dir(t)) == slug {
			parent = filepath.Join(root, slug)
			if r, err := filepath.EvalSymlinks(parent); err == nil {
				parent = r
			}
		}
		if filepath.Dir(t) != parent {
			return "", reject("invalid unit name")
		}
		return t, nil
	}
	for _, slug := range sortedKeys(e.removed) {
		if !writeSlugRe.MatchString(slug) {
			return reject("invalid unit name")
		}
		// the unit's folder goes with everything in it, and a legacy file of
		// the same slug (it would be read as the unit again)
		folder := filepath.Join(root, slug)
		if fi, err := os.Lstat(folder); err == nil {
			var rerr error
			if fi.Mode()&os.ModeSymlink != 0 {
				rerr = os.Remove(folder) // the link, never what it points at
			} else if fi.IsDir() {
				if _, serr := os.Stat(filepath.Join(folder, pageName)); serr == nil {
					rerr = os.RemoveAll(folder)
				}
			}
			if rerr != nil {
				return rerr
			}
		}
		if err := os.Remove(filepath.Join(root, slug+".md")); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	for _, slug := range sortedKeys(e.dirty) {
		if e.removed[slug] {
			continue
		}
		t, err := target(slug)
		if err != nil {
			return err
		}
		text := dumpDoc(e.docs[slug])
		mode := os.FileMode(0o644)
		if fi, err := os.Stat(t); err == nil {
			mode = fi.Mode().Perm()
			if old, err := os.ReadFile(t); err == nil && normalizeNewlines(string(old)) == text {
				continue // no churn: mkdocs reloads on every file change
			}
		} else if err := os.MkdirAll(filepath.Dir(t), 0o755); err != nil {
			return err
		}
		if err := writeAtomic(t, []byte(text), mode); err != nil {
			return err
		}
	}
	if err := e.writePages(target); err != nil {
		return err
	}
	return e.writeState()
}

// writeState writes the unit state when the operation changed it. It comes
// after the unit files: a state entry without a unit file is ignored, while a
// failed delete must not leave a unit without its sessions.
func (e *Edit) writeState() error {
	changed := stateChanged(e.state, e.stateRaw)
	if e.stateStatus == StateDamaged || e.stateStatus == StateUnusable {
		changed = len(e.state.Units) > 0 // what was read counts as empty
	}
	if !changed {
		return nil
	}
	if e.statePath == "" {
		return &WriteError{Reason: "could not write the unit state: no state file is configured"}
	}
	switch e.stateStatus {
	case StateUnusable:
		return &WriteError{Reason: "could not write the unit state: " + e.statePath + " cannot be used (" + e.stateErr.Error() + ")"}
	case StateDamaged:
		if err := quarantine(e.statePath, e.now()); err != nil {
			return &WriteError{Reason: "could not write the unit state: " + reasonOf(err)}
		}
	}
	if err := writeFileAtomic(e.statePath, e.state.marshal(), 0o600); err != nil {
		return &WriteError{Reason: "could not write the unit state: " + reasonOf(err)}
	}
	return nil
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// writeAtomic writes next to the target and renames, so a reader never sees a half-written file.
func writeAtomic(path string, data []byte, mode os.FileMode) error {
	f, err := os.CreateTemp(filepath.Dir(path), "."+strings.TrimSuffix(filepath.Base(path), ".md")+".*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, err = f.Write(data)
	if err == nil {
		err = f.Chmod(mode)
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		os.Remove(tmp) // no half-written leftovers
	}
	return err
}

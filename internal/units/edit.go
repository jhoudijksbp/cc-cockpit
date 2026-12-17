package units

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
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

// temporaryID is an ID that names a process or a tab, not a Claude session
// (see synthetic): never stored in a unit.
func temporaryID(v any) bool { return synthetic(pyStr(v)) }

// dropTemporary removes temporary IDs from a unit's `sessions`; true when
// something was removed.
func dropTemporary(meta *Map) bool {
	l, ok := meta.Val("sessions").(*List)
	if !ok {
		return false
	}
	kept := make([]any, 0, len(l.Items))
	for _, s := range l.Items {
		if !temporaryID(s) {
			kept = append(kept, s)
		}
	}
	if len(kept) == len(l.Items) {
		return false
	}
	l.Items = kept
	return true
}

// readTaskSessions is the helper's read_task_sessions: session ID -> task
// text, tolerant (anything else is skipped).
func readTaskSessions(v any) *Map {
	out := NewMap()
	m, ok := v.(*Map)
	if !ok {
		return out
	}
	for i, k := range m.Keys {
		if t, ok := m.Vals[i].(string); ok && t != "" && !temporaryID(k) {
			out.Set(pyStr(k), t)
		}
	}
	return out
}

func sameLinks(a, b *Map) bool {
	if a.Len() != b.Len() {
		return false
	}
	for i, k := range a.Keys {
		if v, ok := b.Get(k.(string)); !ok || v != a.Vals[i] {
			return false
		}
	}
	return true
}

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
	// docTemplate is the task document template text; "" for the built-in one.
	docTemplate string
	// newDocs are task documents to create: "<slug>/<name>.md" -> text.
	newDocs map[string]string
	// appends is text to add to existing task documents: "<slug>/<name>.md" -> text.
	appends map[string]string
}

func newEdit(dir, templateText string, docs []*doc, migrated map[string]bool) *Edit {
	e := &Edit{dir: dir, template: templateText, docs: map[string]*doc{}, dirty: map[string]bool{}, removed: map[string]bool{}}
	for _, d := range docs {
		e.docs[d.Slug] = d
		e.order = append(e.order, d.Slug)
		if migrated[d.Slug] {
			e.dirty[d.Slug] = true
		}
	}
	return e
}

func (e *Edit) remove(slug string) {
	e.removed[slug] = true
	delete(e.dirty, slug)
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

func (e *Edit) create(name string, repos, sessions []string) string {
	base := kebab(name)
	slug, n := base, 2
	for {
		_, taken := e.docs[slug]
		if !taken && !reservedSlug(slug) {
			if _, err := os.Stat(filepath.Join(e.dir, slug+".md")); err != nil {
				break
			}
		}
		slug, n = base+"-"+strconv.Itoa(n), n+1
	}
	meta := NewMap()
	meta.Set("name", name)
	meta.Set("kind", "task")
	meta.Set("parents", StrList())
	meta.Set("priority", Int(strconv.Itoa(e.nextPriority())))
	meta.Set("status", "active")
	meta.Set("repos", StrList(repos...))
	meta.Set("sessions", StrList(sessions...))
	meta.Set("tags", StrList("context-unit"))
	e.docs[slug] = &doc{Slug: slug, Meta: meta, Body: newUnitBody(e.template, name)}
	e.order = append(e.order, slug)
	e.dirty[slug] = true
	return slug
}

// materialise is the slug of the file for a key; an auto group becomes a file.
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
	return e.create(n, []string{repo}, nil)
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

// assignSession puts a session ID in one unit's `sessions` and takes it out of
// every other (with its task link there: the task stays behind).
func (e *Edit) assignSession(sid, slug string) {
	if synthetic(sid) {
		return
	}
	for _, other := range append([]string(nil), e.order...) {
		if other == slug {
			continue
		}
		if hasString(e.docs[other].Meta.Val("sessions"), sid) {
			e.listed(other, "sessions").removeFirst(sid)
		}
		if _, ok := e.links(other).Get(sid); ok {
			e.unlinkSession(other, sid)
		}
	}
	if !hasString(e.docs[slug].Meta.Val("sessions"), sid) {
		l := e.listed(slug, "sessions")
		l.Items = append(l.Items, sid)
	}
}

func (e *Edit) links(slug string) *Map {
	return readTaskSessions(e.docs[slug].Meta.Val("task_sessions"))
}

func (e *Edit) setLinks(slug string, links *Map) {
	cur := e.docs[slug].Meta
	if sameLinks(links, readTaskSessions(cur.Val("task_sessions"))) && (links.Len() > 0 || !cur.Has("task_sessions")) {
		return
	}
	meta := e.meta(slug)
	if links.Len() > 0 {
		meta.Set("task_sessions", links)
	} else {
		meta.Delete("task_sessions")
	}
}

func (e *Edit) unlinkSession(slug, sid string) {
	out := NewMap()
	l := e.links(slug)
	for i, k := range l.Keys {
		if k != any(sid) {
			out.setAny(k, l.Vals[i])
		}
	}
	e.setLinks(slug, out)
}

// linkTask remembers that session sid was started for the task with this text.
func (e *Edit) linkTask(slug, sid, text string) {
	if synthetic(sid) {
		return
	}
	l := e.links(slug)
	l.Set(sid, text)
	e.setLinks(slug, l)
}

// relinkTasks moves or drops the links of task texts that changed (old -> new)
// or whose task is done or removed (old -> "", with drop set), in one pass.
func (e *Edit) relinkTasks(slug string, changes map[string]*string) {
	out := NewMap()
	l := e.links(slug)
	for i, k := range l.Keys {
		text := l.Vals[i].(string)
		if c, ok := changes[text]; ok {
			if c == nil {
				continue
			}
			text = *c
		}
		if text == "" {
			continue
		}
		out.setAny(k, text)
	}
	e.setLinks(slug, out)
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
	target := func(slug string) (string, error) {
		if !writeSlugRe.MatchString(slug) {
			return "", reject("invalid unit name")
		}
		t := filepath.Join(root, slug+".md")
		if r, err := filepath.EvalSymlinks(t); err == nil {
			t = r
		}
		if filepath.Dir(t) != root {
			return "", reject("invalid unit name")
		}
		return t, nil
	}
	if err := e.writeDocs(root); err != nil { // before the task lines that link to them
		return err
	}
	for _, slug := range sortedKeys(e.removed) {
		t, err := target(slug)
		if err != nil {
			return err
		}
		if err := os.Remove(t); err != nil && !os.IsNotExist(err) {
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
		}
		if err := writeAtomic(t, []byte(text), mode); err != nil {
			return err
		}
	}
	// Last: once text is appended, nothing else can fail and make a retry append it twice.
	return e.writeAppends(root)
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

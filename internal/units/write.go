package units

import (
	"errors"
	"fmt"
	"os"
	"path"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"unicode"
	"unicode/utf8"
)

// Store writes the unit files of one folder. Writes are serialised: the
// frontmatter is rewritten as a whole, so two writes must not interleave.
type Store struct {
	Dir string
	// Template is the unit template file; "" or unreadable: the built-in body.
	Template string
	// StatePath is the unit state file (sessions, task links and launch of the
	// units). Without one, no state can be written.
	StatePath string
	// Logf logs a problem with the state file (once); default: stderr.
	Logf func(format string, args ...any)

	mu       sync.Mutex
	lastWarn string
	// afterMigrateState is a test hook: it runs between the state write and
	// the unit-file writes of Migrate.
	afterMigrateState func()
}

// NewStore returns a Store for the folder.
func NewStore(dir, template string) *Store { return &Store{Dir: dir, Template: template} }

// Input is what a write needs to know about the sessions.
type Input struct {
	// Live are the sessions to group (feed order).
	Live []Live
	// FeedOK is false when the feed was unreachable; Live is then empty.
	FeedOK bool
}

// WriteResult is what a write changed beyond the files.
type WriteResult struct{ Rekeys []Rekey }

// shown is a group a write may name: a unit or the auto group of a repo.
type shown struct {
	Key      string
	Auto     bool
	Repo     string
	Sessions []string
	Unit     *Unit // nil for an auto group
}

// op is one write operation.
type op func(e *Edit, c *opCtx, body map[string]any) error

type opCtx struct {
	shown  map[string]*shown
	keys   []string
	feed   map[string]bool // IDs in the feed
	feedOK bool
	repos  map[string]string // session ID -> its repo, "" when none
	res    Result            // the grouping this write started from
}

// liveCount is the number of live sessions shown in the unit (a parked unit too).
func (c *opCtx) liveCount(key string) int {
	n := 0
	for _, gs := range [][]Group{c.res.Groups, c.res.Parked} {
		for _, g := range gs {
			if g.Key == key {
				n += len(g.Sessions)
			}
		}
	}
	return n
}

// Routes are the write routes Apply handles, with their body limit in bytes.
var Routes = map[string]int64{
	"/units/order": 4 << 10, "/units/rename": 4 << 10, "/units/merge": 4 << 10, "/units/park": 4 << 10,
	"/units/unpark": 4 << 10, "/units/archive": 4 << 10, "/units/unarchive": 4 << 10, "/units/delete": 4 << 10, "/units/new": 4 << 10, "/units/ongoing": 4 << 10,
	"/units/links/add": 4 << 10, "/units/links/remove": 4 << 10, "/units/links/rename": 4 << 10,
	"/units/repos/add": 4 << 10, "/units/repos/remove": 4 << 10,
	"/units/tasks/add": 4 << 10, "/units/tasks/done": 4 << 10, "/units/tasks/reopen": 4 << 10,
	"/units/tasks/update": 64 << 10, "/units/tasks/order": 128 << 10,
	"/sessions/move": 4 << 10, "/sessions/task": 4 << 10,
}

var ops = map[string]op{
	"/units/order": opOrder, "/units/rename": opRename, "/units/merge": opMerge, "/units/park": opPark,
	"/units/unpark": opUnpark, "/units/archive": opArchive, "/units/unarchive": opUnarchive, "/units/delete": opDelete, "/units/new": opNew, "/units/ongoing": opOngoing,
	"/units/links/add": opLinkAdd, "/units/links/remove": opLinkRemove, "/units/links/rename": opLinkRename,
	"/units/repos/add": opRepoAdd, "/units/repos/remove": opRepoRemove,
	"/units/tasks/add": opTaskAdd, "/units/tasks/done": opTaskDone, "/units/tasks/update": opTaskUpdate,
	"/units/tasks/reopen": opTaskReopen,
	"/units/tasks/order":  opTaskOrder,
	"/sessions/move":      opMove, "/sessions/task": opLinkSession,
}

// ErrNoRoute is returned by Apply for a route it does not handle.
var ErrNoRoute = errors.New("unknown route")

// WriteError says the unit file could not be written; Reason is what the page shows.
type WriteError struct{ Reason string }

func (w *WriteError) Error() string { return w.Reason }

// toGo turns a YAML value into plain Go values for build.
func toGo(v any) any {
	switch x := v.(type) {
	case Int:
		if n, err := strconv.Atoi(string(x)); err == nil {
			return n
		}
		return string(x)
	case Stamp:
		return string(x)
	case *List:
		out := make([]any, len(x.Items))
		for i, it := range x.Items {
			out[i] = toGo(it)
		}
		return out
	case *Map:
		out := map[string]any{}
		for i, k := range x.Keys {
			if ks, ok := k.(string); ok {
				out[ks] = toGo(x.Vals[i])
			}
		}
		return out
	}
	return v
}

// unitOf is the Unit view of a loaded file with the unit state on it; false
// when it is not a valid unit.
func unitOf(d *doc, st *State) (Unit, bool) {
	m, _ := toGo(d.Meta).(map[string]any)
	u, err := build(d.Slug, m, d.Body)
	if err == nil && st != nil {
		u.applyState(st.Units[d.Slug])
	}
	return u, err == nil
}

// readState reads the state file and logs a problem with it once. Call it
// with s.mu held.
func (s *Store) readState() stateFile {
	sf := readState(s.StatePath)
	msg := stateProblem(s.StatePath, sf)
	if msg != s.lastWarn {
		s.lastWarn = msg
		if msg != "" {
			logf := s.Logf
			if logf == nil {
				logf = func(format string, args ...any) { fmt.Fprintf(os.Stderr, "cockpit: "+format+"\n", args...) }
			}
			logf("%s", msg)
		}
	}
	return sf
}

// Load reads the units of the folder with their unit state, like the
// package's Load.
func (s *Store) Load() (us []Unit, errs []string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return Load(s.Dir, s.readState().State)
}

// loadDocs reads the unit files of dir like Load; files that are not units
// are skipped.
func loadDocs(dir string) (docs []*doc, err error) {
	list, _, err := discover(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	for _, f := range list {
		slug := f.slug
		raw, err := os.ReadFile(f.path)
		if err != nil {
			continue
		}
		d, err := parseDoc(slug, string(raw))
		if err != nil {
			continue
		}
		if u, ok := unitOf(d, nil); ok {
			d.Tasks, d.Status = u.Tasks, u.Status
		} else {
			d.Tasks, d.Status = OpenTasks(d.Body), "active"
		}
		docs = append(docs, d)
	}
	return docs, nil
}

// Apply runs one write route against the unit files. The error is a *Reject
// (the write is refused; nothing changed), a *WriteError or ErrNoRoute.
func (s *Store) Apply(route string, body map[string]any, in Input) (WriteResult, error) {
	o := ops[route]
	if o == nil {
		return WriteResult{}, ErrNoRoute
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	docs, err := loadDocs(s.Dir)
	if err != nil {
		return WriteResult{}, &WriteError{Reason: "could not read the unit files: " + reasonOf(err)}
	}
	sf := s.readState()
	var us []Unit
	for _, d := range docs {
		if u, ok := unitOf(d, sf.State); ok {
			us = append(us, u)
		}
	}
	res := Compute(us, in.Live)
	c := &opCtx{shown: map[string]*shown{}, feed: map[string]bool{}, feedOK: in.FeedOK, res: res, repos: map[string]string{}}
	for _, l := range in.Live {
		c.feed[l.ID] = true
		c.repos[l.ID] = l.Repo
	}
	byslug := map[string]*Unit{}
	for i := range us {
		byslug[us[i].Slug] = &us[i]
	}
	for _, g := range res.Groups {
		if g.Key == Ambiguous {
			continue
		}
		sh := &shown{Key: g.Key, Auto: g.Auto, Sessions: g.Sessions, Unit: byslug[g.Slug]}
		if g.Auto {
			sh.Repo = strings.TrimPrefix(g.Key, AutoPrefix)
		}
		c.shown[g.Key] = sh
		c.keys = append(c.keys, g.Key)
	}
	tmpl := ""
	if s.Template != "" {
		if b, err := os.ReadFile(s.Template); err == nil {
			tmpl = string(b)
		}
	}
	e := newEdit(s.Dir, tmpl, docs, sf, s.StatePath)
	if err := o(e, c, body); err != nil {
		return WriteResult{}, err
	}
	if err := e.write(); err != nil {
		var rj *Reject
		var we *WriteError
		if errors.As(err, &rj) || errors.As(err, &we) {
			return WriteResult{}, err
		}
		return WriteResult{}, &WriteError{Reason: "could not write the unit file: " + reasonOf(err)}
	}
	return WriteResult{Rekeys: e.Rekeys}, nil
}

// reasonOf is the OS error text, capitalised like Python's strerror.
func reasonOf(err error) string {
	var pe *os.PathError
	if errors.As(err, &pe) {
		err = pe.Err
	}
	var le *os.LinkError
	if errors.As(err, &le) {
		err = le.Err
	}
	var errno syscall.Errno
	msg := err.Error()
	if errors.As(err, &errno) {
		msg = errno.Error()
	}
	r, n := utf8.DecodeRuneInString(msg)
	return string(unicode.ToUpper(r)) + msg[n:]
}

// --- operations ---------------------------------------------------------------

func str(body map[string]any, key string) (string, bool) {
	s, ok := body[key].(string)
	return s, ok
}

// textField is the helper's _text: a required non-empty string.
func textField(body map[string]any, key string) (string, error) {
	s, ok := str(body, key)
	if !ok || s == "" {
		return "", reject("'%s' is missing", key)
	}
	return s, nil
}

func (c *opCtx) key(v any) (string, error) {
	s, ok := v.(string)
	if !ok || c.shown[s] == nil {
		return "", reject("unknown unit")
	}
	if s == AutoPrefix {
		return "", reject("sessions outside /workspaces cannot be grouped; move them to a unit")
	}
	return s, nil
}

func opOrder(e *Edit, c *opCtx, body map[string]any) error {
	given, ok := body["order"].([]any)
	seen := map[string]bool{}
	for _, g := range given {
		seen[pyStr(g)] = true
	}
	if !ok || len(seen) != len(given) {
		return reject("'order' must be a list of unique keys")
	}
	final := []string{}
	in := map[string]bool{}
	for _, g := range given {
		k, err := c.key(g)
		if err != nil {
			return err
		}
		final = append(final, k)
		in[k] = true
	}
	for _, k := range c.keys {
		if !in[k] && k != AutoPrefix {
			final = append(final, k)
		}
	}
	// An auto group is listed after all units anyway: it only gets a file (and
	// a rank) when the owner put it above a unit.
	lastUnit := -1
	for i, key := range final {
		if _, ok := e.docs[key]; ok {
			lastUnit = i
		}
	}
	for i, key := range final {
		if _, ok := e.docs[key]; !ok && i > lastUnit {
			continue
		}
		slug := e.materialise(key, nil)
		rank := Int(strconv.Itoa(i + 1))
		if e.docs[slug].Meta.Val("priority") != any(rank) {
			e.meta(slug).Set("priority", rank)
		}
	}
	return nil
}

func opRename(e *Edit, c *opCtx, body map[string]any) error {
	key, err := c.key(body["key"])
	if err != nil {
		return err
	}
	name, err := cleanName(body["name"], "name")
	if err != nil {
		return err
	}
	if slug := e.materialise(key, &name); slug != key { // an auto group became a file
		e.Rekeys = append(e.Rekeys, Rekey{key, slug})
	}
	return nil
}

func opMerge(e *Edit, c *opCtx, body map[string]any) error {
	src, err := c.key(body["from"])
	if err != nil {
		return err
	}
	dst, err := c.key(body["into"])
	if err != nil {
		return err
	}
	if src == dst {
		return reject("a unit cannot be merged into itself")
	}
	if d := c.shown[dst]; !d.Auto && (d.Unit == nil || d.Unit.Status != "active") {
		return reject("the target unit is not active")
	}
	into := e.materialise(dst, nil)
	e.Rekeys = append(e.Rekeys, Rekey{src, into})
	if dst != into {
		e.Rekeys = append(e.Rekeys, Rekey{dst, into})
	}
	repos := e.listed(into, "repos")
	var movedRepos []any
	if c.shown[src].Auto {
		movedRepos = []any{c.shown[src].Repo}
		delete(e.state.Units, src) // the repo is the unit's now; the group's launch is not
	} else {
		d := e.docs[src]
		if l, ok := d.Meta.Val("repos").(*List); ok {
			movedRepos = append(movedRepos, l.Items...)
		}
		e.listed(src, "repos").Items = []any{}
		e.meta(src).Set("status", "archived")
		if from := e.state.Units[src]; from != nil {
			to := e.state.entry(into)
			for _, id := range from.Sessions {
				if !to.hasSession(id) {
					to.Sessions = append(to.Sessions, id)
				}
			}
			from.Sessions = nil
		}
	}
	appendMissing(repos, movedRepos)
	return nil
}

func appendMissing(dst *List, add []any) {
	for _, v := range add {
		found := false
		for _, it := range dst.Items {
			if it == v {
				found = true
				break
			}
		}
		if !found {
			dst.Items = append(dst.Items, v)
		}
	}
}

// opDelete deletes a context unit's file. Its sessions fall back to their repo
// group (or "Which unit?"); its links and notes go with it.
func opDelete(e *Edit, c *opCtx, body map[string]any) error {
	key, err := c.key(body["key"])
	if err != nil {
		return err
	}
	if _, ok := e.docs[key]; c.shown[key].Auto || !ok {
		return reject("only a context unit with a file can be deleted")
	}
	if c.liveCount(key) > 0 {
		return reject("this context unit has running sessions: end them or move them to another unit first")
	}
	e.remove(key)
	return nil
}

func opPark(e *Edit, c *opCtx, body map[string]any) error {
	key, err := c.key(body["key"])
	if err != nil {
		return err
	}
	slug := e.materialise(key, nil)
	pinned := e.state.entry(slug) // live sessions stay visible under the parked unit
	for _, id := range c.shown[key].Sessions {
		if !pinned.hasSession(id) && !synthetic(id) {
			pinned.Sessions = append(pinned.Sessions, id)
		}
	}
	e.meta(slug).Set("status", "parked")
	return nil
}

func opNew(e *Edit, c *opCtx, body map[string]any) error {
	name, err := cleanName(body["name"], "name")
	if err != nil {
		return err
	}
	e.create(name, nil) // bottom: next priority
	return nil
}

func opUnpark(e *Edit, c *opCtx, body map[string]any) error {
	key, _ := body["key"].(string)
	d, ok := e.docs[key]
	if !ok || d.Status != "parked" {
		return reject("unknown parked unit")
	}
	meta := e.meta(key)
	meta.Set("status", "active")
	meta.Set("priority", Int(strconv.Itoa(e.nextPriority()))) // bottom
	return nil
}

// opArchive sets a unit to archived: done work whose page stays as a source. Not for a
// unit with running sessions (they would lose their context) nor an automatic group.
func opArchive(e *Edit, c *opCtx, body map[string]any) error {
	key, _ := body["key"].(string)
	d, ok := e.docs[key]
	switch {
	case ok && d.Status == "archived":
		return reject("this context unit is already archived")
	case !ok && c.shown[key] != nil && c.shown[key].Auto:
		return reject("give the group a name first: only a context unit with a file can be archived")
	case !ok:
		return reject("unknown unit")
	}
	if c.liveCount(key) > 0 {
		return reject("this context unit has running sessions: end them or move them to another unit first")
	}
	e.meta(key).Set("status", "archived")
	return nil
}

// opUnarchive makes an archived unit active again, at the bottom of the ranking.
func opUnarchive(e *Edit, c *opCtx, body map[string]any) error {
	key, _ := body["key"].(string)
	d, ok := e.docs[key]
	if !ok || d.Status != "archived" {
		return reject("unknown archived unit")
	}
	meta := e.meta(key)
	meta.Set("status", "active")
	meta.Set("priority", Int(strconv.Itoa(e.nextPriority()))) // bottom
	return nil
}

// opOngoing marks a unit as ongoing (an area: listed above the projects,
// without a rank) or makes it a project again (it joins the bottom of the ranking).
func opOngoing(e *Edit, c *opCtx, body map[string]any) error {
	key, err := c.key(body["key"])
	if err != nil {
		return err
	}
	on, ok := body["ongoing"].(bool)
	if !ok {
		return reject("'ongoing' must be true or false")
	}
	slug := e.materialise(key, nil)
	meta := e.meta(slug)
	if on {
		meta.Set("ongoing", true)
	} else if v, existed := meta.Delete("ongoing"); existed && v != nil {
		meta.Set("priority", Int(strconv.Itoa(e.nextPriority())))
	}
	return nil
}

// opLinkAdd is {key, url, label?}: a line with the link under References.
func opLinkAdd(e *Edit, c *opCtx, body map[string]any) error {
	slug, err := fileUnit(e, c, body, "links")
	if err != nil {
		return err
	}
	var url, label string
	if raw, _ := body["url"].(string); strings.HasPrefix(strings.TrimSpace(raw), "/") {
		if url, err = cleanPath(raw); err != nil {
			return err
		}
		label = path.Base(url)
	} else {
		if url, err = cleanURL(body["url"]); err != nil {
			return err
		}
		_, label = linkKind(url)
	}
	if raw, present := body["label"]; present && raw != nil {
		if s, isStr := raw.(string); !isStr || strings.TrimSpace(s) != "" {
			if label, err = cleanName(raw, "label"); err != nil {
				return err
			}
		}
	}
	d := e.linkUnit(slug)
	own := 0
	for _, l := range pageLinks(d.Body) {
		if l.URL == url {
			return reject("that link is already on this unit")
		}
		if l.Editable {
			own++
		}
	}
	if own >= MaxLinks {
		return reject("a unit can have at most %d links", MaxLinks)
	}
	next, ok := addPageLink(d.Body, url, strings.Join(strings.Fields(label), " "))
	if !ok {
		return reject("the link could not be added to the page; add it by hand under ## References")
	}
	return e.setLinks(slug, next)
}

// changeLink renames (label not nil) or removes the link a request names.
func changeLink(e *Edit, body map[string]any, label *string) error {
	key, ok := body["key"].(string)
	if !ok || e.docs[key] == nil {
		return reject("no such link")
	}
	url, _ := body["url"].(string)
	url = strings.TrimSpace(url)
	d := e.linkUnit(key)
	next, found := changePageLink(d.Body, url, label)
	if found {
		return e.setLinks(key, next)
	}
	for _, l := range pageLinks(d.Body) {
		if l.URL == url {
			return reject("that link is in a sentence on the page: change it there")
		}
	}
	return reject("no such link")
}

func opLinkRemove(e *Edit, c *opCtx, body map[string]any) error { return changeLink(e, body, nil) }

func opLinkRename(e *Edit, c *opCtx, body map[string]any) error {
	label, err := cleanName(body["label"], "label")
	if err != nil {
		return err
	}
	label = strings.Join(strings.Fields(label), " ")
	return changeLink(e, body, &label)
}

// fileUnit is the slug of the unit a request for its links or repos names; an
// auto group has no file to keep them in.
func fileUnit(e *Edit, c *opCtx, body map[string]any, what string) (string, error) {
	key, err := c.key(body["key"])
	if err != nil {
		return "", err
	}
	if _, ok := e.docs[key]; c.shown[key].Auto || !ok {
		return "", reject("%s belong to a context unit; rename or merge this group first", what)
	}
	return key, nil
}

// opRepoAdd is {key, repo}: sessions of the repo that are in no unit go to
// this one. Another unit may list the repo too ("Which unit?" shows those sessions).
func opRepoAdd(e *Edit, c *opCtx, body map[string]any) error {
	slug, err := fileUnit(e, c, body, "repos")
	if err != nil {
		return err
	}
	repo, err := cleanRepo(body["repo"])
	if err != nil {
		return err
	}
	repos := e.listed(slug, "repos")
	for _, it := range repos.Items {
		if it == any(repo) {
			return reject("%s is already on this unit", repo)
		}
	}
	if len(repos.Items) >= MaxRepos {
		return reject("a unit can have at most %d repos", MaxRepos)
	}
	repos.Items = append(repos.Items, repo)
	return nil
}

// opRepoRemove is {key, repo}. Sessions the owner put in the unit stay in it.
func opRepoRemove(e *Edit, c *opCtx, body map[string]any) error {
	slug, err := fileUnit(e, c, body, "repos")
	if err != nil {
		return err
	}
	repo, _ := body["repo"].(string)
	repos := e.listed(slug, "repos")
	kept := []any{}
	for _, it := range repos.Items {
		if it != any(repo) {
			kept = append(kept, it)
		}
	}
	if len(kept) == len(repos.Items) {
		return reject("no such repo on this unit")
	}
	repos.Items = kept
	return nil
}

// taskUnit is the slug of the unit a task request names; tasks belong to a unit with a file.
func taskUnit(e *Edit, c *opCtx, body map[string]any) (string, error) {
	key, err := c.key(body["key"])
	if err != nil {
		return "", err
	}
	if _, ok := e.docs[key]; c.shown[key].Auto || !ok {
		return "", reject("tasks belong to a context unit; rename or merge this group first")
	}
	return key, nil
}

func opTaskAdd(e *Edit, c *opCtx, body map[string]any) error {
	slug, err := taskUnit(e, c, body)
	if err != nil {
		return err
	}
	item, err := taskItem(body)
	if err != nil {
		return err
	}
	return addItems(e, slug, []string{item})
}

// addItems adds tasks to a unit (they are checked like a task typed on the page).
func addItems(e *Edit, slug string, items []string) error {
	if len(e.docs[slug].Tasks)+len(items) > MaxTasks {
		return reject("a unit can have at most %d open tasks", MaxTasks)
	}
	body := e.docs[slug].Body
	for _, it := range items {
		body = addTask(body, it)
	}
	e.setBody(slug, body)
	return nil
}

func opTaskDone(e *Edit, c *opCtx, body map[string]any) error {
	slug, err := taskUnit(e, c, body)
	if err != nil {
		return err
	}
	return tick(e, slug, body)
}

func opTaskUpdate(e *Edit, c *opCtx, body map[string]any) error {
	slug, err := taskUnit(e, c, body)
	if err != nil {
		return err
	}
	return update(e, slug, body["changes"])
}

// openLine is the match of an open task at a line of the body, when line and raw still agree.
func openLine(lines []string, line, raw any) ([]string, bool) {
	n, ok := asInt(line)
	r, isStr := raw.(string)
	if !ok || n < 0 || n >= len(lines) || !isStr {
		return nil, false
	}
	m := openRe.FindStringSubmatch(lines[n])
	if m == nil || m[2] != r {
		return nil, false
	}
	return m, true
}

// opTaskReopen unticks a task the page just ticked: "- [x]" back to "- [ ]",
// on the same line, which must still hold the same text. Session links that
// the tick dropped stay dropped.
func opTaskReopen(e *Edit, c *opCtx, body map[string]any) error {
	slug, err := taskUnit(e, c, body)
	if err != nil {
		return err
	}
	lines := strings.Split(e.docs[slug].Body, "\n")
	n, ok := asInt(body["line"])
	raw, isStr := body["raw"].(string)
	if !ok || !isStr || n < 0 || n >= len(lines) {
		return reject("this task changed in the file; the page now shows the current list")
	}
	m := doneRe.FindStringSubmatch(lines[n])
	if m == nil || m[2] != raw {
		return reject("this task changed in the file; the page now shows the current list")
	}
	lines[n] = m[1] + "- [ ] " + m[2]
	e.setBody(slug, strings.Join(lines, "\n"))
	return nil
}

var doneRe = regexp.MustCompile(`^(\s*)- \[[xX]\] (.*)$`)

// tick ticks a task: "- [ ]" becomes "- [x]". The line must still hold the
// same text, so a file edited in between is never ticked blindly.
func tick(e *Edit, slug string, body map[string]any) error {
	lines := strings.Split(e.docs[slug].Body, "\n")
	if _, ok := openLine(lines, body["line"], body["raw"]); !ok {
		return reject("this task changed in the file; the page now shows the current list")
	}
	n, _ := asInt(body["line"])
	lines[n] = strings.Replace(lines[n], "- [ ]", "- [x]", 1)
	e.setBody(slug, strings.Join(lines, "\n"))
	e.relinkTasks(slug, map[string]*string{ParseTask(body["raw"].(string), 0).Text: nil})
	return nil
}

// update ticks, removes or rewrites existing tasks in one go. Every change
// names its line and the text it holds now; if any of them no longer
// matches, nothing is changed.
func update(e *Edit, slug string, changes any) error {
	list, ok := changes.([]any)
	if !ok || len(list) < 1 || len(list) > MaxSessionChanges {
		return reject("'changes' must be a list of 1 to %d changes", MaxSessionChanges)
	}
	lines := strings.Split(e.docs[slug].Body, "\n")
	type step struct {
		line   int
		action string
		indent string
		new    string
	}
	var plan []step
	seen := map[int]bool{}
	relinks := map[string]*string{}
	for i, ch := range list {
		n := i + 1
		c, ok := ch.(map[string]any)
		if !ok {
			return reject("change %d: must be an object", n)
		}
		action, _ := c["action"].(string)
		if action != "done" && action != "remove" && action != "edit" {
			return reject("change %d: 'action' must be done, remove or edit", n)
		}
		m, ok := openLine(lines, c["line"], c["raw"])
		if !ok {
			return reject("change %d: this task changed in the file; read the list again", n)
		}
		line, _ := asInt(c["line"])
		if seen[line] {
			return reject("change %d: the same task is changed twice", n)
		}
		seen[line] = true
		st := step{line: line, action: action, indent: m[1]}
		old := ParseTask(c["raw"].(string), 0).Text
		if action == "edit" {
			item, err := taskItem(c["task"])
			if err != nil {
				return reject("change %d: %s", n, err.Error())
			}
			st.new = item
			t := ParseTask(item, 0).Text
			relinks[old] = &t
		} else {
			relinks[old] = nil
		}
		plan = append(plan, st)
	}
	var removes []int
	for _, st := range plan {
		switch st.action {
		case "done":
			lines[st.line] = strings.Replace(lines[st.line], "- [ ]", "- [x]", 1)
		case "edit":
			lines[st.line] = st.indent + "- [ ] " + st.new
		default:
			removes = append(removes, st.line)
		}
	}
	sortDesc(removes)
	for _, l := range removes {
		lines = append(lines[:l:l], lines[l+1:]...)
	}
	e.setBody(slug, strings.Join(lines, "\n"))
	e.relinkTasks(slug, relinks)
	return nil
}

func sortDesc(a []int) {
	for i := 1; i < len(a); i++ {
		for j := i; j > 0 && a[j] > a[j-1]; j-- {
			a[j], a[j-1] = a[j-1], a[j]
		}
	}
}

// opTaskOrder puts the open tasks in a new order (the order is their
// priority). The page sends every open task as {line, raw}; the lines that
// held open tasks get them in the new order, so done items, text and
// headings stay where they are.
func opTaskOrder(e *Edit, c *opCtx, body map[string]any) error {
	slug, err := taskUnit(e, c, body)
	if err != nil {
		return err
	}
	type key struct {
		line int
		raw  string
	}
	current := map[key]bool{}
	for _, t := range e.docs[slug].Tasks {
		current[key{t.Line, t.Raw}] = true
	}
	changed := reject("the task list changed; the page now shows the current list")
	order, ok := body["order"].([]any)
	if !ok || len(order) != len(current) {
		return changed
	}
	var given []key
	seen := map[key]bool{}
	for _, o := range order {
		m, ok := o.(map[string]any)
		if !ok {
			return changed
		}
		line, lok := asInt(m["line"])
		raw, rok := m["raw"].(string)
		k := key{line, raw}
		if !lok || !rok || !current[k] || seen[k] {
			return changed
		}
		seen[k] = true
		given = append(given, k)
	}
	lines := strings.Split(e.docs[slug].Body, "\n")
	moved := make([]string, len(given))
	pos := make([]int, len(given))
	for i, k := range given {
		moved[i], pos[i] = lines[k.line], k.line
	}
	sortAsc(pos)
	for i, p := range pos {
		lines[p] = moved[i]
	}
	e.setBody(slug, strings.Join(lines, "\n"))
	return nil
}

func sortAsc(a []int) {
	for i := 1; i < len(a); i++ {
		for j := i; j > 0 && a[j] < a[j-1]; j-- {
			a[j], a[j-1] = a[j-1], a[j]
		}
	}
}

// checkTask is the helper's _check_task: the open task {line, raw} names, as
// its text without owner, waiting on and deadline.
func checkTask(e *Edit, key string, v any) (string, error) {
	if v == nil {
		return "", nil
	}
	m, ok := v.(map[string]any)
	d := e.docs[key]
	if !ok || d == nil {
		return "", reject("unknown task")
	}
	lines := strings.Split(d.Body, "\n")
	if _, ok := openLine(lines, m["line"], m["raw"]); !ok {
		return "", reject("this task changed in the file; the page now shows the current list")
	}
	return ParseTask(m["raw"].(string), 0).Text, nil
}

func (c *opCtx) liveIn(sid string) *shown {
	for _, k := range c.keys {
		for _, id := range c.shown[k].Sessions {
			if id == sid {
				return c.shown[k]
			}
		}
	}
	return nil
}

// opLinkSession is {id, task: {line, raw} | null, unit?}: link a live session
// to an open task, or unlink it. Without `unit` the task is one of the unit
// the session is in now; with `unit` (linking from the task's side) it is one
// of that unit, and the session moves there. Linking pins the session to the
// task's unit, like a move.
func opLinkSession(e *Edit, c *opCtx, body map[string]any) error {
	sid, err := textField(body, "id")
	if err != nil {
		return err
	}
	if synthetic(sid) {
		return reject("this session is not tracked by the feed; it can't be linked")
	}
	if !c.feedOK {
		return reject("the feed is unreachable")
	}
	g := c.liveIn(sid)
	if g == nil {
		return reject("the feed does not list this session")
	}
	var slug string
	if u, has := body["unit"]; has {
		s, ok := u.(string)
		if _, inShown := c.shown[s]; !ok || !inShown || e.docs[s] == nil {
			return reject("unknown unit")
		}
		slug = s
	} else if _, ok := e.docs[g.Key]; g.Auto || !ok {
		return reject("tasks belong to a context unit; move this session to one first")
	} else {
		slug = g.Key
	}
	if body["task"] == nil { // wherever the link is, whichever unit the page named
		e.unlinkEverywhere(sid)
		return nil
	}
	text, err := checkTask(e, slug, body["task"])
	if err != nil {
		return err
	}
	e.assignSession(sid, slug)
	e.linkTask(slug, sid, text)
	return nil
}

func opMove(e *Edit, c *opCtx, body map[string]any) error {
	sid, err := textField(body, "id")
	if err != nil {
		return err
	}
	if synthetic(sid) {
		return reject("this session is not tracked by the feed; it can't be moved")
	}
	if !c.feedOK {
		return reject("the feed is unreachable")
	}
	if !c.feed[sid] {
		return reject("the feed does not list this session")
	}
	_, hasTo := body["to"]
	_, hasNew := body["toNew"]
	if hasTo == hasNew {
		return reject("give either 'to' or 'toNew'")
	}
	var target string
	var newName string
	if hasNew {
		if newName, err = cleanName(body["toNew"], "name"); err != nil {
			return err
		}
	} else {
		t, _ := body["to"].(string)
		if d, ok := e.docs[t]; ok && d.Status == "parked" {
			target = t
		} else if target, err = c.key(body["to"]); err != nil {
			return err
		}
	}
	switch _, isUnit := e.docs[target]; {
	case hasNew:
		target = e.create(newName, nil)
	case !isUnit:
		// An auto group: no file, no pin. The session's repo puts it in the
		// group, which only works when that is the group's repo.
		if c.repos[sid] != c.shown[target].Repo {
			return reject("this session is in another repo, so it cannot be moved to this group: give the group a name first to make it a context unit")
		}
		e.unassignSession(sid)
		return nil
	default:
		if v, _ := e.docs[target].Meta.Val("status").(string); v == "parked" { // moving into a parked unit unparks it
			e.meta(target).Set("status", "active")
			e.meta(target).Set("priority", Int(strconv.Itoa(e.nextPriority())))
		}
	}
	e.assignSession(sid, target)
	return nil
}

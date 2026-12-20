// Package inbox is the terminal interface that lists the sessions, lets the
// user set priorities and jumps to a session's tmux pane.
package inbox

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"cc-cockpit/internal/cost"
	"cc-cockpit/internal/jump"
	"cc-cockpit/internal/names"
	"cc-cockpit/internal/order"
	"cc-cockpit/internal/presets"
	"cc-cockpit/internal/session"
)

// Refresh is how often the inbox asks the feed for news.
const Refresh = time.Second

// Priorities is what the inbox needs from the priority store.
type Priorities interface {
	Get(id string) int
	Set(id string, p int) error
}

// Names is what the inbox needs from the store of names the user gives.
type Names interface {
	Get(id string) string
	Set(id, name string) error
}

// Model is the Bubble Tea model of the inbox. It lives in the home window
// and stays open after a jump (design H2).
type Model struct {
	Fetch func() (session.Snapshot, error)
	Prio  Priorities
	Jump  func(containerID string) error
	// Preview returns the last lines of the pane that runs a container (H3).
	Preview func(containerID string) ([]string, error)
	// Presets loads the user's presets; Launch starts one in a window
	// named name (the preset's name when empty) and returns its tmux pane
	// (H4, H5).
	Presets     func() ([]presets.Preset, []error, error)
	PresetsPath string
	Launch      func(p presets.Preset, name string) (pane string, err error)
	// PaneOf returns the tmux pane that runs a container, to give a session
	// started from a preset the name typed at its start; nil keeps Claude
	// Code's name for it.
	PaneOf func(containerID string) (string, error)
	// EditPresets returns the command that opens the presets file in the
	// user's editor, creating the file first; nil offers no editing.
	EditPresets func() (*exec.Cmd, error)
	// Names holds the names the user gives sessions with r; nil offers no
	// naming. RenameWindow gives the session's tmux window that name too.
	Names        Names
	RenameWindow func(containerID, name string) error
	// Prices estimate the cost of a session (S4); nil shows no cost.
	Prices cost.Table
	// Notice is shown under the list when there is no other message.
	Notice string
	Now    func() time.Time
	// Prefs is how the list is shown at the start; SavePrefs keeps a change
	// (nil: the change lasts until the inbox closes).
	Prefs     Prefs
	SavePrefs func(Prefs) error

	snap     session.Snapshot
	rows     []session.Session
	cursorID string
	err      error
	msg      string
	width    int
	quitting bool

	previewOpen bool
	previewFor  string // session ID the preview shows
	preview     []string
	previewErr  error

	naming   bool   // the name of a session is being typed
	nameFor  string // session ID being named
	input    []rune
	starting bool // the name is for the new task of the selected preset

	// pending are names typed at a start, waiting for their session.
	pending   []pendingName
	checked   map[string]bool // session IDs whose pane is known
	resolving bool            // panes are being looked up

	choosing bool // the presets list is shown instead of the sessions
	plist    []presets.Preset
	pcursor  int
}

// defaultPresets are the presets as the names of sessions without a name of
// their own need them. A missing or broken file means no presets: the repo's
// name is the default then.
func (m Model) defaultPresets() []presets.Preset {
	if m.Presets == nil {
		return nil
	}
	l, _, err := m.Presets()
	if err != nil {
		return nil
	}
	return l
}

type snapMsg struct {
	snap session.Snapshot
	err  error
}

type tickMsg struct{}

type jumpMsg struct{ err error }

type previewMsg struct {
	id    string
	lines []string
	err   error
}

type presetsMsg struct {
	list []presets.Preset
	errs []error
	err  error
	// edit opens the editor once the list is loaded (e from the sessions).
	edit bool
	// before are the names shown before an edit, to select a new one.
	before map[string]bool
	// editErr is why the editor failed, shown over anything else.
	editErr error
}

type editedMsg struct {
	err    error
	before map[string]bool
}

type renamedMsg struct{ err error }

type launchMsg struct {
	name   string // the preset's
	label  string // the name typed for the session, "" for Claude's
	pane   string
	before map[string]bool
	err    error
}

// pendingName is a name typed at the start of a task. The session it is for
// is the first new one whose container runs in the pane the task started in.
type pendingName struct {
	pane   string
	name   string
	since  time.Time
	before map[string]bool // sessions that were there already
}

// PendingFor is how long a typed name waits for its session; the first start
// of claude-docker can build its image first.
const PendingFor = 10 * time.Minute

// panesMsg holds the panes of new sessions, by session ID.
type panesMsg map[string]paneResult

type paneResult struct {
	pane string
	err  error
}

func (m Model) now() time.Time {
	if m.Now != nil {
		return m.Now()
	}
	return time.Now()
}

func (m Model) fetch() tea.Cmd {
	return func() tea.Msg {
		s, err := m.Fetch()
		return snapMsg{s, err}
	}
}

func tick() tea.Cmd {
	return tea.Tick(Refresh, func(time.Time) tea.Msg { return tickMsg{} })
}

// Init fetches at once and starts the refresh timer.
func (m Model) Init() tea.Cmd { return tea.Batch(m.fetch(), tick()) }

// Update handles keys, refreshes and jump results.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
	case tickMsg:
		return m, tea.Batch(m.fetch(), tick(), m.capture())
	case snapMsg:
		m.err = msg.err
		if msg.err == nil {
			m.snap = msg.snap
			m.resort()
			return m.resolve()
		}
	case panesMsg:
		m.resolving = false
		m.claim(msg)
	case jumpMsg:
		if msg.err != nil {
			m.msg = "Cannot jump there: " + msg.err.Error()
		}
	case previewMsg:
		if msg.id == m.cursorID {
			m.previewFor, m.preview, m.previewErr = msg.id, msg.lines, msg.err
		}
	case presetsMsg:
		m = m.presetsLoaded(msg)
		if msg.edit {
			return m, m.edit()
		}
		return m, nil
	case editedMsg:
		return m, m.loadPresets(false, msg.before, msg.err)
	case renamedMsg:
		if msg.err != nil {
			m.msg = "Named, but the tmux window keeps its name: " + msg.err.Error()
		}
	case launchMsg:
		if msg.err != nil {
			m.msg = "Cannot start " + msg.name + ": " + msg.err.Error()
		} else if msg.label != "" && msg.pane != "" {
			m.pending = append(m.pending, pendingName{pane: msg.pane, name: msg.label, since: m.now(), before: msg.before})
		}
	case tea.KeyMsg:
		if m.naming {
			return m.nameKey(msg)
		}
		if m.choosing {
			return m.chooseKey(msg)
		}
		return m.key(msg)
	}
	return m, nil
}

// capture asks for the preview of the selected session, when the preview is open.
func (m Model) capture() tea.Cmd {
	s, ok := m.selected()
	if !m.previewOpen || !ok || m.Preview == nil {
		return nil
	}
	id, container := s.ID, s.ContainerID
	return func() tea.Msg {
		lines, err := m.Preview(container)
		return previewMsg{id: id, lines: lines, err: err}
	}
}

func (m Model) key(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	m.msg = ""
	switch k.String() {
	case "q", "esc", "ctrl+c":
		m.quitting = true
		return m, tea.Quit
	case "up", "k":
		m.move(-1)
		return m, m.capture()
	case "down", "j":
		m.move(1)
		return m, m.capture()
	case "p":
		m.previewOpen = !m.previewOpen
		m.previewFor, m.preview, m.previewErr = "", nil, nil
		return m, m.capture()
	case "i":
		m.Prefs.IdleOpen = !m.Prefs.IdleOpen
		m.savePrefs()
		m.keepCursor()
		return m, m.capture()
	case "a":
		h := nextIdleAfter(m.Prefs.IdleAfter())
		m.Prefs.IdleAfterHours = &h
		m.savePrefs()
		m.keepCursor()
		return m, m.capture()
	case "n":
		return m, m.loadPresets(false, nil, nil)
	case "e":
		if m.EditPresets == nil {
			return m, nil
		}
		return m, m.loadPresets(true, nil, nil)
	case "r":
		if s, ok := m.selected(); ok && m.Names != nil {
			m.naming, m.nameFor = true, s.ID
			m.input = []rune(m.Names.Get(s.ID))
		}
	case "1", "2", "3", "4", "5", "6", "7", "8", "9":
		if s, ok := m.selected(); ok {
			p := int(k.String()[0] - '0')
			if err := m.Prio.Set(s.ID, p); err != nil {
				m.msg = "Cannot save the priority: " + err.Error()
			}
			m.resort()
		}
	case "enter":
		if s, ok := m.selected(); ok && m.Jump != nil {
			id := s.ContainerID
			return m, func() tea.Msg { return jumpMsg{m.Jump(id)} }
		}
	}
	return m, nil
}

// nameKey handles keys while a name is typed: Enter keeps it, an empty name
// brings back Claude Code's own, Escape changes nothing.
func (m Model) nameKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch k.Type {
	case tea.KeyCtrlC:
		m.quitting = true
		return m, tea.Quit
	case tea.KeyEsc:
		// While starting, back to the presets list: nothing starts.
		m.naming, m.starting, m.input = false, false, nil
	case tea.KeyBackspace:
		if len(m.input) > 0 {
			m.input = m.input[:len(m.input)-1]
		}
	case tea.KeyCtrlU:
		m.input = nil
	case tea.KeyCtrlW:
		t := strings.TrimRight(string(m.input), " ")
		m.input = []rune(t[:strings.LastIndex(t, " ")+1])
	case tea.KeyRunes, tea.KeySpace:
		for _, r := range k.Runes {
			if r >= ' ' && r != 0x7f {
				m.input = append(m.input, r)
			}
		}
	case tea.KeyEnter:
		if m.starting {
			return m.start(names.Clean(string(m.input)))
		}
		m.naming = false
		id, name := m.nameFor, string(m.input)
		m.input = nil
		if err := m.Names.Set(id, name); err != nil {
			m.msg = "Cannot save the name: " + err.Error()
			return m, nil
		}
		m.resort()
		// The window gets the name the row shows: the user's, or when cleared
		// Claude's own (if not automatic) or the default name.
		var container string
		name = ""
		for _, r := range m.rows {
			if r.ID == id {
				container, name = r.ContainerID, r.Name
			}
		}
		if m.RenameWindow == nil || name == "" || container == "" {
			return m, nil
		}
		return m, func() tea.Msg { return renamedMsg{m.RenameWindow(container, name)} }
	}
	return m, nil
}

// loadPresets reads the presets for the list; edit opens the editor next.
func (m Model) loadPresets(edit bool, before map[string]bool, editErr error) tea.Cmd {
	if m.Presets == nil {
		return nil
	}
	return func() tea.Msg {
		l, errs, err := m.Presets()
		return presetsMsg{list: l, errs: errs, err: err, edit: edit, before: before, editErr: editErr}
	}
}

// edit suspends the inbox and opens the presets file in the user's editor;
// the list is read again when the editor closes.
func (m Model) edit() tea.Cmd {
	if m.EditPresets == nil {
		return nil
	}
	cmd, err := m.EditPresets()
	if err != nil {
		return func() tea.Msg { return editedMsg{err: err, before: map[string]bool{}} }
	}
	before := map[string]bool{}
	for _, p := range m.plist {
		before[p.Label()] = true
	}
	return tea.ExecProcess(cmd, func(err error) tea.Msg { return editedMsg{err: err, before: before} })
}

// presetsLoaded shows the presets list, and says why it is empty. After an
// edit, the first new preset is selected, ready to start.
func (m Model) presetsLoaded(msg presetsMsg) Model {
	m.choosing, m.plist, m.pcursor, m.msg = true, msg.list, 0, ""
	if msg.before != nil {
		for i, p := range msg.list {
			if !msg.before[p.Label()] {
				m.pcursor = i
				break
			}
		}
	}
	edit := ""
	if m.EditPresets != nil {
		edit = "; e opens it in your editor"
	}
	switch {
	case msg.editErr != nil:
		m.msg = "The editor: " + msg.editErr.Error()
	case os.IsNotExist(msg.err):
		m.msg = fmt.Sprintf("No presets yet. They go in %s, one per line: name folder [claude-docker options], e.g.  %s%s",
			m.PresetsPath, presets.Example, edit)
	case msg.err != nil:
		m.msg = "Cannot read the presets: " + msg.err.Error()
	case len(msg.list) == 0:
		m.msg = fmt.Sprintf("%s has no presets yet; a line looks like:  %s%s", m.PresetsPath, presets.Example, edit)
	case len(msg.errs) > 0:
		m.msg = fmt.Sprintf("Skipped in %s: %v", m.PresetsPath, msg.errs[0])
	}
	return m
}

// chooseKey handles keys while the presets list is shown.
func (m Model) chooseKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch k.String() {
	case "esc", "q":
		m.choosing, m.msg = false, ""
	case "e":
		m.msg = ""
		return m, m.edit()
	case "ctrl+c":
		m.quitting = true
		return m, tea.Quit
	case "up", "k":
		if m.pcursor > 0 {
			m.pcursor--
		}
	case "down", "j":
		if m.pcursor < len(m.plist)-1 {
			m.pcursor++
		}
	case "enter":
		if m.pcursor >= len(m.plist) {
			return m, nil
		}
		m.msg = ""
		if m.Names == nil {
			return m.start("")
		}
		// Ask for a name first; an empty one keeps Claude's.
		m.naming, m.starting, m.input = true, true, nil
	}
	return m, nil
}

// start launches the selected preset; a name given waits for its session.
func (m Model) start(name string) (tea.Model, tea.Cmd) {
	p := m.plist[m.pcursor]
	m.choosing, m.naming, m.starting, m.input, m.msg = false, false, false, nil, ""
	if m.Launch == nil {
		return m, nil
	}
	before := map[string]bool{}
	for _, s := range m.snap.Sessions {
		before[s.ID] = true
	}
	return m, func() tea.Msg {
		pane, err := m.Launch(p, name)
		return launchMsg{name: p.Label(), label: name, pane: pane, before: before, err: err}
	}
}

// resolve drops names that waited too long and looks up the panes of the
// new, unnamed sessions, while names wait for their session.
func (m Model) resolve() (tea.Model, tea.Cmd) {
	kept := m.pending[:0:0]
	for _, p := range m.pending {
		if m.now().Sub(p.since) < PendingFor {
			kept = append(kept, p)
		}
	}
	m.pending = kept
	if len(m.pending) == 0 || m.resolving || m.PaneOf == nil || m.Names == nil {
		return m, nil
	}
	todo := map[string]string{} // session ID → container
	for _, s := range m.snap.Sessions {
		if s.ID == "" || s.ContainerID == "" || m.checked[s.ID] || m.Names.Get(s.ID) != "" {
			continue
		}
		for _, p := range m.pending {
			if !p.before[s.ID] {
				todo[s.ID] = s.ContainerID
			}
		}
	}
	if len(todo) == 0 {
		return m, nil
	}
	m.resolving = true
	return m, func() tea.Msg {
		res := panesMsg{}
		for id, c := range todo {
			pane, err := m.PaneOf(c)
			res[id] = paneResult{pane, err}
		}
		return res
	}
}

// claim gives a waiting name to the new session in its pane. A session not
// in a tmux pane is not looked up again; one whose pane was unclear is.
func (m *Model) claim(res panesMsg) {
	if m.checked == nil {
		m.checked = map[string]bool{}
	}
	for id, r := range res {
		switch {
		case errors.Is(r.err, jump.ErrNoPane), errors.Is(r.err, jump.ErrNoID):
			m.checked[id] = true
			continue
		case r.err != nil:
			continue
		}
		m.checked[id] = true
		for i, p := range m.pending {
			if p.pane != r.pane || p.before[id] {
				continue
			}
			if err := m.Names.Set(id, p.name); err != nil {
				m.msg = "Cannot save the name: " + err.Error()
				break
			}
			m.pending = append(m.pending[:i:i], m.pending[i+1:]...)
			m.resort()
			break
		}
	}
}

// resort orders the rows and keeps the cursor on the same session.
func (m *Model) resort() {
	rows := append([]session.Session(nil), m.snap.Sessions...)
	get := func(string) string { return "" }
	if m.Names != nil {
		get = m.Names.Get
	}
	names.Apply(rows, get, m.defaultPresets())
	order.Sort(rows, m.Prio.Get)
	m.rows = rows
	m.keepCursor()
}

// keepCursor moves the cursor to the first row shown when its session is gone
// or folded away under "Idle".
func (m *Model) keepCursor() {
	if _, ok := m.selected(); !ok {
		if v := m.visible(); len(v) > 0 {
			m.cursorID = v[0].ID
		}
	}
}

// savePrefs keeps the view's settings; a failure is said under the list.
func (m *Model) savePrefs() {
	if m.SavePrefs == nil {
		return
	}
	if err := m.SavePrefs(m.Prefs); err != nil {
		m.msg = "Cannot keep the view settings: " + err.Error()
	}
}

// sections splits the sorted rows as the web page's inbox view does: "Needs
// you" (waiting, and your turn for less than the idle setting), "Agents at
// work" (the rest) and "Idle" (your turn for longer). Each keeps the order.
func (m Model) sections() (needs, work, idle []session.Session) {
	h, now := m.Prefs.IdleAfter(), m.now()
	for _, r := range m.rows {
		switch {
		case isOld(r, h, now):
			idle = append(idle, r)
		case session.NeedsYou(r.Status):
			needs = append(needs, r)
		default:
			work = append(work, r)
		}
	}
	return needs, work, idle
}

// visible are the rows the cursor moves over, in the order shown: "Idle" only
// when it is open.
func (m Model) visible() []session.Session {
	needs, work, idle := m.sections()
	v := append(needs, work...)
	if m.Prefs.IdleOpen {
		v = append(v, idle...)
	}
	return v
}

func (m Model) selected() (session.Session, bool) {
	for _, r := range m.visible() {
		if r.ID == m.cursorID {
			return r, true
		}
	}
	return session.Session{}, false
}

func (m *Model) move(d int) {
	v := m.visible()
	if len(v) == 0 {
		return
	}
	i := -1
	for j, r := range v {
		if r.ID == m.cursorID {
			i = j
		}
	}
	i += d
	if i < 0 {
		i = 0
	}
	if i >= len(v) {
		i = len(v) - 1
	}
	m.cursorID = v[i].ID
}

var (
	title    = lipgloss.NewStyle().Bold(true)
	dim      = lipgloss.NewStyle().Foreground(lipgloss.Color("8"))
	cursor   = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("6"))
	stateSty = map[string]lipgloss.Style{
		session.Waiting:    lipgloss.NewStyle().Foreground(lipgloss.Color("1")).Bold(true),
		session.Idle:       lipgloss.NewStyle().Foreground(lipgloss.Color("3")).Bold(true),
		session.Busy:       lipgloss.NewStyle().Foreground(lipgloss.Color("8")),
		session.Background: lipgloss.NewStyle().Foreground(lipgloss.Color("8")),
	}
	icons = map[string]string{session.Waiting: "●", session.Idle: "→", session.Busy: "…", session.Background: "◷"}
	words = map[string]string{session.Waiting: "waiting", session.Idle: "your turn", session.Busy: "busy", session.Background: "bg tasks"}
)

// View renders the list.
func (m Model) View() string {
	if m.quitting {
		return ""
	}
	var b strings.Builder
	needs, working, idle := m.sections()
	waiting := 0
	for _, r := range needs {
		if r.Status == session.Waiting {
			waiting++
		}
	}
	head := fmt.Sprintf("cc-cockpit · %d waiting · %d your turn", waiting, len(needs)-waiting)
	if len(idle) > 0 {
		head += fmt.Sprintf(" · %d idle", len(idle))
	}
	b.WriteString(title.Render(fmt.Sprintf("%s · %d sessions", head, len(m.rows))))
	if t := m.total(); t != "" {
		b.WriteString(dim.Render(" · " + t))
	}
	if m.snap.Liveness == session.Unknown {
		b.WriteString(dim.Render("  (liveness unknown: ended sessions may show)"))
	}
	b.WriteString("\n\n")
	if m.choosing {
		m.writePresets(&b)
		return b.String()
	}
	if m.err != nil {
		b.WriteString(stateSty[session.Waiting].Render("Feed: "+m.err.Error()) + "\n")
		b.WriteString(dim.Render("Is the feed running? docker ps --filter name=cc-cockpit-feed") + "\n\n")
	}
	if len(m.rows) == 0 && m.err == nil {
		b.WriteString(dim.Render("No Claude Code sessions running.") + "\n")
	}
	if len(m.rows) > 0 {
		b.WriteString(title.Render("Needs you") + "\n")
		if len(needs) == 0 {
			b.WriteString(dim.Render("  Nothing needs you right now.") + "\n")
		}
		m.writeRows(&b, needs)
		if len(working) > 0 {
			b.WriteString("\n" + dim.Render("Agents at work") + "\n")
			m.writeRows(&b, working)
		}
		if len(idle) > 0 {
			// Folded by default: i opens it, a changes after how long.
			fold := "▸ "
			if m.Prefs.IdleOpen {
				fold = "▾ "
			}
			b.WriteString("\n" + dim.Render(fmt.Sprintf("%sIdle (%d) · after %s", fold, len(idle), IdleLabel(m.Prefs.IdleAfter()))) + "\n")
			if m.Prefs.IdleOpen {
				m.writeRows(&b, idle)
			}
		}
	}
	if m.previewOpen {
		m.writePreview(&b)
	}
	b.WriteString("\n")
	if m.naming {
		b.WriteString(title.Render("Name: ") + string(m.input) + cursor.Render("▏") + "\n")
		b.WriteString(dim.Render("enter keep · empty enter gives back the preset's name · esc cancel"))
		return b.String()
	}
	if m.msg != "" {
		b.WriteString(stateSty[session.Waiting].Render(m.msg) + "\n")
	} else if m.Notice != "" {
		b.WriteString(dim.Render(m.Notice) + "\n")
	}
	keys := "enter jump · n new task · e edit presets · p preview · 1-9 priority · ↑↓ move · q close"
	if m.Names != nil {
		keys = "enter jump · n new task · e edit presets · r name · p preview · 1-9 priority · ↑↓ move · q close"
	}
	fold := "i show idle"
	if m.Prefs.IdleOpen {
		fold = "i hide idle"
	}
	b.WriteString(dim.Render(keys) + "\n")
	b.WriteString(dim.Render(fold + " · a idle after " + IdleLabel(m.Prefs.IdleAfter())))
	return b.String()
}

// writePreview writes the last lines of the selected session's pane (H3).
func (m Model) writePreview(b *strings.Builder) {
	s, ok := m.selected()
	if !ok {
		return
	}
	b.WriteString("\n" + dim.Render("── preview: "+orQ(s.Name)+" ── (p closes)") + "\n")
	switch {
	case m.previewFor != s.ID:
		b.WriteString(dim.Render("  …") + "\n")
	case errors.Is(m.previewErr, jump.ErrNoPane):
		b.WriteString(dim.Render("  Nothing to show: this session does not run in a tmux pane.") + "\n")
	case m.previewErr != nil:
		b.WriteString(dim.Render("  Nothing to show: "+m.previewErr.Error()) + "\n")
	case len(m.preview) == 0:
		b.WriteString(dim.Render("  The pane is empty.") + "\n")
	default:
		for _, l := range m.preview {
			if m.width > 4 {
				l = clip(l, m.width-2)
			}
			b.WriteString("  " + l + "\n")
		}
	}
}

// writePresets writes the list to choose a new task from.
func (m Model) writePresets(b *strings.Builder) {
	b.WriteString(title.Render("Start a new task") + "\n")
	for i, p := range m.plist {
		mark := "  "
		if i == m.pcursor {
			mark = cursor.Render("›") + " "
		}
		b.WriteString(fmt.Sprintf("%s%s %s %s\n", mark, pad(clip(p.Label(), 16), 16),
			pad(clip(p.Folder, 50), 50), dim.Render(strings.Join(p.Options, " "))))
	}
	b.WriteString("\n")
	if m.naming && m.starting {
		b.WriteString(title.Render("Name: ") + string(m.input) + cursor.Render("▏") + "\n")
		b.WriteString(dim.Render("enter start · empty enter keeps Claude's name · esc back"))
		return
	}
	if m.msg != "" {
		b.WriteString(stateSty[session.Waiting].Render(m.msg) + "\n")
	}
	keys := "enter start in a new window · ↑↓ move · esc back"
	if m.EditPresets != nil {
		keys = "enter start in a new window · e edit presets · ↑↓ move · esc back"
	}
	b.WriteString(dim.Render(keys))
}

// writeRows writes rows with a marker in front of the selected one, rather
// than a highlighted row: the state colours would cut a highlight apart.
func (m Model) writeRows(b *strings.Builder, rows []session.Session) {
	for _, r := range rows {
		mark := "  "
		if r.ID == m.cursorID {
			mark = cursor.Render("›") + " "
		}
		b.WriteString(mark + m.row(r) + "\n")
		if d := m.details(r); d != "" {
			b.WriteString(strings.Repeat(" ", detailIndent) + dim.Render(d) + "\n")
		}
	}
}

func (m Model) row(r session.Session) string {
	repo, wt := session.Place(r.Cwd)
	place := repo
	if wt != "" {
		place += " ⎇ " + wt
	}
	name := orQ(r.Name)
	icon, word := icons[r.Status], words[r.Status]
	if icon == "" {
		icon, word = "?", orQ(r.Status)
	}
	st := stateSty[r.Status]
	what := ""
	switch r.Status {
	case session.Waiting:
		what = r.WaitingFor
	case session.Background:
		what = waitsOn(r)
	}
	// Pad before styling: escape codes would throw off fmt's widths.
	line := fmt.Sprintf("P%d %s %s %s %s %6s  %s",
		m.Prio.Get(r.ID), st.Render(icon), st.Render(pad(word, wordWidth)),
		pad(clip(name, 26), 26), pad(clip(place, 34), 34), Age(m.now().Sub(r.Since)), what)
	mk := stuckMark(r.Agents)
	if r.Copies > 1 {
		twice := "runs twice"
		if r.Copies > 2 {
			twice = fmt.Sprintf("runs %d times", r.Copies)
		}
		mk = strings.TrimSpace(twice + " " + mk)
	}
	if mk != "" {
		// Clip the marker to what is left of the width (2 for the cursor column).
		if m.width > 0 {
			if left := m.width - 2 - lipgloss.Width(line) - 1; left > 1 {
				mk = clip(mk, left)
			} else {
				mk = ""
			}
		}
		if mk != "" {
			line += " " + stateSty[session.Waiting].Render(mk)
		}
	}
	return line
}

// waitsOn says what a background session waits on: its background tasks and
// its working agents.
func waitsOn(r session.Session) string {
	agents := 0
	for _, a := range r.Agents {
		if session.Working(a.Status) {
			agents++
		}
	}
	var parts []string
	if r.Tasks > 0 {
		parts = append(parts, plural(r.Tasks, "background task"))
	}
	if agents > 0 {
		parts = append(parts, plural(agents, "agent"))
	}
	if len(parts) == 0 {
		return ""
	}
	return "waits on " + strings.Join(parts, " and ")
}

func plural(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}

// stuckMark names the first stuck agent, with +N for more: "stuck? <type>".
func stuckMark(agents []session.Agent) string {
	first, n := "", 0
	for _, a := range agents {
		if !a.Stuck {
			continue
		}
		if n == 0 {
			first = a.Type
			if first == "" {
				first = a.Kind
			}
		}
		n++
	}
	if n == 0 {
		return ""
	}
	mk := strings.TrimRight("stuck? "+first, " ")
	if n > 1 {
		mk += fmt.Sprintf(" +%d", n-1)
	}
	return mk
}

// Width of the state word column: the longest word, "your turn".
const wordWidth = 9

// Age renders a duration short: 45s, 12m, 3h, 2d.
func Age(d time.Duration) string {
	switch {
	case d < 0:
		return "0s"
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	}
}

func orQ(s string) string {
	if s == "" {
		return "?"
	}
	return s
}

func pad(s string, n int) string {
	if len([]rune(s)) >= n {
		return s
	}
	return s + strings.Repeat(" ", n-len([]rune(s)))
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

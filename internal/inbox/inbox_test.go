package inbox

import (
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"cc-cockpit/internal/jump"
	"cc-cockpit/internal/presets"
	"cc-cockpit/internal/session"
)

var now = time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)

type prios map[string]int

func (p prios) Get(id string) int {
	if v, ok := p[id]; ok {
		return v
	}
	return 2
}

func (p prios) Set(id string, v int) error { p[id] = v; return nil }

func sess(id, status string, ago time.Duration) session.Session {
	return session.Session{ID: id, Name: "name-" + id, Cwd: "/workspaces/repo/.claude/worktrees/fix-" + id,
		Status: status, WaitingFor: "input needed", Since: now.Add(-ago), ContainerID: "c-" + id}
}

func newModel(p prios) Model {
	return Model{Prio: p, Now: func() time.Time { return now }, Fetch: func() (session.Snapshot, error) { return session.Snapshot{}, nil }}
}

func send(m Model, msgs ...tea.Msg) (Model, tea.Cmd) {
	var cmd tea.Cmd
	var tm tea.Model = m
	for _, msg := range msgs {
		tm, cmd = tm.Update(msg)
	}
	return tm.(Model), cmd
}

func key(s string) tea.KeyMsg {
	switch s {
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	case "down":
		return tea.KeyMsg{Type: tea.KeyDown}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
}

func rowIDs(m Model) string {
	var ids []string
	for _, r := range m.rows {
		ids = append(ids, r.ID)
	}
	return strings.Join(ids, ",")
}

func TestOrderAndPriorityKey(t *testing.T) {
	p := prios{}
	snap := session.Snapshot{Sessions: []session.Session{
		sess("a", session.Busy, time.Hour), sess("b", session.Waiting, time.Minute), sess("c", session.Waiting, 10*time.Minute),
	}}
	m, _ := send(newModel(p), snapMsg{snap: snap})
	if got := rowIDs(m); got != "c,b,a" {
		t.Fatalf("order %s", got)
	}
	// Select b and raise it to P1: it moves to the top at once.
	m, _ = send(m, key("down"), key("1"))
	if p["b"] != 1 {
		t.Fatalf("priority not stored: %v", p)
	}
	if got := rowIDs(m); got != "b,c,a" {
		t.Fatalf("after P1: %s", got)
	}
	if m.cursorID != "b" {
		t.Fatalf("cursor left its session: %s", m.cursorID)
	}
	// Lower b to P9: below c (P2) in the same state.
	m, _ = send(m, key("9"))
	if p["b"] != 9 {
		t.Fatalf("P9 not stored: %v", p)
	}
	if got := rowIDs(m); got != "c,b,a" {
		t.Fatalf("after P9: %s", got)
	}
	if !strings.Contains(m.View(), "P9 ") {
		t.Fatalf("P9 not shown:\n%s", m.View())
	}
}

func TestLiveUpdateKeepsCursor(t *testing.T) {
	m, _ := send(newModel(prios{}), snapMsg{snap: session.Snapshot{Sessions: []session.Session{
		sess("a", session.Waiting, time.Minute), sess("b", session.Busy, time.Minute),
	}}})
	m, _ = send(m, key("down")) // on b
	// b changes from busy to waiting, for longer than a: it moves to the top.
	m, _ = send(m, snapMsg{snap: session.Snapshot{Sessions: []session.Session{
		sess("a", session.Waiting, time.Minute), sess("b", session.Waiting, 5*time.Minute),
	}}})
	if got := rowIDs(m); got != "b,a" {
		t.Fatalf("order %s", got)
	}
	if m.cursorID != "b" {
		t.Fatalf("cursor moved to %s", m.cursorID)
	}
}

// Spec "Jump to a session": Enter jumps and the home window stays open.
func TestEnterJumpsAndInboxStays(t *testing.T) {
	var jumped string
	m := newModel(prios{})
	m.Jump = func(id string) error { jumped = id; return nil }
	m, _ = send(m, snapMsg{snap: session.Snapshot{Sessions: []session.Session{sess("a", session.Waiting, 0)}}})
	m, cmd := send(m, key("enter"))
	if cmd == nil {
		t.Fatal("enter gave no command")
	}
	m, cmd = send(m, cmd())
	if jumped != "c-a" {
		t.Fatalf("jumped to %q", jumped)
	}
	if cmd != nil || m.quitting {
		t.Fatal("the inbox should stay open after a jump")
	}
}

func TestEnterCannotJumpStaysOpen(t *testing.T) {
	m := newModel(prios{})
	m.Jump = func(string) error { return errors.New("this session does not run in a tmux pane") }
	m, _ = send(m, snapMsg{snap: session.Snapshot{Sessions: []session.Session{sess("a", session.Waiting, 0)}}})
	m, cmd := send(m, key("enter"))
	m, cmd = send(m, cmd())
	if cmd != nil {
		t.Fatal("should stay open")
	}
	if !strings.Contains(m.View(), "Cannot jump there: this session does not run in a tmux pane") {
		t.Fatalf("no message in view:\n%s", m.View())
	}
}

// run executes a command and feeds its message back, as Bubble Tea would.
func run(m Model, cmd tea.Cmd) Model {
	if cmd == nil {
		return m
	}
	m, _ = send(m, cmd())
	return m
}

// Spec "Read the question without going there": closed at start, p opens,
// it follows the selection, p closes.
func TestPreview(t *testing.T) {
	asked := []string{}
	m := newModel(prios{})
	m.Preview = func(container string) ([]string, error) {
		asked = append(asked, container)
		return []string{"Do you want to push?", "1. Yes"}, nil
	}
	m, _ = send(m, snapMsg{snap: session.Snapshot{Sessions: []session.Session{
		sess("a", session.Waiting, time.Minute), sess("b", session.Idle, time.Minute),
	}}})
	if strings.Contains(m.View(), "preview") && strings.Contains(m.View(), "Do you want") {
		t.Fatal("preview should be closed at start")
	}
	m, cmd := send(m, key("p"))
	m = run(m, cmd)
	v := m.View()
	if !strings.Contains(v, "── preview: name-a") || !strings.Contains(v, "Do you want to push?") {
		t.Fatalf("preview not shown:\n%s", v)
	}
	m, cmd = send(m, key("down"))
	m = run(m, cmd)
	if asked[len(asked)-1] != "c-b" || !strings.Contains(m.View(), "── preview: name-b") {
		t.Fatalf("preview does not follow the selection: %v\n%s", asked, m.View())
	}
	m, _ = send(m, key("p"))
	if strings.Contains(m.View(), "Do you want to push?") {
		t.Fatal("p should close the preview")
	}
	// The preview is refreshed on every tick while open, not while closed.
	n := len(asked)
	_, cmd = send(m, tickMsg{})
	if cmd == nil {
		t.Fatal("tick gave no command")
	}
	if len(asked) != n {
		t.Fatal("closed preview was refreshed")
	}
}

// Spec "Session outside tmux": the preview says why there is nothing.
func TestPreviewOutsideTmux(t *testing.T) {
	m := newModel(prios{})
	m.Preview = func(string) ([]string, error) { return nil, jump.ErrNoPane }
	m, _ = send(m, snapMsg{snap: session.Snapshot{Sessions: []session.Session{sess("a", session.Idle, 0)}}})
	m, cmd := send(m, key("p"))
	m = run(m, cmd)
	if !strings.Contains(m.View(), "does not run in a tmux pane") {
		t.Fatalf("view:\n%s", m.View())
	}
}

// Spec "Start the next task" and "Change of mind".
func TestNewTask(t *testing.T) {
	var started string
	m := newModel(prios{})
	m.PresetsPath = "/cfg/presets"
	m.Presets = func() ([]presets.Preset, []error, error) {
		return []presets.Preset{{Name: "shop", Folder: "/p/shop", Options: []string{"--gh"}}, {Name: "cockpit", Folder: "/p/cc"}}, nil, nil
	}
	m.Launch = func(p presets.Preset, name string) (string, error) { started = p.Name; return "%1", nil }

	m, cmd := send(m, key("n"))
	m = run(m, cmd)
	if v := m.View(); !strings.Contains(v, "Start a new task") || !strings.Contains(v, "shop") || !strings.Contains(v, "--gh") {
		t.Fatalf("presets not shown:\n%s", v)
	}
	m, _ = send(m, key("esc"))
	if m.choosing || m.quitting || started != "" {
		t.Fatal("escape should go back without starting or quitting")
	}
	m, cmd = send(m, key("n"))
	m = run(m, cmd)
	m, _ = send(m, key("down"))
	m, cmd = send(m, key("enter"))
	m = run(m, cmd)
	if started != "cockpit" || m.choosing {
		t.Fatalf("started %q, choosing %v", started, m.choosing)
	}
}

// Spec "No presets file".
func TestNewTaskWithoutPresets(t *testing.T) {
	m := newModel(prios{})
	m.PresetsPath = "/cfg/presets"
	m.Presets = func() ([]presets.Preset, []error, error) { return nil, nil, os.ErrNotExist }
	m.EditPresets = func() (*exec.Cmd, error) { return exec.Command("true"), nil }
	m, cmd := send(m, key("n"))
	m = run(m, cmd)
	v := m.View()
	if !strings.Contains(v, "/cfg/presets") || !strings.Contains(v, presets.Example) || !strings.Contains(v, "e opens it") {
		t.Fatalf("view:\n%s", v)
	}
	m, _ = send(m, key("enter")) // nothing to start
	m, _ = send(m, key("esc"))
	if m.choosing || m.quitting {
		t.Fatal("escape should go back")
	}
}

// Spec "Add a preset from the inbox": e opens the editor; when it closes,
// the list is read again with the new preset selected.
func TestEditPresets(t *testing.T) {
	file := []presets.Preset{{Name: "shop", Folder: "/p/shop"}, {Name: "cockpit", Folder: "/p/cc"}}
	var started string
	opened := 0
	m := newModel(prios{})
	m.PresetsPath = "/cfg/presets"
	m.Presets = func() ([]presets.Preset, []error, error) { return file, nil, nil }
	m.EditPresets = func() (*exec.Cmd, error) { opened++; return exec.Command("true"), nil }
	m.Launch = func(p presets.Preset, name string) (string, error) { started = p.Name; return "%1", nil }

	// From the sessions: e loads the list, then opens the editor.
	m, cmd := send(m, key("e"))
	m, cmd = send(m, cmd())
	if !m.choosing || opened != 1 || cmd == nil {
		t.Fatalf("choosing %v, opened %d", m.choosing, opened)
	}
	// The user adds "infra" in the middle; the editor closes.
	file = []presets.Preset{file[0], {Name: "infra", Folder: "/p/infra"}, file[1]}
	m, cmd = send(m, editedMsg{before: map[string]bool{"shop": true, "cockpit": true}})
	m = run(m, cmd)
	if !m.choosing || len(m.plist) != 3 || m.plist[m.pcursor].Name != "infra" {
		t.Fatalf("cursor on %d of %+v", m.pcursor, m.plist)
	}
	m, cmd = send(m, key("enter"))
	m = run(m, cmd)
	if started != "infra" {
		t.Fatalf("started %q", started)
	}

	// From the list: e opens the editor at once.
	m, cmd = send(m, key("n"))
	m = run(m, cmd)
	if _, cmd = send(m, key("e")); cmd == nil || opened != 2 {
		t.Fatalf("e in the list: opened %d", opened)
	}
}

func TestEditorErrorShown(t *testing.T) {
	m := newModel(prios{})
	m.PresetsPath = "/cfg/presets"
	m.Presets = func() ([]presets.Preset, []error, error) { return nil, nil, nil }
	m.EditPresets = func() (*exec.Cmd, error) { return nil, errors.New("read-only") }
	m, cmd := send(m, key("e"))
	m, cmd = send(m, cmd()) // list loaded, editor fails
	m, cmd = send(m, cmd()) // editedMsg
	m = run(m, cmd)
	if !strings.Contains(m.View(), "The editor: read-only") {
		t.Fatal(m.View())
	}
}

func TestLaunchErrorShown(t *testing.T) {
	m := newModel(prios{})
	m, _ = send(m, launchMsg{name: "shop", err: errors.New("no tmux")})
	if !strings.Contains(m.View(), "Cannot start shop: no tmux") {
		t.Fatal(m.View())
	}
}

func TestCloseKeys(t *testing.T) {
	for _, k := range []string{"q", "esc"} {
		_, cmd := send(newModel(prios{}), key(k))
		if cmd == nil || !isQuit(cmd) {
			t.Errorf("%s does not close", k)
		}
	}
}

// Spec scenario "Idle session": a session that finished its turn 20 minutes
// ago says "your turn" with 20m, distinct from a waiting row.
func TestIdleIsYourTurn(t *testing.T) {
	m, _ := send(newModel(prios{}), snapMsg{snap: session.Snapshot{Sessions: []session.Session{
		sess("a", session.Waiting, time.Minute), sess("b", session.Idle, 20*time.Minute),
	}}})
	lines := strings.Split(m.View(), "\n")
	var idleRow string
	for _, l := range lines {
		if strings.Contains(l, "name-b") {
			idleRow = l
		}
	}
	if !strings.Contains(idleRow, "your turn") || !strings.Contains(idleRow, "20m") || strings.Contains(idleRow, "waiting") {
		t.Fatalf("idle row: %q", idleRow)
	}
	if !strings.Contains(lines[0], "1 waiting · 1 your turn · 2 sessions") {
		t.Fatalf("header: %q", lines[0])
	}
}

// section returns the name of the section a session's row is shown under.
func section(view, name string) string {
	current := ""
	for _, l := range strings.Split(view, "\n") {
		switch {
		case strings.HasPrefix(l, "Needs you"):
			current = "Needs you"
		case strings.HasPrefix(l, "Agents at work"):
			current = "Agents at work"
		case strings.HasPrefix(l, "▸ Idle"), strings.HasPrefix(l, "▾ Idle"):
			current = "Idle"
		case strings.Contains(l, name):
			return current
		}
	}
	return ""
}

// Spec scenario "A session starts working": your turn under "Needs you",
// busy under "Agents at work".
func TestSessionMovesBetweenSections(t *testing.T) {
	m, _ := send(newModel(prios{}), snapMsg{snap: session.Snapshot{Sessions: []session.Session{
		sess("a", session.Idle, time.Minute), sess("b", session.Busy, time.Minute), sess("c", "", time.Minute),
	}}})
	v := m.View()
	if got := section(v, "name-a"); got != "Needs you" {
		t.Fatalf("idle session under %q:\n%s", got, v)
	}
	for _, n := range []string{"name-b", "name-c"} {
		if got := section(v, n); got != "Agents at work" {
			t.Fatalf("%s under %q:\n%s", n, got, v)
		}
	}
	m, _ = send(m, snapMsg{snap: session.Snapshot{Sessions: []session.Session{
		sess("a", session.Busy, 0), sess("b", session.Busy, time.Minute),
	}}})
	if got := section(m.View(), "name-a"); got != "Agents at work" {
		t.Fatalf("answered session under %q:\n%s", got, m.View())
	}
}

// Spec scenario "Claude waits on background tasks": not "your turn", not
// counted, under "Agents at work" with the number of tasks.
func TestBackgroundIsNotYourTurn(t *testing.T) {
	bg := sess("a", session.Background, 3*time.Minute)
	bg.Tasks = 2
	m, _ := send(newModel(prios{}), snapMsg{snap: session.Snapshot{Sessions: []session.Session{bg}}})
	v := m.View()
	if section(v, "name-a") != "Agents at work" || !strings.Contains(v, "0 your turn") ||
		!strings.Contains(v, "bg tasks") || !strings.Contains(v, "waits on 2 background tasks") {
		t.Fatalf("view:\n%s", v)
	}
}

// Spec scenario "Nothing needs the user".
func TestNothingNeedsYou(t *testing.T) {
	m, _ := send(newModel(prios{}), snapMsg{snap: session.Snapshot{Sessions: []session.Session{
		sess("a", session.Busy, time.Minute),
	}}})
	v := m.View()
	if !strings.Contains(v, "Nothing needs you") || section(v, "name-a") != "Agents at work" {
		t.Fatalf("view:\n%s", v)
	}
}

// The cursor is a marker in front of exactly one row.
func TestCursorMarker(t *testing.T) {
	m, _ := send(newModel(prios{}), snapMsg{snap: session.Snapshot{Sessions: []session.Session{
		sess("a", session.Waiting, time.Minute), sess("b", session.Idle, time.Minute),
	}}})
	m, _ = send(m, key("down"))
	marked := 0
	for _, l := range strings.Split(m.View(), "\n") {
		if strings.Contains(l, "›") {
			marked++
			if !strings.Contains(l, "name-b") {
				t.Fatalf("marker on the wrong row: %q", l)
			}
		}
	}
	if marked != 1 {
		t.Fatalf("%d rows marked", marked)
	}
}

func TestRowShowsWhatMatters(t *testing.T) {
	m, _ := send(newModel(prios{"a": 1}), snapMsg{snap: session.Snapshot{Sessions: []session.Session{
		sess("a", session.Waiting, 4*time.Minute), sess("b", session.Busy, time.Minute),
	}}})
	v := m.View()
	for _, want := range []string{"P1", "waiting", "name-a", "repo ⎇ fix-a", "4m", "input needed", "1 waiting · 0 your turn · 2 sessions"} {
		if !strings.Contains(v, want) {
			t.Errorf("view lacks %q:\n%s", want, v)
		}
	}
	// "input needed" only on the waiting row.
	if strings.Count(v, "input needed") != 1 {
		t.Errorf("waitingFor shown on a non-waiting row:\n%s", v)
	}
}

func TestFeedErrorShown(t *testing.T) {
	m, _ := send(newModel(prios{}), snapMsg{err: errors.New("feed not reachable")})
	if !strings.Contains(m.View(), "feed not reachable") {
		t.Fatal(m.View())
	}
}

func TestAge(t *testing.T) {
	for d, want := range map[time.Duration]string{
		30 * time.Second: "30s", 12 * time.Minute: "12m", 3 * time.Hour: "3h", 72 * time.Hour: "3d", -time.Second: "0s",
	} {
		if got := Age(d); got != want {
			t.Errorf("Age(%v) = %s, want %s", d, got, want)
		}
	}
}

func isQuit(cmd tea.Cmd) bool {
	_, ok := cmd().(tea.QuitMsg)
	return ok
}

type nameStore map[string]string

func (n nameStore) Get(id string) string { return n[id] }
func (n nameStore) Set(id, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		delete(n, id)
	} else {
		n[id] = name
	}
	return nil
}

func typeText(s string) []tea.Msg {
	var msgs []tea.Msg
	for _, r := range s {
		if r == ' ' {
			msgs = append(msgs, tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}})
			continue
		}
		msgs = append(msgs, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	return msgs
}

func TestNameASession(t *testing.T) {
	names := nameStore{}
	var renamed []string
	m := newModel(prios{})
	m.Names = names
	m.RenameWindow = func(container, name string) error {
		renamed = append(renamed, container+"="+name)
		return nil
	}
	snap := session.Snapshot{Sessions: []session.Session{sess("a", session.Idle, time.Minute)}}
	m, _ = send(m, snapMsg{snap: snap}, key("r"))
	if !m.naming || !strings.Contains(m.View(), "Name: ") {
		t.Fatalf("r did not ask for a name:\n%s", m.View())
	}
	// Keys like q, j and 1 are text while typing, not commands.
	m, _ = send(m, typeText("q1 login j")...)
	m, cmd := send(m, tea.KeyMsg{Type: tea.KeyBackspace}, key("enter"))
	if names["a"] != "q1 login" {
		t.Fatalf("stored %q", names["a"])
	}
	if m.rows[0].Name != "q1 login" || !strings.Contains(m.View(), "q1 login") {
		t.Fatalf("row shows %q", m.rows[0].Name)
	}
	run(m, cmd)
	if strings.Join(renamed, ",") != "c-a=q1 login" {
		t.Fatalf("window renamed %v", renamed)
	}
	// The name stays over the next refresh.
	m, _ = send(m, snapMsg{snap: snap})
	if m.rows[0].Name != "q1 login" {
		t.Fatalf("after refresh %q", m.rows[0].Name)
	}
	// r again starts from the name; clearing it brings back Claude's own name
	// (not automatic), and the tmux window follows the row.
	renamed = nil
	m, _ = send(m, key("r"))
	if string(m.input) != "q1 login" {
		t.Fatalf("input %q", string(m.input))
	}
	m, cmd = send(m, tea.KeyMsg{Type: tea.KeyCtrlU}, key("enter"))
	if _, ok := names["a"]; ok || m.rows[0].Name != "name-a" || cmd == nil {
		t.Fatalf("not cleared: %v %q", names, m.rows[0].Name)
	}
	run(m, cmd)
	if strings.Join(renamed, ",") != "c-a=name-a" {
		t.Fatalf("window after clear: %v", renamed)
	}
}

func TestClearedNameShowsAndRenamesToPreset(t *testing.T) {
	names := nameStore{"a": "mine"}
	var renamed []string
	m := newModel(prios{})
	m.Names = names
	m.Presets = func() ([]presets.Preset, []error, error) {
		return []presets.Preset{{Name: "shop", Folder: "/home/me/web-shop"}, {Name: "shop-2", Folder: "/x/web-shop"}}, nil, nil
	}
	m.RenameWindow = func(container, name string) error { renamed = append(renamed, container+"="+name); return nil }
	a := session.Session{ID: "a", Name: "web-shop-1d", Cwd: "/workspaces/web-shop", Status: session.Idle, ContainerID: "c-a", Since: now}
	b := session.Session{ID: "b", Name: "web-shop-1d", Cwd: "/workspaces/web-shop", Status: session.Idle, ContainerID: "c-b", Since: now.Add(-time.Minute)}
	m, _ = send(m, snapMsg{snap: session.Snapshot{Sessions: []session.Session{a, b}}})
	rowOf := func(id string) session.Session {
		for _, r := range m.rows {
			if r.ID == id {
				return r
			}
		}
		return session.Session{}
	}
	if rowOf("a").Name != "mine" || rowOf("b").Name != "shop" {
		t.Fatalf("rows %q %q", rowOf("a").Name, rowOf("b").Name)
	}
	if v := m.View(); strings.Contains(v, "web-shop-1d") {
		t.Fatalf("automatic name shows:\n%s", v)
	}
	m.cursorID = "a"
	m, cmd := send(m, key("r"), tea.KeyMsg{Type: tea.KeyCtrlU}, key("enter"))
	if r := rowOf("a"); r.Name != "shop" || r.Named {
		t.Fatalf("row after clear %+v", r)
	}
	run(m, cmd)
	if strings.Join(renamed, ",") != "c-a=shop" {
		t.Fatalf("window %v", renamed)
	}
	// No presets file: the repo's name.
	m.Presets = func() ([]presets.Preset, []error, error) { return nil, nil, os.ErrNotExist }
	m, _ = send(m, snapMsg{snap: session.Snapshot{Sessions: []session.Session{a, b}}})
	if rowOf("a").Name != "web-shop" {
		t.Fatalf("no presets: %q", rowOf("a").Name)
	}
}

func TestNameEscapeChangesNothing(t *testing.T) {
	names := nameStore{"a": "old"}
	m := newModel(prios{})
	m.Names = names
	snap := session.Snapshot{Sessions: []session.Session{sess("a", session.Idle, time.Minute)}}
	m, _ = send(m, snapMsg{snap: snap}, key("r"))
	m, _ = send(m, typeText("new")...)
	m, cmd := send(m, key("esc"))
	if m.naming || names["a"] != "old" || cmd != nil {
		t.Fatalf("naming %v, names %v", m.naming, names)
	}
}

func TestNoNamingWithoutStore(t *testing.T) {
	m := newModel(prios{})
	snap := session.Snapshot{Sessions: []session.Session{sess("a", session.Idle, time.Minute)}}
	m, _ = send(m, snapMsg{snap: snap}, key("r"))
	if m.naming || strings.Contains(m.View(), "r name") {
		t.Fatal("offered naming without a store")
	}
}

func presetModel(names nameStore, started *[]string) Model {
	m := newModel(prios{})
	m.Names = names
	m.Presets = func() ([]presets.Preset, []error, error) {
		return []presets.Preset{{Name: "shop", Folder: "/p/shop"}}, nil, nil
	}
	m.Launch = func(p presets.Preset, name string) (string, error) {
		*started = append(*started, p.Name+"="+name)
		return "%9", nil
	}
	return m
}

// Spec "Name the new task": the name is asked before the start, names the
// window, and goes to the session that appears in that pane.
func TestNameAtStart(t *testing.T) {
	names := nameStore{}
	var started, asked []string
	m := presetModel(names, &started)
	m.PaneOf = func(c string) (string, error) {
		asked = append(asked, c)
		if c == "c-new" {
			return "%9", nil
		}
		return "%2", nil
	}
	old := session.Snapshot{Sessions: []session.Session{sess("old", session.Idle, time.Hour)}}
	m, _ = send(m, snapMsg{snap: old}, key("n"))
	m, cmd := send(m, key("n"))
	m = run(m, cmd)
	m, cmd = send(m, key("enter"))
	if cmd != nil || len(started) != 0 || !strings.Contains(m.View(), "keeps Claude's name") {
		t.Fatalf("did not ask for a name first:\n%s", m.View())
	}
	m, _ = send(m, typeText("fix login")...)
	m, cmd = send(m, key("enter"))
	m = run(m, cmd)
	if strings.Join(started, ",") != "shop=fix login" || m.choosing || m.naming {
		t.Fatalf("started %v", started)
	}
	// The new session shows up; the old one is not looked up.
	both := session.Snapshot{Sessions: append(old.Sessions, sess("new", session.Idle, 0))}
	m, cmd = send(m, snapMsg{snap: both})
	m = run(m, cmd)
	if names["new"] != "fix login" || names["old"] != "" || strings.Join(asked, ",") != "c-new" {
		t.Fatalf("names %v, asked %v", names, asked)
	}
	if !strings.Contains(m.View(), "fix login") || len(m.pending) != 0 {
		t.Fatalf("view:\n%s", m.View())
	}
	// Nothing waits any more: no more lookups.
	if _, cmd = send(m, snapMsg{snap: both}); cmd != nil {
		t.Fatal("looked up again")
	}
}

// Spec "Keep Claude's name": an empty name starts the task as before.
func TestEmptyNameAtStart(t *testing.T) {
	names := nameStore{}
	var started []string
	m := presetModel(names, &started)
	m.PaneOf = func(string) (string, error) { t.Fatal("looked up a pane"); return "", nil }
	m, cmd := send(m, key("n"))
	m = run(m, cmd)
	m, _ = send(m, key("enter"))
	m, cmd = send(m, key("enter"))
	m = run(m, cmd)
	if strings.Join(started, ",") != "shop=" || len(m.pending) != 0 {
		t.Fatalf("started %v, pending %v", started, m.pending)
	}
	m, _ = send(m, snapMsg{snap: session.Snapshot{Sessions: []session.Session{sess("new", session.Idle, 0)}}})
	if len(names) != 0 {
		t.Fatalf("names %v", names)
	}
}

// Escape at the name goes back to the presets; nothing starts.
func TestEscapeAtStartName(t *testing.T) {
	var started []string
	m := presetModel(nameStore{}, &started)
	m, cmd := send(m, key("n"))
	m = run(m, cmd)
	m, _ = send(m, key("enter"))
	m, _ = send(m, typeText("x")...)
	m, cmd = send(m, key("esc"))
	if cmd != nil || len(started) != 0 || !m.choosing || m.naming {
		t.Fatalf("started %v, choosing %v", started, m.choosing)
	}
}

// A name waits PendingFor at most; an unclear pane is looked up again, a
// session outside tmux is not.
func TestPendingNameExpires(t *testing.T) {
	names := nameStore{}
	var started []string
	m := presetModel(names, &started)
	t0 := now
	m.Now = func() time.Time { return t0 }
	results := map[string]error{"c-a": jump.ErrAmbiguous, "c-b": jump.ErrNoPane}
	lookups := 0
	m.PaneOf = func(c string) (string, error) { lookups++; return "", results[c] }
	m, cmd := send(m, key("n"))
	m = run(m, cmd)
	m, _ = send(m, key("enter"))
	m, _ = send(m, typeText("x")...)
	m, cmd = send(m, key("enter"))
	m = run(m, cmd)
	snap := session.Snapshot{Sessions: []session.Session{sess("a", session.Idle, 0), sess("b", session.Idle, 0)}}
	m, cmd = send(m, snapMsg{snap: snap})
	m = run(m, cmd)
	if lookups != 2 {
		t.Fatalf("lookups %d", lookups)
	}
	m, cmd = send(m, snapMsg{snap: snap})
	m = run(m, cmd)
	if lookups != 3 {
		t.Fatalf("lookups %d, want only a again", lookups)
	}
	t0 = t0.Add(PendingFor)
	if m, cmd = send(m, snapMsg{snap: snap}); cmd != nil || len(m.pending) != 0 || len(names) != 0 {
		t.Fatalf("pending %v", m.pending)
	}
}

func TestStuckAgentMarker(t *testing.T) {
	a := sess("a", session.Background, time.Minute)
	a.Agents = []session.Agent{
		{Type: "Explore", Kind: "subagent", Status: "running"},
		{Type: "Plan", Kind: "subagent", Status: "running", Stuck: true},
		{Type: "worker", Kind: "teammate", Status: "busy", Stuck: true},
	}
	b := sess("b", session.Background, time.Minute)
	b.Agents = []session.Agent{{Type: "Plan", Kind: "subagent", Status: "running", Stuck: true}}
	c := sess("c", session.Background, time.Minute)
	c.Agents = []session.Agent{{Type: "Explore", Kind: "subagent", Status: "running"}}
	m, _ := send(newModel(prios{}), snapMsg{snap: session.Snapshot{Sessions: []session.Session{a, b, c}}})
	v := m.View()
	if !strings.Contains(v, "stuck? Plan +1") || !strings.Contains(v, "stuck? Plan\n") {
		t.Errorf("markers missing:\n%s", v)
	}
	if strings.Count(v, "stuck?") != 2 {
		t.Errorf("want two markers, a session without stuck agents got one:\n%s", v)
	}
}

func TestStuckMarkerClipsToWidth(t *testing.T) {
	a := sess("a", session.Background, time.Minute)
	a.Agents = []session.Agent{{Type: "a-very-long-agent-type-name", Status: "running", Stuck: true}}
	m, _ := send(newModel(prios{}), tea.WindowSizeMsg{Width: 120, Height: 30}, snapMsg{snap: session.Snapshot{Sessions: []session.Session{a}}})
	for _, l := range strings.Split(m.View(), "\n") {
		if strings.Contains(l, "stuck?") && lipgloss.Width(l) > 120 {
			t.Errorf("row wider than the terminal (%d): %q", lipgloss.Width(l), l)
		}
	}
	m, _ = send(m, tea.WindowSizeMsg{Width: 40, Height: 30})
	if strings.Contains(m.View(), "stuck?") {
		t.Errorf("marker shown with no room left:\n%s", m.View())
	}
}

func TestWaitsOn(t *testing.T) {
	cases := []struct {
		s    session.Session
		want string
	}{
		{session.Session{Tasks: 1}, "waits on 1 background task"},
		{session.Session{Tasks: 2}, "waits on 2 background tasks"},
		{session.Session{Agents: []session.Agent{{Status: "busy"}, {Status: "idle"}}}, "waits on 1 agent"},
		{session.Session{Tasks: 1, Agents: []session.Agent{{Status: "unknown"}, {Status: "running"}}}, "waits on 1 background task and 2 agents"},
	}
	for _, c := range cases {
		if got := waitsOn(c.s); got != c.want {
			t.Errorf("%+v: %q, want %q", c.s, got, c.want)
		}
	}
}

func TestRunsTwiceMarker(t *testing.T) {
	a := sess("a", "unknown", time.Minute)
	a.Copies = 2
	b := sess("pid::1184", "unknown", time.Minute)
	b.Copies, b.CopyOf = 2, "a"
	c := sess("c", session.Idle, time.Minute)
	m, _ := send(newModel(prios{}), snapMsg{snap: session.Snapshot{Sessions: []session.Session{a, b, c}}})
	if v := m.View(); strings.Count(v, "runs twice") != 2 {
		t.Errorf("want the marker on both copies only:\n%s", v)
	}
}

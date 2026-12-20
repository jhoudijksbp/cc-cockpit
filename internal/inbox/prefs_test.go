package inbox

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"cc-cockpit/internal/session"
)

func idleSnap() snapMsg {
	return snapMsg{snap: session.Snapshot{Sessions: []session.Session{
		sess("a", session.Waiting, time.Minute), sess("b", session.Idle, 20*time.Minute),
		sess("c", session.Busy, time.Minute), sess("d", session.Idle, 5*time.Hour),
	}}}
}

// Spec scenario "A your-turn session goes idle": your turn for longer than the
// setting is under the folded "Idle", not under "Needs you".
func TestOldYourTurnIsIdle(t *testing.T) {
	m, _ := send(newModel(prios{}), idleSnap())
	v := m.View()
	if got := section(v, "name-b"); got != "Needs you" {
		t.Fatalf("fresh your turn under %q:\n%s", got, v)
	}
	if strings.Contains(v, "name-d") {
		t.Fatalf("folded idle session shown:\n%s", v)
	}
	if !strings.Contains(v, "▸ Idle (1) · after 4h") {
		t.Fatalf("no folded Idle section:\n%s", v)
	}
	if first := strings.Split(v, "\n")[0]; !strings.Contains(first, "1 waiting · 1 your turn · 1 idle · 4 sessions") {
		t.Fatalf("header: %q", first)
	}
	// The cursor skips the folded rows.
	m, _ = send(m, key("down"), key("down"), key("down"))
	if m.cursorID != "c" {
		t.Fatalf("cursor on %s", m.cursorID)
	}
}

// Spec scenario "Open the Idle section": i opens and closes it, the cursor
// reaches its rows and leaves them when it closes.
func TestIdleFolds(t *testing.T) {
	var saved []Prefs
	m := newModel(prios{})
	m.SavePrefs = func(p Prefs) error { saved = append(saved, p); return nil }
	m, _ = send(m, idleSnap(), key("i"))
	v := m.View()
	if got := section(v, "name-d"); got != "Idle" || !strings.Contains(v, "▾ Idle (1)") || !strings.Contains(v, "i hide idle") {
		t.Fatalf("open Idle:\n%s", v)
	}
	m, _ = send(m, key("down"), key("down"), key("down"))
	if m.cursorID != "d" {
		t.Fatalf("cursor on %s", m.cursorID)
	}
	m, _ = send(m, key("i"))
	if m.cursorID != "a" || strings.Contains(m.View(), "name-d") {
		t.Fatalf("closed: cursor %s\n%s", m.cursorID, m.View())
	}
	if len(saved) != 2 || !saved[0].IdleOpen || saved[1].IdleOpen {
		t.Fatalf("saved %+v", saved)
	}
}

// Spec scenario "Change after how long": a goes through 1h, 4h, 12h, 24h, never.
func TestIdleAfterCycles(t *testing.T) {
	var saved []Prefs
	m := newModel(prios{})
	m.SavePrefs = func(p Prefs) error { saved = append(saved, p); return nil }
	m, _ = send(m, idleSnap())
	want := []string{"12h", "24h", "never", "1h", "4h"}
	for i, w := range want {
		m, _ = send(m, key("a"))
		if !strings.Contains(m.View(), "a idle after "+w) {
			t.Fatalf("step %d: want %s\n%s", i, w, m.View())
		}
		if got := IdleLabel(*saved[i].IdleAfterHours); got != w {
			t.Fatalf("step %d saved %s", i, got)
		}
		switch w {
		case "never", "12h", "24h":
			if section(m.View(), "name-d") != "Needs you" {
				t.Fatalf("%s: 5h your turn not under Needs you:\n%s", w, m.View())
			}
		case "1h":
			if !strings.Contains(m.View(), "▸ Idle (1) · after 1h") {
				t.Fatalf("1h: \n%s", m.View())
			}
		}
	}
}

func TestSaveErrorShown(t *testing.T) {
	m := newModel(prios{})
	m.SavePrefs = func(Prefs) error { return errors.New("disk full") }
	m, _ = send(m, idleSnap(), key("i"))
	if !strings.Contains(m.View(), "Cannot keep the view settings: disk full") {
		t.Fatalf("view:\n%s", m.View())
	}
}

func TestUnknownAgeIsNotIdle(t *testing.T) {
	s := sess("a", session.Idle, 0)
	s.Since = time.Time{}
	if isOld(s, 4, now) {
		t.Fatal("unknown age counted as idle")
	}
}

func TestPrefsFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", PrefsFileName)
	if p := LoadPrefs(path); p.IdleAfter() != DefaultIdleAfter || p.IdleOpen {
		t.Fatalf("missing file: %+v", p)
	}
	h := 0.0
	if err := SavePrefs(path, Prefs{IdleAfterHours: &h, IdleOpen: true}); err != nil {
		t.Fatal(err)
	}
	p := LoadPrefs(path)
	if p.IdleAfter() != 0 || !p.IdleOpen {
		t.Fatalf("read back %+v", p)
	}
}

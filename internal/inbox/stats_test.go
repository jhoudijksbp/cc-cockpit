package inbox

import (
	"strings"
	"testing"
	"time"

	"cc-cockpit/internal/cost"
	"cc-cockpit/internal/session"
	"cc-cockpit/internal/transcript"
)

// withStats gives a session stats: 446,500 output tokens, which is $8.93 for
// claude-opus-5-5 at the built-in $20 per million.
func withStats(s session.Session, model string) session.Session {
	s.Stats = &transcript.Stats{
		Title: "Add the inbox", Branch: "add-hub", Model: model, Effort: "high", Context: 463_000,
		Usage: map[string]transcript.Usage{model: {Output: 446_500}},
	}
	return s
}

// Spec scenario "Row with stats".
func TestRowWithStats(t *testing.T) {
	m := newModel(prios{})
	m.Prices = cost.Builtin()
	m, _ = send(m, snapMsg{snap: session.Snapshot{Sessions: []session.Session{
		withStats(sess("a", session.Idle, time.Minute), "claude-opus-5-5"),
	}}})
	lines := strings.Split(m.View(), "\n")
	var second string
	for i, l := range lines {
		if strings.Contains(l, "name-a") {
			second = lines[i+1]
		}
	}
	for _, want := range []string{"Add the inbox", "⎇ add-hub", "opus-5.5 high", "463k ctx", "≈$8.93"} {
		if !strings.Contains(second, want) {
			t.Errorf("second line lacks %q: %q", want, second)
		}
	}
	if !strings.HasPrefix(second, strings.Repeat(" ", detailIndent)) {
		t.Errorf("second line not indented under the name: %q", second)
	}
	if !strings.Contains(lines[0], "≈$8.93") {
		t.Errorf("header lacks the total: %q", lines[0])
	}
}

// Spec scenario "Unknown model": "?" on the row, "incomplete" in the header.
func TestUnknownModelCost(t *testing.T) {
	m := newModel(prios{})
	m.Prices = cost.Builtin()
	m, _ = send(m, snapMsg{snap: session.Snapshot{Sessions: []session.Session{
		withStats(sess("a", session.Idle, time.Minute), "claude-new-9"),
		withStats(sess("b", session.Busy, time.Minute), "claude-opus-5-5"),
	}}})
	v := m.View()
	if !strings.Contains(v, "≈$?") || !strings.Contains(strings.Split(v, "\n")[0], "≈$8.93+ (incomplete)") {
		t.Fatalf("view:\n%s", v)
	}
}

func TestNoStatsNoSecondLine(t *testing.T) {
	m := newModel(prios{})
	m.Prices = cost.Builtin()
	m, _ = send(m, snapMsg{snap: session.Snapshot{Sessions: []session.Session{sess("a", session.Idle, time.Minute)}}})
	v := m.View()
	if strings.Contains(v, "ctx") || strings.Contains(v, "≈$") {
		t.Fatalf("stats shown without stats:\n%s", v)
	}
}

func TestShortModelAndTokens(t *testing.T) {
	for in, want := range map[string]string{
		"claude-opus-5-5": "opus-5.5", "claude-haiku-5-5": "haiku-5.5", "claude-fable-5-2": "fable-5.2",
		"claude-opus-5": "opus-5", "gpt-x": "gpt-x",
	} {
		if got := ShortModel(in); got != want {
			t.Errorf("ShortModel(%q) = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[int64]string{950: "950", 463_000: "463k", 1_234_567: "1.2M"} {
		if got := Tokens(in); got != want {
			t.Errorf("Tokens(%d) = %q, want %q", in, got, want)
		}
	}
}

package status

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"cc-cockpit/internal/client"
	"cc-cockpit/internal/session"
)

func TestLine(t *testing.T) {
	prio := func(id string) int {
		if id == "a" {
			return 1
		}
		return 2
	}
	snap := func(states ...string) session.Snapshot {
		var out session.Snapshot
		for i, st := range states {
			out.Sessions = append(out.Sessions, session.Session{ID: string(rune('a' + i)), Status: st})
		}
		return out
	}
	cases := []struct {
		name string
		snap session.Snapshot
		err  error
		want string
	}{
		// Spec scenario: one waiting, two idle, one of the three P1 (a).
		{"waiting and idle", snap(session.Waiting, session.Idle, session.Idle, session.Busy), nil,
			"⚑ #[fg=red,bold]● 1 waiting#[default] · #[fg=yellow,bold]✓ 2 your turn#[default] #[bold](1 P1)#[default]"},
		{"only idle, no P1", snap(session.Busy, session.Idle), nil, "⚑ #[fg=yellow,bold]✓ 1 your turn#[default]"},
		{"only waiting", snap(session.Busy, session.Waiting), nil, "⚑ #[fg=red,bold]● 1 waiting#[default]"},
		{"a busy P1 does not count", snap(session.Busy, session.Idle), nil, "⚑ #[fg=yellow,bold]✓ 1 your turn#[default]"},
		{"only busy", snap(session.Busy, session.Busy), nil, ""},
		{"feed down", session.Snapshot{}, errors.New("down"), "#[fg=yellow]⚑ ?#[default]"},
	}
	for _, c := range cases {
		if got := Line(c.snap, c.err, prio); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// TestSlowFeedTimesOut checks that a feed that does not answer within the
// timeout gives "⚑ ?" quickly, so tmux never hangs.
func TestSlowFeedTimesOut(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(2 * time.Second):
		case <-r.Context().Done():
		}
		_ = json.NewEncoder(w).Encode(session.Snapshot{})
	}))
	defer srv.Close()
	start := time.Now()
	snap, err := client.Fetch(srv.URL, 300*time.Millisecond)
	if d := time.Since(start); d > time.Second {
		t.Fatalf("took %v", d)
	}
	if got := Line(snap, err, func(string) int { return 2 }); got != "#[fg=yellow]⚑ ?#[default]" {
		t.Fatalf("got %q", got)
	}
}

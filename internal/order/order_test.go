package order

import (
	"testing"
	"time"

	"cc-cockpit/internal/session"
)

var now = time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)

func s(id, status string, ago time.Duration) session.Session {
	return session.Session{ID: id, Status: status, Since: now.Add(-ago)}
}

func ids(ss []session.Session) []string {
	out := make([]string, len(ss))
	for i, x := range ss {
		out[i] = x.ID
	}
	return out
}

func TestSort(t *testing.T) {
	prios := map[string]int{"p3wait": 3, "p1busy": 1, "p2wait10": 2, "p1wait1": 1, "idle": 2, "odd": 1}
	prio := func(id string) int { return prios[id] }
	cases := []struct {
		name string
		in   []session.Session
		want []string
	}{
		{
			name: "waiting outranks priority",
			in:   []session.Session{s("p1busy", session.Busy, time.Hour), s("p3wait", session.Waiting, time.Minute)},
			want: []string{"p3wait", "p1busy"},
		},
		{
			name: "within waiting, priority then time",
			in:   []session.Session{s("p2wait10", session.Waiting, 10*time.Minute), s("p1wait1", session.Waiting, time.Minute)},
			want: []string{"p1wait1", "p2wait10"},
		},
		{
			name: "waiting, idle, background, busy, unknown state last",
			in: []session.Session{s("odd", "", 0), s("p1busy", session.Busy, 0), s("bg", session.Background, 0),
				s("idle", session.Idle, 0), s("p3wait", session.Waiting, 0)},
			want: []string{"p3wait", "idle", "bg", "p1busy", "odd"},
		},
		{
			name: "same group and priority: longest wait first",
			in:   []session.Session{s("b", session.Waiting, time.Minute), s("a", session.Waiting, time.Hour)},
			want: []string{"a", "b"},
		},
	}
	for _, c := range cases {
		Sort(c.in, prio)
		got := ids(c.in)
		for i := range got {
			if got[i] != c.want[i] {
				t.Errorf("%s: got %v, want %v", c.name, got, c.want)
				break
			}
		}
	}
}

package history

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func seen(id, unit string) Seen {
	return Seen{ID: id, Title: "Checkout " + id, Unit: unit, Repo: "shop-web"}
}

func TestObserveWritesAndReloads(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sessions.json")
	c := &clock{t0}
	s := Open(path, c.now)
	l := &Launch{Folders: []string{"/home/me/shop-web"}, Flags: []string{"--gh"}}
	v := seen("aaaaaaaa-1", "shop")
	v.Launch = l
	s.Observe([]Seen{v})

	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	// The helper's format: {"sessions": {id: {launch, lastSeen, repo, title, unit, worktree}}}.
	var raw map[string]map[string]map[string]any
	if err := json.Unmarshal(b, &raw); err != nil {
		t.Fatal(err)
	}
	e := raw["sessions"]["aaaaaaaa-1"]
	if e["lastSeen"] != "2026-12-10T12:00:00Z" || e["unit"] != "shop" || e["repo"] != "shop-web" || e["worktree"] != "" {
		t.Fatalf("entry: %v", e)
	}
	if i, j := strings.Index(string(b), `"launch"`), strings.Index(string(b), `"unit"`); i < 0 || i > j {
		t.Errorf("keys not sorted:\n%s", b)
	}

	again := Open(path, c.now)
	got, ok := again.Get("aaaaaaaa-1")
	if !ok || got.Title != "Checkout aaaaaaaa-1" || got.Launch == nil || got.Launch.Flags[0] != "--gh" {
		t.Fatalf("reloaded: %+v %v", got, ok)
	}
}

func TestObserveKeepsKnownLaunchAndSkipsTemporaryIDs(t *testing.T) {
	c := &clock{t0}
	s := Open("", c.now)
	v := seen("aaaaaaaa-1", "shop")
	v.Launch = &Launch{Folders: []string{"/home/me/x"}, Flags: []string{}}
	s.Observe([]Seen{v, seen("pid:123456789", "shop"), seen("tty:/dev/ttys001", "shop"), seen("short", "shop")})
	s.Observe([]Seen{seen("aaaaaaaa-1", "shop")}) // no launch found this time
	e, _ := s.Get("aaaaaaaa-1")
	if e.Launch == nil || e.Launch.Folders[0] != "/home/me/x" {
		t.Errorf("launch lost: %+v", e)
	}
	if len(s.entries) != 1 {
		t.Errorf("entries: %v", s.entries)
	}
}

func TestEndedInAndFlush(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sessions.json")
	c := &clock{t0}
	s := Open(path, c.now)
	s.Observe([]Seen{seen("aaaaaaaa-1", "shop"), seen("bbbbbbbb-2", "shop"), seen("cccccccc-3", "billing")})
	if got := s.EndedIn("shop", map[string]bool{}); len(got) != 0 {
		t.Fatalf("seen just now: %v", got)
	}
	// Two minutes later only bbbbbbbb-2 runs on.
	c.t = t0.Add(2 * time.Minute)
	s.Observe([]Seen{seen("bbbbbbbb-2", "shop")})
	got := s.EndedIn("shop", map[string]bool{"bbbbbbbb-2": true})
	if len(got) != 1 || got[0].ID != "aaaaaaaa-1" || got[0].Entry.LastSeen != "2026-12-10T12:00:00Z" {
		t.Fatalf("ended: %+v", got)
	}
	// The end was written at once.
	b, _ := os.ReadFile(path)
	if !strings.Contains(string(b), "2026-12-10T12:02:00Z") {
		t.Errorf("bbbbbbbb-2 last seen not on disk:\n%s", b)
	}
	// Last-seen times alone reach the disk only every Flush.
	c.t = t0.Add(3 * time.Minute)
	s.Observe([]Seen{seen("bbbbbbbb-2", "shop")})
	if b, _ := os.ReadFile(path); strings.Contains(string(b), "12:03:00") {
		t.Error("written too early")
	}
	c.t = t0.Add(8 * time.Minute)
	s.Observe([]Seen{seen("bbbbbbbb-2", "shop")})
	if b, _ := os.ReadFile(path); !strings.Contains(string(b), "12:08:00") {
		t.Error("not flushed")
	}
}

func TestRetentionAndLimit(t *testing.T) {
	c := &clock{t0}
	s := Open("", c.now)
	s.Observe([]Seen{seen("aaaaaaaa-1", "shop")})
	c.t = t0.Add((Days*24 + 1) * time.Hour)
	s.Observe(nil)
	if _, ok := s.Get("aaaaaaaa-1"); ok {
		t.Error("kept past the retention")
	}
	var many []Seen
	for i := 0; i < Max+20; i++ {
		many = append(many, seen("id-"+strings.Repeat("x", 6)+string(rune('A'+i%26))+string(rune('a'+i/26)), "shop"))
	}
	s.Observe(many)
	if len(s.entries) != Max {
		t.Errorf("kept %d", len(s.entries))
	}
}

func TestEndedInLimitsAndOrders(t *testing.T) {
	c := &clock{t0}
	s := Open("", c.now)
	for i := 0; i < MaxRecent+3; i++ {
		c.t = t0.Add(time.Duration(i) * time.Minute)
		s.Observe([]Seen{seen("sess-000"+string(rune('a'+i)), "shop")})
		s.Observe(nil)
	}
	c.t = t0.Add(time.Hour)
	got := s.EndedIn("shop", nil)
	if len(got) != MaxRecent || got[0].ID != "sess-000"+string(rune('a'+MaxRecent+2)) {
		t.Fatalf("%d, first %s", len(got), got[0].ID)
	}
}

func TestRekey(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sessions.json")
	c := &clock{t0}
	s := Open(path, c.now)
	s.Observe([]Seen{seen("aaaaaaaa-1", "repo:shop-web"), seen("bbbbbbbb-2", "other")})
	s.Rekey(map[string]string{"repo:shop-web": "shop-checkout"})
	if e, _ := s.Get("aaaaaaaa-1"); e.Unit != "shop-checkout" {
		t.Errorf("unit %q", e.Unit)
	}
	if e, _ := s.Get("bbbbbbbb-2"); e.Unit != "other" {
		t.Errorf("unit %q", e.Unit)
	}
	s.Observe(nil) // writes on the next pass
	if b, _ := os.ReadFile(path); !strings.Contains(string(b), "shop-checkout") {
		t.Errorf("not written:\n%s", b)
	}
}

func TestOpenIsTolerant(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sessions.json")
	body := `{"sessions": {
	 "aaaaaaaa-1": {"title": "ok", "unit": "shop", "repo": "r", "worktree": "", "launch": {"folders": ["/x"], "flags": []}, "lastSeen": "2026-12-10T12:00:00Z"},
	 "bbbbbbbb-2": {"title": "no unit", "lastSeen": "2026-12-10T12:00:00Z"},
	 "cccccccc-3": {"title": "bad time", "unit": "shop", "lastSeen": "yesterday"},
	 "dddddddd-4": {"title": "bad launch", "unit": "shop", "launch": {"folders": [], "flags": []}, "lastSeen": "2026-12-10T12:00:00+00:00"},
	 "x": {"unit": "shop", "lastSeen": "2026-12-10T12:00:00Z"}}}`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	s := Open(path, nil)
	if len(s.entries) != 2 {
		t.Fatalf("entries: %v", s.entries)
	}
	if e := s.entries["dddddddd-4"]; e.Launch != nil {
		t.Errorf("empty launch kept: %+v", e)
	}
	if Open(filepath.Join(t.TempDir(), "none.json"), nil).entries == nil {
		t.Error("missing file")
	}
	if err := os.WriteFile(path, []byte("{nope"), 0o600); err != nil {
		t.Fatal(err)
	}
	if len(Open(path, nil).entries) != 0 {
		t.Error("garbage kept")
	}
}

func TestStartResume(t *testing.T) {
	c := &clock{t0}
	s := Open("", c.now)
	if _, why := s.StartResume("aaaaaaaa-1", false); !strings.Contains(why, "no record") {
		t.Errorf("unknown: %q", why)
	}
	s.Observe([]Seen{seen("aaaaaaaa-1", "shop")})
	if _, why := s.StartResume("aaaaaaaa-1", true); why != "" {
		t.Errorf("restart skips the ended wait: %q", why)
	}
	if _, why := s.StartResume("aaaaaaaa-1", false); !strings.Contains(why, "moments ago") {
		t.Errorf("fresh: %q", why)
	}
	c.t = t0.Add(5 * time.Minute)
	if _, why := s.StartResume("aaaaaaaa-1", false); why != "" {
		t.Errorf("ended: %q", why)
	}
	s.MarkResumed("aaaaaaaa-1", nil)
	c.t = t0.Add(5*time.Minute + 30*time.Second)
	if _, why := s.StartResume("aaaaaaaa-1", false); !strings.Contains(why, "already being resumed") {
		t.Errorf("guard: %q", why)
	}
	c.t = t0.Add(7 * time.Minute)
	if _, why := s.StartResume("aaaaaaaa-1", false); why != "" {
		t.Errorf("after guard: %q", why)
	}
}

// A session whose end the feed confirmed is listed and resumable at once; an
// unconfirmed one still waits EndedAfter, and the resume guard still applies.
func TestConfirmedEndSkipsTheWait(t *testing.T) {
	c := &clock{t0}
	s := Open("", c.now)
	s.Observe([]Seen{seen("aaaaaaaa-1", "shop"), seen("bbbbbbbb-2", "shop")})
	c.t = t0.Add(10 * time.Second)
	s.Observe(nil) // both left the feed
	s.Confirm([]string{"aaaaaaaa-1", "unknown-xyz"})
	if !s.Confirmed("aaaaaaaa-1") || s.Confirmed("bbbbbbbb-2") || s.Confirmed("unknown-xyz") {
		t.Fatalf("confirmed: %v", s.confirmed)
	}
	var ids []string
	for _, e := range s.EndedIn("shop", nil) {
		ids = append(ids, e.ID)
	}
	if strings.Join(ids, " ") != "aaaaaaaa-1" {
		t.Errorf("listed: %v, want only the confirmed one", ids)
	}
	if _, why := s.StartResume("aaaaaaaa-1", false); why != "" {
		t.Errorf("confirmed: %q", why)
	}
	if _, why := s.StartResume("bbbbbbbb-2", false); !strings.Contains(why, "moments ago") {
		t.Errorf("unconfirmed: %q", why)
	}
	s.MarkResumed("aaaaaaaa-1", nil)
	if _, why := s.StartResume("aaaaaaaa-1", false); !strings.Contains(why, "already being resumed") {
		t.Errorf("guard: %q", why)
	}
	// Seen live again (resumed): no longer confirmed; the feed's next list replaces the last.
	s.Observe([]Seen{seen("aaaaaaaa-1", "shop")})
	if s.Confirmed("aaaaaaaa-1") {
		t.Error("a live session is not confirmed ended")
	}
	s.Confirm([]string{"bbbbbbbb-2"})
	s.Confirm(nil)
	if s.Confirmed("bbbbbbbb-2") {
		t.Error("Confirm replaces the list")
	}
}

func TestSaveCreatesItsFolder(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "cc-cockpit", "session-history.json")
	s := Open(path, (&clock{t0}).now)
	s.Observe([]Seen{seen("aaaaaaaa-1", "shop")})
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("not written: %v", err)
	}
	if got := Open(path, (&clock{t0}).now); got == nil {
		t.Fatal("not reopened")
	}
	if e, ok := Open(path, (&clock{t0}).now).Get("aaaaaaaa-1"); !ok || e.Unit != "shop" {
		t.Errorf("%+v %v", e, ok)
	}
}

func TestCacheIsKeptAndRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sessions.json")
	c := &clock{t0}
	s := Open(path, c.now)
	v := seen("aaaaaaaa-1", "shop")
	v.Cache = &Cache{Context: 355_000, LastAnswer: t0.Add(-time.Minute), Model: "claude-opus-5-6", OneHour: true}
	s.Observe([]Seen{v})
	b, _ := os.ReadFile(path)
	if i, j := strings.Index(string(b), `"cache"`), strings.Index(string(b), `"lastSeen"`); i < 0 || i > j {
		t.Fatalf("keys not sorted:\n%s", b)
	}
	got, _ := Open(path, c.now).Get("aaaaaaaa-1")
	if got.Cache == nil || *got.Cache != *v.Cache {
		t.Fatalf("reloaded: %+v", got.Cache)
	}
	if at := got.Cache.Expires(); !at.Equal(t0.Add(59 * time.Minute)) {
		t.Errorf("expires %v", at)
	}

	// A new answer alone writes nothing; the next flush does.
	c.t = t0.Add(time.Minute)
	v.Cache = &Cache{Context: 360_000, LastAnswer: c.t, Model: "claude-opus-5-6", OneHour: true}
	s.Observe([]Seen{v})
	if after, _ := os.ReadFile(path); string(after) != string(b) {
		t.Errorf("written for the cache alone:\n%s", after)
	}
	// Seen without stats: what was known stays.
	c.t = t0.Add(Flush)
	s.Observe([]Seen{seen("aaaaaaaa-1", "shop")})
	got, _ = Open(path, c.now).Get("aaaaaaaa-1")
	if got.Cache == nil || got.Cache.Context != 360_000 {
		t.Fatalf("kept: %+v", got.Cache)
	}
}

func TestOldAndBadCacheKeepTheEntry(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sessions.json")
	entry := func(cache string) string {
		return `{` + cache + `"unit": "shop", "lastSeen": "2026-12-10T12:00:00Z"}`
	}
	body := `{"sessions": {
	 "aaaaaaaa-1": ` + entry("") + `,
	 "bbbbbbbb-2": ` + entry(`"cache": "warm", `) + `,
	 "cccccccc-3": ` + entry(`"cache": {"context": 5, "lastAnswer": "yesterday"}, `) + `,
	 "dddddddd-4": ` + entry(`"cache": {"context": 5}, `) + `}}`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	s := Open(path, nil)
	if len(s.entries) != 4 {
		t.Fatalf("entries: %v", s.entries)
	}
	for id, e := range s.entries {
		if e.Cache != nil {
			t.Errorf("%s: cache %+v", id, e.Cache)
		}
	}
}

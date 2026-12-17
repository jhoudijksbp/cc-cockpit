package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFeedURL(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("COCKPIT_FEED_URL", "")
	if got := FeedURL(); got != DefaultFeedURL {
		t.Fatalf("default: %q", got)
	}
	if err := os.MkdirAll(filepath.Join(dir, "cc-cockpit"), 0o755); err != nil {
		t.Fatal(err)
	}
	body := "# port changed\nfeed_url = http://127.0.0.1:5000\n"
	if err := os.WriteFile(filepath.Join(dir, "cc-cockpit", "config"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := FeedURL(); got != "http://127.0.0.1:5000" {
		t.Fatalf("from file: %q", got)
	}
	t.Setenv("COCKPIT_FEED_URL", "http://x")
	if got := FeedURL(); got != "http://x" {
		t.Fatalf("from env: %q", got)
	}
}

func TestSound(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	if got := Sound(); got != DefaultSound {
		t.Fatalf("no config: %q", got)
	}
	cfg := filepath.Join(dir, "cc-cockpit", "config")
	if err := os.MkdirAll(filepath.Dir(cfg), 0o700); err != nil {
		t.Fatal(err)
	}
	for in, want := range map[string]string{"sound=Ping\n": "Ping", "sound = none\n": "", "sound=Off\n": "", "sound=\n": DefaultSound} {
		if err := os.WriteFile(cfg, []byte(in), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := Sound(); got != want {
			t.Fatalf("%q: got %q, want %q", in, got, want)
		}
	}
}

func TestTerminal(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	if got, note := Terminal(); got != "tmux" || note != "" {
		t.Fatalf("no config: %q %q", got, note)
	}
	cfg := filepath.Join(dir, "cc-cockpit", "config")
	if err := os.MkdirAll(filepath.Dir(cfg), 0o700); err != nil {
		t.Fatal(err)
	}
	for in, want := range map[string]string{"terminal=ghostty\n": "ghostty", "terminal = Ghostty\n": "ghostty", "terminal=tmux\n": "tmux", "terminal=iterm\n": "tmux"} {
		if err := os.WriteFile(cfg, []byte(in), 0o600); err != nil {
			t.Fatal(err)
		}
		got, note := Terminal()
		if got != want || (note != "") != (in == "terminal=iterm\n") {
			t.Fatalf("%q: got %q %q, want %q", in, got, note, want)
		}
	}
}

func TestUnits(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("HOME", "/home/x")
	if got := Units(); got != "" {
		t.Fatalf("no config: %q", got)
	}
	cfg := filepath.Join(dir, "cc-cockpit", "config")
	if err := os.MkdirAll(filepath.Dir(cfg), 0o700); err != nil {
		t.Fatal(err)
	}
	for in, want := range map[string]string{
		"units=/data/units\n":     "/data/units",
		"units = ~/notes/units\n": "/home/x/notes/units",
		"units=~\n":               "/home/x",
		"terminal=tmux\n":         "",
		"units=\n":                "",
	} {
		if err := os.WriteFile(cfg, []byte(in), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := Units(); got != want {
			t.Fatalf("%q: got %q, want %q", in, got, want)
		}
	}
}

func TestUnitTemplate(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "cfg"))
	units := filepath.Join(root, "docs", "context-units")
	if got := UnitTemplate(units); got != "" {
		t.Fatalf("no template anywhere: %q", got)
	}
	if got := UnitTemplate(""); got != "" {
		t.Fatalf("no units folder: %q", got)
	}
	def := filepath.Join(root, "templates", "unit.md")
	if err := os.MkdirAll(filepath.Dir(def), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(def, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := UnitTemplate(units); got != def {
		t.Fatalf("default: %q, want %q", got, def)
	}
	cfg := filepath.Join(root, "cfg", "cc-cockpit", "config")
	if err := os.MkdirAll(filepath.Dir(cfg), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfg, []byte("unit_template=/etc/unit.md\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := UnitTemplate(units); got != "/etc/unit.md" {
		t.Fatalf("configured: %q", got)
	}
}

func TestHistoryAndSyncCommand(t *testing.T) {
	dir := t.TempDir()
	home := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("HOME", home)
	if History("") != "" || SyncCommand() != "" {
		t.Fatal("not unset by default")
	}
	cfg := filepath.Join(dir, "cc-cockpit", "config")
	if err := os.MkdirAll(filepath.Dir(cfg), 0o700); err != nil {
		t.Fatal(err)
	}
	body := "history = ~/notes/.sessions.json\nsync_command = cd ~/notes && ./sync.sh --now\n"
	if err := os.WriteFile(cfg, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := History("/units"); got != filepath.Join(home, "notes/.sessions.json") {
		t.Errorf("history %q", got)
	}
	if got := SyncCommand(); got != "cd ~/notes && ./sync.sh --now" {
		t.Errorf("sync_command %q", got)
	}
}

func TestDocTemplate(t *testing.T) {
	dir, home := t.TempDir(), t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("HOME", home)
	if DocTemplate() != "" {
		t.Fatal("not unset by default")
	}
	cfg := filepath.Join(dir, "cc-cockpit", "config")
	if err := os.MkdirAll(filepath.Dir(cfg), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfg, []byte("doc_template = ~/notes/task.md\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, want := DocTemplate(), filepath.Join(home, "notes", "task.md"); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestUnitStateAndHistoryDefaults(t *testing.T) {
	dir, home, state := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("XDG_STATE_HOME", state)
	t.Setenv("HOME", home)
	if UnitState("") != "" || History("") != "" {
		t.Fatal("a file without a units folder")
	}
	if got, want := UnitState("/units"), filepath.Join(state, "cc-cockpit", "unit-state.json"); got != want {
		t.Errorf("unit state default %q, want %q", got, want)
	}
	if got, want := History("/units"), filepath.Join(state, "cc-cockpit", "session-history.json"); got != want {
		t.Errorf("history default %q, want %q", got, want)
	}
	cfg := filepath.Join(dir, "cc-cockpit", "config")
	if err := os.MkdirAll(filepath.Dir(cfg), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfg, []byte("unit_state = ~/s/state.json\nhistory = /h.json\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := UnitState("/units"); got != filepath.Join(home, "s/state.json") {
		t.Errorf("unit_state %q", got)
	}
	if got := History("/units"); got != "/h.json" {
		t.Errorf("history %q", got)
	}
}

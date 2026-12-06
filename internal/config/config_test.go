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

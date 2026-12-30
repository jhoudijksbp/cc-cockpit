package cost

import (
	"math"
	"os"
	"path/filepath"
	"testing"

	"cc-cockpit/internal/transcript"
)

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

// Spec scenario "Known model".
func TestCacheReadOpus(t *testing.T) {
	d, ok := Builtin().Of(map[string]transcript.Usage{"claude-opus-5-5": {CacheRead: 1_000_000}})
	if !ok || !near(d, 0.20) {
		t.Fatalf("got %v %v", d, ok)
	}
}

func TestAllKinds(t *testing.T) {
	u := transcript.Usage{Input: 1e6, Output: 1e6, CacheRead: 1e6, CacheWrite5m: 1e6, CacheWrite1h: 1e6}
	d, _ := Builtin().Of(map[string]transcript.Usage{"claude-opus-5-5": u})
	// 4 + 20 + 0.20 + 4*1.25 + 4*2
	if !near(d, 37.2) {
		t.Fatalf("got %v", d)
	}
}

// Spec scenario "Unknown model": its tokens are left out and the result is
// marked incomplete.
func TestUnknownModel(t *testing.T) {
	d, ok := Builtin().Of(map[string]transcript.Usage{
		"claude-opus-5-5": {Output: 1e6},
		"claude-new-9":    {Output: 1e6},
	})
	if ok || !near(d, 20) {
		t.Fatalf("got %v %v", d, ok)
	}
}

// Spec scenario "Own prices".
func TestLoadOverrides(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	body := "# model  input output cache_read\nclaude-opus-5-5  5 25 0.5\nclaude-new-9 1 2 0.1\n"
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	tab, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if tab["claude-opus-5-5"] != (Price{5, 25, 0.5}) || tab["claude-new-9"] != (Price{1, 2, 0.1}) {
		t.Fatalf("got %+v", tab)
	}
	if tab["claude-sonnet-5-5"] != Builtin()["claude-sonnet-5-5"] {
		t.Fatal("built-in prices lost")
	}
}

func TestLoadMissingAndBad(t *testing.T) {
	dir := t.TempDir()
	if tab, err := Load(filepath.Join(dir, "none")); err != nil || len(tab) != len(Builtin()) {
		t.Fatalf("missing file: %v", err)
	}
	bad := filepath.Join(dir, "bad")
	os.WriteFile(bad, []byte("claude-opus-5-5 4 twenty 0.2\n"), 0o644)
	if _, err := Load(bad); err == nil {
		t.Fatal("expected an error for a bad number")
	}
}

// Spec scenario "Cache about to run out": the price of loading the context again.
func TestReload(t *testing.T) {
	if d, ok := Builtin().Reload("claude-opus-5-6", 355_000, true); !ok || !near(d, 2.84) {
		t.Fatalf("1h: got %v %v", d, ok)
	}
	if d, ok := Builtin().Reload("claude-opus-5-6", 100_000, false); !ok || !near(d, 0.5) {
		t.Fatalf("5m: got %v %v", d, ok)
	}
	if _, ok := Builtin().Reload("mystery", 1, true); ok {
		t.Fatal("unknown model has a price")
	}
}

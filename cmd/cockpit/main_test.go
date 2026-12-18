package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunUnits(t *testing.T) {
	dir := t.TempDir()
	text := "---\nname: Shop\npriority: 1\nstatus: active\n---\n# Shop\n\nThe shop.\n\n- [ ] Fix\n"
	if err := os.WriteFile(filepath.Join(dir, "shop.md"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := runUnits([]string{"--json", "--units", dir}, &b); err != nil {
		t.Fatal(err)
	}
	want := `{"version":1,"units":[{"slug":"shop","name":"Shop","kind":"","status":"active","ongoing":false,"rank":1,"repos":[],"file":"` +
		filepath.Join(dir, "shop.md") + `","summary":"The shop.","tasks":[{"text":"Fix","owner":"","waiting":"","due":null}]}]}` + "\n"
	if b.String() != want {
		t.Fatalf("got  %s\nwant %s", b.String(), want)
	}
	b.Reset()
	if err := runUnits([]string{"--units", dir}, &b); err != nil || !strings.Contains(b.String(), "P1") || !strings.Contains(b.String(), "1 open tasks") {
		t.Fatalf("list: %q %v", b.String(), err)
	}
	if ents, _ := os.ReadDir(dir); len(ents) != 1 {
		t.Errorf("files written: %d", len(ents))
	}
	if err := runUnits([]string{"--json", "--units", filepath.Join(dir, "missing")}, &b); err == nil {
		t.Error("a missing folder is an error")
	}
}

func TestRunUnitsFileFieldOfBothLayouts(t *testing.T) {
	dir := t.TempDir()
	text := "---\nname: %s\npriority: %d\nstatus: active\n---\n# T\n"
	if err := os.MkdirAll(filepath.Join(dir, "folder"), 0o755); err != nil {
		t.Fatal(err)
	}
	for path, n := range map[string]string{"folder/index.md": "Folder", "legacy.md": "Legacy"} {
		if err := os.WriteFile(filepath.Join(dir, path), []byte(strings.Replace(strings.Replace(text, "%s", n, 1), "%d", "1", 1)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "folder", "notes.md"), []byte("not a unit"), 0o644); err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := runUnits([]string{"--json", "--units", dir}, &b); err != nil {
		t.Fatal(err)
	}
	out := b.String()
	for _, f := range []string{filepath.Join(dir, "folder", "index.md"), filepath.Join(dir, "legacy.md")} {
		if !strings.Contains(out, `"file":"`+f+`"`) {
			t.Errorf("missing %s in %s", f, out)
		}
	}
	if strings.Contains(out, "notes.md") {
		t.Error("another page listed as a unit")
	}
}

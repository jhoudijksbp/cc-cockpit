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

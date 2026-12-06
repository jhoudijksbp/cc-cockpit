package cost

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The prices example in the README must load, so it can be copied as is.
func TestReadmeExample(t *testing.T) {
	b, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Skip("no README here (the Docker build copies only the code)")
	}
	s := string(b)
	i := strings.Index(s, "# model             input")
	if i < 0 {
		t.Fatal("no prices example in the README")
	}
	block := s[i : i+strings.Index(s[i:], "```")]
	path := filepath.Join(t.TempDir(), FileName)
	if err := os.WriteFile(path, []byte(block), 0o644); err != nil {
		t.Fatal(err)
	}
	tab, err := Load(path)
	if err != nil || tab["claude-opus-5-5"] != (Price{4, 20, 0.20}) {
		t.Fatalf("%v %+v", err, tab["claude-opus-5-5"])
	}
}

package presets

import (
	"os"
	"strings"
	"testing"
)

// The presets example in the README must parse, so it can be copied as is.
func TestReadmeExample(t *testing.T) {
	b, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Skip("no README here (the Docker build copies only the code)")
	}
	s := string(b)
	i := strings.Index(s, "# name           folder")
	if i < 0 {
		t.Fatal("no presets example in the README")
	}
	block := s[i : i+strings.Index(s[i:], "```")]
	got, errs := Parse(strings.NewReader(block), "/h")
	if len(errs) > 0 || len(got) != 5 || got[0].Name != "shop" || got[0].Options[0] != "--gh" ||
		got[2].Name != "billing fixes" || got[3].Name != "" || got[3].Label() != "web-shop --yolo --gh" {
		t.Fatalf("%+v %v", got, errs)
	}
}

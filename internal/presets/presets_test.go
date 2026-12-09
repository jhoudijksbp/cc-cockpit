package presets

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	in := `# name   folder                          options
shop     ~/Projects/webshop  --gh   # the webshop
cockpit  /work/cc-cockpit

broken
home     ~
`
	got, errs := Parse(strings.NewReader(in), "/Users/me")
	want := []Preset{
		{Name: "shop", Folder: "/Users/me/Projects/webshop", Options: []string{"--gh"}},
		{Name: "cockpit", Folder: "/work/cc-cockpit", Options: []string{}},
		{Name: "home", Folder: "/Users/me", Options: []string{}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
	if len(errs) != 1 || !strings.Contains(errs[0].Error(), "line 5") {
		t.Fatalf("errors: %v", errs)
	}
}

// Env lines are optional; `env *` holds for all presets, `env name` for one
// and replaces a `*` variable of the same name. The value is kept as written.
func TestEnv(t *testing.T) {
	in := `shop     ~/Projects/webshop  --gh
cockpit  /work/cc-cockpit    --gh
plain    /work/plain
env *       GH_TOKEN=$(tool token personal)   # the default
env cockpit GH_TOKEN=$(tool token work)
env cockpit URL="https://x/#frag" # a comment
env typo    A=1
`
	got, errs := Parse(strings.NewReader(in), "/Users/me")
	if len(got) != 3 {
		t.Fatalf("got %+v", got)
	}
	want := map[string][]string{
		"shop":    {"GH_TOKEN=$(tool token personal)"},
		"cockpit": {"GH_TOKEN=$(tool token work)", `URL="https://x/#frag"`},
		"plain":   {"GH_TOKEN=$(tool token personal)"},
	}
	for _, p := range got {
		if !reflect.DeepEqual(p.Env, want[p.Name]) {
			t.Errorf("%s: env %q, want %q", p.Name, p.Env, want[p.Name])
		}
	}
	if len(errs) != 1 || !strings.Contains(errs[0].Error(), "line 7") || !strings.Contains(errs[0].Error(), "typo") {
		t.Fatalf("errors: %v", errs)
	}
}

// Without env lines a preset has no env: nothing is required.
func TestNoEnv(t *testing.T) {
	got, errs := Parse(strings.NewReader("shop /x --gh\n"), "/h")
	if len(errs) != 0 || len(got) != 1 || got[0].Env != nil {
		t.Fatalf("%+v %v", got, errs)
	}
}

// The commented env example in the template parses once uncommented.
func TestTemplateEnvExample(t *testing.T) {
	var lines []string
	for _, l := range strings.Split(Template, "\n") {
		if strings.HasPrefix(l, "# shop") || strings.HasPrefix(l, "# env") {
			lines = append(lines, strings.TrimPrefix(l, "# "))
		}
	}
	got, errs := Parse(strings.NewReader(strings.Join(lines, "\n")), "/h")
	if len(errs) != 0 || len(got) != 1 || !reflect.DeepEqual(got[0].Env, []string{"GH_TOKEN=$(my-token-tool work)"}) {
		t.Fatalf("%+v %v", got, errs)
	}
}

// More folders for claude-docker go among the options; "~" there is expanded too.
func TestExtraFolders(t *testing.T) {
	got, _ := Parse(strings.NewReader("shop ~/Projects/shop --gh ~/Downloads ~/Desktop\n"), "/Users/me")
	want := []string{"--gh", "/Users/me/Downloads", "/Users/me/Desktop"}
	if len(got) != 1 || !reflect.DeepEqual(got[0].Options, want) {
		t.Fatalf("got %+v", got)
	}
}

func TestExampleParses(t *testing.T) {
	got, errs := Parse(strings.NewReader(Example), "/h")
	if len(errs) != 0 || len(got) != 1 || got[0].Name != "shop" || got[0].Options[0] != "--gh" {
		t.Fatalf("%+v %v", got, errs)
	}
}

func TestLoadMissing(t *testing.T) {
	_, _, err := Load(filepath.Join(t.TempDir(), FileName))
	if !os.IsNotExist(err) {
		t.Fatalf("got %v", err)
	}
}

func TestLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	if err := os.WriteFile(path, []byte("a /x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, errs, err := Load(path)
	if err != nil || len(errs) != 0 || len(got) != 1 || got[0].Folder != "/x" {
		t.Fatalf("%+v %v %v", got, errs, err)
	}
}

func TestEnsure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cfg", FileName)
	if err := Ensure(path); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	if string(b) != Template {
		t.Fatalf("wrote %q", b)
	}
	if p, errs := Parse(strings.NewReader(Template), "/h"); len(p) != 0 || len(errs) != 0 {
		t.Fatalf("template is not all comments: %v %v", p, errs)
	}
	// An existing file is left alone.
	os.WriteFile(path, []byte("shop /p\n"), 0o644)
	if err := Ensure(path); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); string(b) != "shop /p\n" {
		t.Fatalf("overwritten: %q", b)
	}
}

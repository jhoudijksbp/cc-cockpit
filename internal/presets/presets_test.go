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
		{Name: "shop", Folder: "/Users/me/Projects/webshop", Options: []string{"--gh"}, Line: 2, Raw: "shop     ~/Projects/webshop  --gh   # the webshop"},
		{Name: "cockpit", Folder: "/work/cc-cockpit", Options: []string{}, Line: 3, Raw: "cockpit  /work/cc-cockpit"},
		{Name: "home", Folder: "/Users/me", Options: []string{}, Line: 6, Raw: "home     ~"},
	}
	for i := range want {
		want[i].home = "/Users/me"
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

// Names are any words before the folder; the folder is the first word that
// looks like a path; a line with no such word is read the old way.
func TestParseFormats(t *testing.T) {
	cases := []struct {
		name, in string
		want     Preset
		errPart  string
	}{
		{"old file", "shop  ~/p/shop  --gh", Preset{Name: "shop", Folder: "/h/p/shop", Options: []string{"--gh"}}, ""},
		{"old format, no path word", "shop  p/shop  --gh", Preset{Name: "shop", Folder: "p/shop", Options: []string{"--gh"}}, ""},
		{"nameless", "~/p/shop --yolo --gh", Preset{Folder: "/h/p/shop", Options: []string{"--yolo", "--gh"}}, ""},
		{"multi-word name", "billing fixes  ~/p/api  --gh", Preset{Name: "billing fixes", Folder: "/h/p/api", Options: []string{"--gh"}}, ""},
		{"relative folder", "x  ./x  --gh", Preset{Name: "x", Folder: "./x", Options: []string{"--gh"}}, ""},
		{"nameless relative", "./x", Preset{Folder: "./x", Options: []string{}}, ""},
		{"extra folder after the first", "a b /x ~/Downloads", Preset{Name: "a b", Folder: "/x", Options: []string{"/h/Downloads"}}, ""},
		{"single word", "broken", Preset{}, "line 1"},
	}
	for _, c := range cases {
		got, errs := Parse(strings.NewReader(c.in), "/h")
		if c.errPart != "" {
			if len(got) != 0 || len(errs) != 1 || !strings.Contains(errs[0].Error(), c.errPart) {
				t.Errorf("%s: %+v %v", c.name, got, errs)
			}
			continue
		}
		c.want.Line, c.want.Raw, c.want.home = 1, c.in, "/h"
		if len(errs) != 0 || len(got) != 1 || !reflect.DeepEqual(got[0], c.want) {
			t.Errorf("%s: got %+v %v\nwant %+v", c.name, got, errs, c.want)
		}
	}
}

func TestLabel(t *testing.T) {
	for _, c := range []struct {
		p    Preset
		want string
	}{
		{Preset{Name: "shop", Folder: "/x/web"}, "shop"},
		{Preset{Folder: "/Users/me/ai-wingman/", Options: []string{"--yolo", "--gh"}}, "ai-wingman --yolo --gh"},
		{Preset{Folder: "/x/web"}, "web"},
		{Preset{Folder: "/h/web", Options: []string{"/h/Downloads", "/other/x"}, home: "/h"}, "web ~/Downloads /other/x"},
	} {
		if got := c.p.Label(); got != c.want {
			t.Errorf("Label(%+v) = %q, want %q", c.p, got, c.want)
		}
	}
}

func TestEnvQuotedTarget(t *testing.T) {
	in := `billing fixes  /x/api
env "billing fixes" GH_TOKEN=$(tool work)
env * A=1
`
	f := ParseFile(strings.NewReader(in), "/h")
	if len(f.Errors) != 0 || len(f.Presets) != 1 || len(f.Env) != 2 {
		t.Fatalf("%+v", f)
	}
	if !reflect.DeepEqual(f.Presets[0].Env, []string{"A=1", "GH_TOKEN=$(tool work)"}) {
		t.Errorf("env %q", f.Presets[0].Env)
	}
	e := f.Env[0]
	if e.Line != 2 || e.Target != "billing fixes" || e.Name != "GH_TOKEN" || e.Value != "$(tool work)" || e.Raw != strings.Split(in, "\n")[1] {
		t.Errorf("%+v", e)
	}
}

// A preset without a name can only get env *: env for its label is an error
// that says so, and the variable does not apply.
func TestEnvForNamelessPreset(t *testing.T) {
	in := "/x/web --yolo\nenv \"web --yolo\" A=1\n"
	f := ParseFile(strings.NewReader(in), "/h")
	if len(f.Errors) != 1 || !strings.Contains(f.Errors[0].Error(), "line 2") || !strings.Contains(f.Errors[0].Error(), "without a name") {
		t.Fatalf("errors: %v", f.Errors)
	}
	if f.Presets[0].Env != nil {
		t.Errorf("env applied: %v", f.Presets[0].Env)
	}
	f = ParseFile(strings.NewReader("/x/web\nenv * A=1\n"), "/h")
	if len(f.Errors) != 0 || !reflect.DeepEqual(f.Presets[0].Env, []string{"A=1"}) {
		t.Errorf("%+v", f)
	}
}

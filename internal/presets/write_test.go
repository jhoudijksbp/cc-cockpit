package presets

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestFormatPreset(t *testing.T) {
	ok := []struct {
		name, folder string
		opts         []string
		want         string
	}{
		{"shop", "~/p/shop", []string{"--gh"}, "shop  ~/p/shop  --gh"},
		{"billing  fixes", "/x", nil, "billing fixes  /x"},
		{"", "./x", []string{"--yolo", "~/Downloads"}, "./x  --yolo  ~/Downloads"},
	}
	for _, c := range ok {
		got, err := FormatPreset(c.name, c.folder, c.opts)
		if err != nil || got != c.want {
			t.Errorf("%+v: %q %v", c, got, err)
		}
	}
	bad := []struct {
		name, folder string
		opts         []string
	}{
		{"/x", "/f", nil}, {"~x", "/f", nil}, {".x", "/f", nil}, {"#x", "/f", nil},
		{"a /b", "/f", nil}, {"env", "/f", nil}, {"env fixes", "/f", nil},
		{"a", "", nil}, {"a", "/my folder", nil}, {"a", "rel", nil}, {"a", "/f#1", nil},
		{"a", "/f", []string{"--x#y"}}, {"a", "/f", []string{"two words"}}, {"a", "/f", []string{""}},
	}
	for _, c := range bad {
		if got, err := FormatPreset(c.name, c.folder, c.opts); err == nil {
			t.Errorf("%+v accepted: %q", c, got)
		}
	}
	// "env" later in a name is fine.
	if _, err := FormatPreset("my env", "/x", nil); err != nil {
		t.Error(err)
	}
}

func TestFormatEnv(t *testing.T) {
	ok := [][3]string{
		{"*", "GH_TOKEN=$(tool personal)", "env * GH_TOKEN=$(tool personal)"},
		{"billing fixes", "A=1", `env "billing fixes" A=1`},
		{"shop", `URL="https://x/#frag"`, `env shop URL="https://x/#frag"`},
		{"shop", "A=", "env shop A="},
		{"shop", "A=x  ", "env shop A=x"},
	}
	for _, c := range ok {
		got, err := FormatEnv(c[0], c[1])
		if err != nil || got != c[2] {
			t.Errorf("%v: %q %v", c, got, err)
		}
	}
	bad := [][2]string{
		{"", "A=1"}, {"*", "1A=1"}, {"*", "A"}, {"*", "=1"}, {"*", "A B=1"},
		{"*", "A=1\nB=2"}, {"*", "A=1 # why"}, {"a\"b", "A=1"}, {"a#b", "A=1"},
	}
	for _, c := range bad {
		if got, err := FormatEnv(c[0], c[1]); err == nil {
			t.Errorf("%v accepted: %q", c, got)
		}
	}
}

// What is written reads back as it was given.
func TestRoundTrip(t *testing.T) {
	for _, c := range []Preset{
		{Name: "shop", Folder: "/p/shop", Options: []string{"--gh", "/Downloads"}},
		{Name: "billing fixes", Folder: "./api", Options: []string{}},
		{Folder: "/p/web", Options: []string{"--yolo"}},
	} {
		line, err := FormatPreset(c.Name, c.Folder, c.Options)
		if err != nil {
			t.Fatal(err)
		}
		got, errs := Parse(strings.NewReader(line), "")
		if len(errs) != 0 || len(got) != 1 || got[0].Name != c.Name || got[0].Folder != c.Folder ||
			!reflect.DeepEqual(got[0].Options, c.Options) {
			t.Errorf("%q -> %+v %v", line, got, errs)
		}
	}
	for _, c := range [][2]string{{"*", "A=$(x y)"}, {"billing fixes", `B="q#r"`}, {"shop", "C="}} {
		line, err := FormatEnv(c[0], c[1])
		if err != nil {
			t.Fatal(err)
		}
		e, ok := parseEnv(line)
		if !ok || e.Target != c[0] || e.Name+"="+e.Value != c[1] {
			t.Errorf("%q -> %+v %v", line, e, ok)
		}
	}
}

func TestTilde(t *testing.T) {
	for _, c := range [][3]string{
		{"/Users/me/p/x", "/Users/me", "~/p/x"}, {"/Users/me", "/Users/me", "~"},
		{"/Users/mel/p", "/Users/me", "/Users/mel/p"}, {"/x", "", "/x"},
	} {
		if got := Tilde(c[0], c[1]); got != c[2] {
			t.Errorf("Tilde(%q) = %q, want %q", c[0], got, c[2])
		}
	}
}

const sample = `# my presets
shop       ~/p/shop      --gh   # the shop
   # indented comment

api  /p/api
env * GH_TOKEN=$(tool personal)
env shop A=1 # note

# end
`

func write(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "cfg", FileName)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o640); err != nil {
		t.Fatal(err)
	}
	return path
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestAddPreset(t *testing.T) {
	path := write(t, sample)
	if err := AddPreset(path, "new one", "~/p/new", []string{"--gh"}); err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(sample, "api  /p/api\n", "api  /p/api\nnew one  ~/p/new  --gh\n", 1)
	if got := read(t, path); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
	f, _ := LoadFile(path)
	if len(f.Errors) != 0 || len(f.Presets) != 3 || f.Presets[2].Name != "new one" || f.Presets[2].Line != 6 {
		t.Fatalf("%+v", f)
	}
}

func TestAddWithoutPresetLines(t *testing.T) {
	path := write(t, "# only a comment") // no final newline
	if err := AddPreset(path, "", "/x", nil); err != nil {
		t.Fatal(err)
	}
	if got := read(t, path); got != "# only a comment\n/x\n" {
		t.Fatalf("%q", got)
	}
}

func TestAddCreatesWithTemplate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "new", FileName)
	if err := AddPreset(path, "shop", "/x", nil); err != nil {
		t.Fatal(err)
	}
	if got := read(t, path); got != Template+"shop  /x\n" {
		t.Fatalf("%q", got)
	}
	if err := ReplacePreset(filepath.Join(t.TempDir(), FileName), 1, "x", "a", "/x", nil); !errors.Is(err, ErrChanged) {
		t.Fatalf("replace in a missing file: %v", err)
	}
}

func TestReplaceAndDeletePreset(t *testing.T) {
	path := write(t, sample)
	raw := "shop       ~/p/shop      --gh   # the shop"
	if err := ReplacePreset(path, 2, raw, "web shop", "~/p/shop", []string{"--yolo"}); err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(sample, raw, "web shop  ~/p/shop  --yolo   # the shop", 1)
	// The env lines follow the new name.
	want = strings.Replace(want, "env shop A=1 # note", `env "web shop" A=1 # note`, 1)
	if got := read(t, path); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
	// The old raw is stale now.
	if err := DeletePreset(path, 2, raw); !errors.Is(err, ErrChanged) {
		t.Fatalf("stale: %v", err)
	}
	if err := DeletePreset(path, 5, "api  /p/api"); err != nil {
		t.Fatal(err)
	}
	if got := read(t, path); got != strings.Replace(want, "api  /p/api\n", "", 1) {
		t.Fatalf("got:\n%s", got)
	}
	if got := read(t, path); strings.Count(got, "\n") != strings.Count(sample, "\n")-1 {
		t.Fatal("other lines changed")
	}
}

func TestGuardKind(t *testing.T) {
	path := write(t, sample)
	// An env line is not deleted as a preset, nor a preset as an env line.
	if err := DeletePreset(path, 6, "env * GH_TOKEN=$(tool personal)"); !errors.Is(err, ErrChanged) {
		t.Fatalf("%v", err)
	}
	if err := DeleteEnv(path, 5, "api  /p/api"); !errors.Is(err, ErrChanged) {
		t.Fatalf("%v", err)
	}
	if err := DeleteEnv(path, 99, "x"); !errors.Is(err, ErrChanged) {
		t.Fatalf("%v", err)
	}
	if read(t, path) != sample {
		t.Fatal("changed")
	}
}

func TestEnvEdits(t *testing.T) {
	path := write(t, sample)
	if err := AddEnv(path, "api", "B=2"); err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(sample, "env shop A=1 # note\n", "env shop A=1 # note\nenv api B=2\n", 1)
	if got := read(t, path); got != want {
		t.Fatalf("add:\n%s", got)
	}
	if err := ReplaceEnv(path, 7, "env shop A=1 # note", "shop", "A=3"); err != nil {
		t.Fatal(err)
	}
	want = strings.Replace(want, "env shop A=1 # note", "env shop A=3 # note", 1)
	if got := read(t, path); got != want {
		t.Fatalf("replace:\n%s", got)
	}
	if err := DeleteEnv(path, 6, "env * GH_TOKEN=$(tool personal)"); err != nil {
		t.Fatal(err)
	}
	if got := read(t, path); got != strings.Replace(want, "env * GH_TOKEN=$(tool personal)\n", "", 1) {
		t.Fatalf("delete:\n%s", got)
	}
	if err := ReplaceEnv(path, 6, "env shop A=3 # note", "shop", "bad name=1"); err == nil || errors.Is(err, ErrChanged) {
		t.Fatalf("invalid input: %v", err)
	}
}

func TestEnvAfterPresetsWhenNoEnvLines(t *testing.T) {
	path := write(t, "a /x\n\n# tail\n")
	if err := AddEnv(path, "*", "A=1"); err != nil {
		t.Fatal(err)
	}
	if got := read(t, path); got != "a /x\nenv * A=1\n\n# tail\n" {
		t.Fatalf("%q", got)
	}
}

func TestWriteKeepsMode(t *testing.T) {
	path := write(t, sample)
	if err := AddPreset(path, "n", "/n", nil); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o640 {
		t.Errorf("mode %v", fi.Mode())
	}
	if es, _ := os.ReadDir(filepath.Dir(path)); len(es) != 1 {
		t.Errorf("temp file left: %v", es)
	}
}

func TestDeletePresetDeletesItsEnv(t *testing.T) {
	path := write(t, sample)
	if err := DeletePreset(path, 2, "shop       ~/p/shop      --gh   # the shop"); err != nil {
		t.Fatal(err)
	}
	got := read(t, path)
	if strings.Contains(got, "env shop") || !strings.Contains(got, "env * GH_TOKEN") || !strings.Contains(got, "api  /p/api") {
		t.Fatalf("got:\n%s", got)
	}
}

func TestRenameKeepsEnvOfASharedName(t *testing.T) {
	path := write(t, "a  /x\na  /y\nenv a V=1\n")
	if err := ReplacePreset(path, 1, "a  /x", "b", "/x", nil); err != nil {
		t.Fatal(err)
	}
	if got := read(t, path); got != "b  /x\na  /y\nenv a V=1\n" {
		t.Fatalf("rename: %q", got)
	}
	if err := DeletePreset(path, 2, "a  /y"); err != nil {
		t.Fatal(err)
	}
	if got := read(t, path); strings.Contains(got, "env a") {
		t.Fatalf("delete: %q", got)
	}
}

func TestRenameFromQuotedName(t *testing.T) {
	path := write(t, "my app  /x\nenv \"my app\" V=1 # c\n")
	if err := ReplacePreset(path, 1, "my app  /x", "app", "/x", nil); err != nil {
		t.Fatal(err)
	}
	if got := read(t, path); got != "app  /x\nenv app V=1 # c\n" {
		t.Fatalf("%q", got)
	}
}

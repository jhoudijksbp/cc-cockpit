package confirm

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

type fake struct {
	out  string
	err  error
	args [][]string
}

func (f *fake) Run(name string, args ...string) (string, error) {
	f.args = append(f.args, append([]string{name}, args...))
	return f.out, f.err
}

func TestMac(t *testing.T) {
	line := `env * GH_TOKEN=$(tool "x")`
	for _, c := range []struct {
		name string
		out  string
		err  error
		want bool
		fail bool
	}{
		{"save", "Save\n", nil, true, false},
		{"gave up", "gave up\n", nil, false, false},
		{"cancel", "", errors.New("osascript: execution error: User canceled. (-128)"), false, false},
		{"broken", "", errors.New("osascript: not found"), false, true},
	} {
		f := &fake{out: c.out, err: c.err}
		got, err := Mac(f)(line)
		if got != c.want || (err != nil) != c.fail {
			t.Errorf("%s: %v %v", c.name, got, err)
		}
		if len(f.args) != 1 {
			t.Fatalf("%s: %v", c.name, f.args)
		}
		a := f.args[0]
		if len(a) != 6 || a[0] != "osascript" || a[1] != "-e" || a[3] != "--" || a[5] != Title {
			t.Fatalf("%s: argv %q", c.name, a)
		}
		if strings.Contains(a[2], "GH_TOKEN") || strings.Contains(a[2], "tool") {
			t.Errorf("the line is in the script: %s", a[2])
		}
		if !strings.Contains(a[4], line) {
			t.Errorf("the dialog text lacks the line: %q", a[4])
		}
		for _, want := range []string{"on run argv", `buttons {"Cancel", "Save"}`, `default button "Cancel"`, "giving up after 120"} {
			if !strings.Contains(a[2], want) {
				t.Errorf("script lacks %q", want)
			}
		}
	}
	if !reflect.DeepEqual(Timeout, 120) {
		t.Error("timeout")
	}
}

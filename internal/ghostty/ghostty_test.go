package ghostty

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

type fake struct {
	out string
	err error
	ran [][]string
}

func (f *fake) Run(name string, args ...string) (string, error) {
	f.ran = append(f.ran, append([]string{name}, args...))
	return f.out, f.err
}

func TestNormaliseTTY(t *testing.T) {
	for in, want := range map[string]string{
		"ttys012":       "/dev/ttys012",
		"/dev/ttys7":    "/dev/ttys7",
		" ttys001\n":    "/dev/ttys001",
		"??":            "",
		"/dev/console":  "",
		"ttys":          "",
		"ttys1; reboot": "",
		"/dev/ttys1\n2": "",
		"-ttys1":        "",
	} {
		got, ok := NormaliseTTY(in)
		if (want == "") == ok || got != want && ok {
			t.Errorf("NormaliseTTY(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
}

func TestFocus(t *testing.T) {
	f := &fake{out: "ok\n"}
	if err := Focus(f, "ttys012"); err != nil {
		t.Fatal(err)
	}
	want := [][]string{{"osascript", "-e", focusScript, "/dev/ttys012"}}
	if !reflect.DeepEqual(f.ran, want) {
		t.Errorf("ran %q", f.ran)
	}
	if strings.Contains(focusScript, "ttys") {
		t.Error("the tty must be an argument, not in the script")
	}
	cases := []struct{ out, want string }{
		{"notfound", "Ghostty has no terminal on /dev/ttys3"},
		{"error: boom", "Ghostty could not focus /dev/ttys3: boom"},
		{"", "Ghostty has no terminal on /dev/ttys3"},
	}
	for _, c := range cases {
		err := Focus(&fake{out: c.out}, "ttys3")
		if err == nil || err.Error() != c.want {
			t.Errorf("out %q: %v, want %q", c.out, err, c.want)
		}
	}
	bad := &fake{}
	if err := Focus(bad, "-e"); err == nil || len(bad.ran) != 0 {
		t.Errorf("invalid tty must not run anything: %v %v", err, bad.ran)
	}
	boom := errors.New("osascript: not allowed")
	if err := Focus(&fake{err: boom}, "ttys1"); !errors.Is(err, boom) {
		t.Errorf("runner error lost: %v", err)
	}
}

func TestOpenTab(t *testing.T) {
	f := &fake{out: "/dev/ttys042\n"}
	tty, err := OpenTab(f, "/home/me/billing-api", "claude-docker /home/me/billing-api --gh")
	if err != nil || tty != "/dev/ttys042" {
		t.Fatalf("%q %v", tty, err)
	}
	want := [][]string{{"osascript", "-e", openScript, "/home/me/billing-api", "claude-docker /home/me/billing-api --gh"}}
	if !reflect.DeepEqual(f.ran, want) {
		t.Errorf("ran %q", f.ran)
	}
	if tty, err := OpenTab(&fake{out: "ok"}, "/x", "claude-docker"); err != nil || tty != "" {
		t.Errorf("ok: %q %v", tty, err)
	}
	if _, err := OpenTab(&fake{out: "error: no window"}, "/x", "claude-docker"); err == nil || !strings.Contains(err.Error(), "no window") {
		t.Errorf("error output: %v", err)
	}
	for _, c := range [][2]string{{"", "x"}, {"rel", "x"}, {"-x", "y"}, {"/x", ""}, {"/x", "-e"}} {
		g := &fake{}
		if _, err := OpenTab(g, c[0], c[1]); err == nil || len(g.ran) != 0 {
			t.Errorf("%q should be refused", c)
		}
	}
}

func TestActivate(t *testing.T) {
	f := &fake{}
	if err := Activate(f); err != nil || !reflect.DeepEqual(f.ran, [][]string{{"open", "-b", Bundle}}) {
		t.Errorf("%v %q", err, f.ran)
	}
}

package jump

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// fake answers commands from recorded output and records what ran.
type fake struct {
	out  map[string]string
	errs map[string]string // command prefix -> error text
	ran  []string
}

func (f *fake) Run(name string, args ...string) (string, error) {
	cmd := name + " " + strings.Join(args, " ")
	f.ran = append(f.ran, cmd)
	for prefix, msg := range f.errs {
		if strings.HasPrefix(cmd, prefix) {
			return "", errors.New(msg)
		}
	}
	for prefix, out := range f.out {
		if strings.HasPrefix(cmd, prefix) {
			return out, nil
		}
	}
	return "", errors.New("unexpected: " + cmd)
}

var now = time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)

// Recorded shapes of macOS tmux and ps output.
const panes = "%1 /dev/ttys001 0 main\n%2 /dev/ttys002 1 main\n%3 /dev/ttys003 2 my work\n"

const ps = `ttys001     01:00:00 -zsh
ttys002     10:05 /opt/homebrew/bin/docker run --rm -it --init --security-opt no-new-privileges claude-code:local
ttys002     10:06 bash /Users/x/bin/claude-docker /Users/x/repos/webshop
ttys003   1-02:00:30 docker run --rm -it --init claude-code:local
??          10:05 docker run -d --name proxy caddy
`

func runner(created string) *fake {
	return &fake{out: map[string]string{
		"docker inspect":     created + "\n",
		"tmux list-panes":    panes,
		"ps -A":              ps,
		"tmux switch-client": "", "tmux select-window": "", "tmux select-pane": "",
	}}
}

func TestFindMatch(t *testing.T) {
	// ttys002's docker run started 10:05 ago; the container 2 s later.
	created := now.Add(-10*time.Minute - 5*time.Second + 2*time.Second).Format(time.RFC3339Nano)
	p, err := Find(runner(created), "abc", now)
	if err != nil {
		t.Fatal(err)
	}
	if p.ID != "%2" || p.Session != "main" || p.Window != "1" {
		t.Fatalf("got %+v", p)
	}
}

func TestFindNoPane(t *testing.T) {
	created := now.Add(-3 * time.Hour).Format(time.RFC3339Nano) // started outside tmux
	if _, err := Find(runner(created), "abc", now); !errors.Is(err, ErrNoPane) {
		t.Fatalf("got %v", err)
	}
}

func TestMatchAmbiguous(t *testing.T) {
	c := now.Add(-time.Minute)
	ls := []Launch{{Pane: Pane{ID: "%1"}, Start: c.Add(-time.Second)}, {Pane: Pane{ID: "%2"}, Start: c.Add(-3 * time.Second)}}
	if _, err := Match(c, ls); !errors.Is(err, ErrAmbiguous) {
		t.Fatalf("got %v", err)
	}
}

func TestFindWithoutContainerID(t *testing.T) {
	if _, err := Find(&fake{}, "", now); !errors.Is(err, ErrNoID) {
		t.Fatalf("got %v", err)
	}
}

func TestToRunsTmuxCommands(t *testing.T) {
	created := now.Add(-10*time.Minute - 4*time.Second).Format(time.RFC3339Nano)
	f := runner(created)
	if err := To(f, "abc", now); err != nil {
		t.Fatal(err)
	}
	want := []string{"tmux switch-client -t main", "tmux display-message -p #{client_tty}",
		"tmux select-window -t main:1", "tmux select-pane -t %2"}
	if got := f.ran[len(f.ran)-4:]; !reflect.DeepEqual(got, want) {
		t.Fatalf("ran %v, want %v", got, want)
	}
}

// From a notification click there is no current client: switch-client -t
// fails, and the client used last is switched instead.
func TestToOutsideAClient(t *testing.T) {
	created := now.Add(-10*time.Minute - 4*time.Second).Format(time.RFC3339Nano)
	f := runner(created)
	delete(f.out, "tmux switch-client")
	f.out["tmux list-clients"] = "1796390000 /dev/ttys004\n1796390500 /dev/ttys007\n"
	f.out["tmux switch-client -c"] = ""
	if err := To(f, "abc", now); err != nil {
		t.Fatal(err)
	}
	want := []string{"tmux switch-client -t main", "tmux list-clients -F #{client_activity} #{client_tty}",
		"tmux switch-client -c /dev/ttys007 -t main", "tmux select-window -t main:1", "tmux select-pane -t %2"}
	if got := f.ran[len(f.ran)-5:]; !reflect.DeepEqual(got, want) {
		t.Fatalf("ran\n%v\nwant\n%v", got, want)
	}
}

func TestParseEtime(t *testing.T) {
	cases := map[string]time.Duration{
		"00:05":      5 * time.Second,
		"10:05":      10*time.Minute + 5*time.Second,
		"01:00:00":   time.Hour,
		"1-02:00:30": 26*time.Hour + 30*time.Second,
	}
	for in, want := range cases {
		got, err := ParseEtime(in)
		if err != nil || got != want {
			t.Errorf("ParseEtime(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "5", "a:b", "x-01:00"} {
		if _, err := ParseEtime(bad); err == nil {
			t.Errorf("ParseEtime(%q): expected an error", bad)
		}
	}
}

// With tmux's short PATH, a command in Homebrew's folders is still found.
func TestLookOutsideThePath(t *testing.T) {
	dir := t.TempDir()
	tmux := filepath.Join(dir, "tmux")
	if err := os.WriteFile(tmux, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "plain"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", "/nonexistent")
	old := Folders
	Folders = []string{"/nonexistent", dir}
	defer func() { Folders = old }()
	if got := Look("tmux"); got != tmux {
		t.Fatalf("Look(tmux) = %q, want %q", got, tmux)
	}
	if got := Look("plain"); got != "" {
		t.Fatalf("a file that is not executable: Look = %q, want \"\"", got)
	}
	if got := Look("missing"); got != "" {
		t.Fatalf("Look(missing) = %q, want \"\"", got)
	}
}

const psTabs = `ttys001     01:00:00 -zsh
ttys002     10:05 docker run --rm -it --init claude-code:local
ttys011     05:00 /opt/homebrew/bin/docker run --rm -it --init claude-code:local
ttys012     05:01 docker run --rm -it --init claude-code:local
ttys013     00:30 docker run --rm -it --init claude-code:local
??          05:00 docker run --rm -it --init claude-code:local
`

func ghosttyRunner(created, ps, focus string) *fake {
	f := runner(created)
	f.out["ps -A"] = ps
	f.out["osascript"] = focus
	f.out["open -b"] = ""
	return f
}

func TestGoTmuxThenActivatesGhostty(t *testing.T) {
	created := now.Add(-10*time.Minute - 4*time.Second).Format(time.RFC3339Nano)
	f := ghosttyRunner(created, ps, "")
	if err := Go(f, "abc", now); err != nil {
		t.Fatal(err)
	}
	if got := f.ran[len(f.ran)-1]; got != "open -b com.mitchellh.ghostty" {
		t.Fatalf("last command %q", got)
	}
	if got := f.ran[len(f.ran)-2]; got != "tmux select-pane -t %2" {
		t.Fatalf("before that %q", got)
	}
}

// From the web page (no current client) the last-used client is switched,
// and the Ghostty tab on that client's terminal is focused.
func TestGoFocusesTheTmuxClientTab(t *testing.T) {
	created := now.Add(-10*time.Minute - 4*time.Second).Format(time.RFC3339Nano)
	f := ghosttyRunner(created, ps, "ok")
	delete(f.out, "tmux switch-client")
	f.out["tmux list-clients"] = "1796390000 /dev/ttys004\n1796390500 /dev/ttys007\n"
	f.out["tmux switch-client -c"] = ""
	if err := Go(f, "abc", now); err != nil {
		t.Fatal(err)
	}
	last := f.ran[len(f.ran)-1]
	if !strings.HasPrefix(last, "osascript -e ") || !strings.HasSuffix(last, " /dev/ttys007") {
		t.Fatalf("last command %q", last)
	}
}

func TestGoIgnoresAFailedActivate(t *testing.T) {
	created := now.Add(-10*time.Minute - 4*time.Second).Format(time.RFC3339Nano)
	f := ghosttyRunner(created, ps, "")
	delete(f.out, "open -b") // no Ghostty: the fake errors
	if err := Go(f, "abc", now); err != nil {
		t.Fatalf("a successful switch failed: %v", err)
	}
}

func TestGoFocusesTheGhosttyTab(t *testing.T) {
	// ttys013 started 30 s ago; the container 1 s later. No pane runs it.
	created := now.Add(-29 * time.Second).Format(time.RFC3339Nano)
	f := ghosttyRunner(created, psTabs, "ok\n")
	if err := Go(f, "abc", now); err != nil {
		t.Fatal(err)
	}
	last := f.ran[len(f.ran)-1]
	if !strings.HasPrefix(last, "osascript -e ") || !strings.HasSuffix(last, " /dev/ttys013") {
		t.Fatalf("last command %q", last)
	}
}

func TestGoWithoutTmux(t *testing.T) {
	created := now.Add(-29 * time.Second).Format(time.RFC3339Nano)
	f := ghosttyRunner(created, psTabs, "ok")
	delete(f.out, "tmux list-panes")
	f.errs = map[string]string{"tmux list-panes": "tmux: no server running on /private/tmp/tmux-501/default"}
	if err := Go(f, "abc", now); err != nil {
		t.Fatal(err)
	}
}

// tmux output that does not parse (a tmux that escapes the separator) is an
// error that names tmux, not a silent "no pane".
func TestGoTmuxUnreadable(t *testing.T) {
	created := now.Add(-29 * time.Second).Format(time.RFC3339Nano)
	f := ghosttyRunner(created, psTabs, "notfound")
	f.out["tmux list-panes"] = "%1\\011/dev/ttys001\n"
	err := Go(f, "abc", now)
	if err == nil || !strings.Contains(err.Error(), "tmux list-panes gave output I cannot read") {
		t.Fatalf("got %v", err)
	}
	// Ghostty still gets its chance.
	f = ghosttyRunner(created, psTabs, "ok")
	f.out["tmux list-panes"] = "%1\\011/dev/ttys001\n"
	if err := Go(f, "abc", now); err != nil {
		t.Fatalf("Ghostty fallback: %v", err)
	}
}

func TestPanesSessionWithSpace(t *testing.T) {
	ps, err := Panes(&fake{out: map[string]string{"tmux list-panes": panes}})
	if err != nil || len(ps) != 3 || ps[2].Session != "my work" || ps[2].Window != "2" || ps[2].TTY != "ttys003" {
		t.Fatalf("%+v %v", ps, err)
	}
}

func TestGoErrors(t *testing.T) {
	// Nothing started a container at that moment.
	f := ghosttyRunner(now.Add(-3*time.Hour).Format(time.RFC3339Nano), psTabs, "ok")
	if err := Go(f, "abc", now); !errors.Is(err, ErrNoTerminal) {
		t.Errorf("got %v", err)
	}
	// Two tabs started a container at that moment (ttys011 and ttys012).
	f = ghosttyRunner(now.Add(-5*time.Minute).Format(time.RFC3339Nano), psTabs, "ok")
	if err := Go(f, "abc", now); !errors.Is(err, ErrAmbiguous) {
		t.Errorf("got %v", err)
	}
	// Ghostty does not know the tty.
	f = ghosttyRunner(now.Add(-29*time.Second).Format(time.RFC3339Nano), psTabs, "notfound")
	if err := Go(f, "abc", now); err == nil || !strings.Contains(err.Error(), "no terminal on /dev/ttys013") {
		t.Errorf("got %v", err)
	}
	if err := Go(&fake{}, "", now); !errors.Is(err, ErrNoID) {
		t.Errorf("got %v", err)
	}
	for _, e := range []error{ErrNoTerminal, ErrAmbiguous} {
		if strings.Contains(e.Error(), "tmux pane started") {
			t.Errorf("text %q", e)
		}
	}
}

func TestMatchTTYCountsATerminalOnce(t *testing.T) {
	c := now.Add(-time.Minute)
	ls := []TTYLaunch{{TTY: "/dev/ttys5", Start: c.Add(-time.Second)}, {TTY: "/dev/ttys5", Start: c.Add(-2 * time.Second)}}
	if tty, err := MatchTTY(c, ls); err != nil || tty != "/dev/ttys5" {
		t.Fatalf("%q %v", tty, err)
	}
}

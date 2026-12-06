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
	out map[string]string
	ran []string
}

func (f *fake) Run(name string, args ...string) (string, error) {
	cmd := name + " " + strings.Join(args, " ")
	f.ran = append(f.ran, cmd)
	for prefix, out := range f.out {
		if strings.HasPrefix(cmd, prefix) {
			return out, nil
		}
	}
	return "", errors.New("unexpected: " + cmd)
}

var now = time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)

// Recorded shapes of macOS tmux and ps output.
const panes = "%1\t/dev/ttys001\tmain\t0\n%2\t/dev/ttys002\tmain\t1\n%3\t/dev/ttys003\twork\t2\n"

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
	want := []string{"tmux switch-client -t main", "tmux select-window -t main:1", "tmux select-pane -t %2"}
	if got := f.ran[len(f.ran)-3:]; !reflect.DeepEqual(got, want) {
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
	want := []string{"tmux switch-client -t main", "tmux list-clients -F #{client_activity} #{client_name}",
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

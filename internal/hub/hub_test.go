package hub

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"cc-cockpit/internal/presets"
)

// fake answers by command prefix and records every call.
type fake struct {
	out  map[string]string
	fail map[string]bool
	ran  []string
}

func (f *fake) Run(name string, args ...string) (string, error) {
	cmd := name + " " + strings.Join(args, " ")
	f.ran = append(f.ran, cmd)
	for prefix := range f.fail {
		if strings.HasPrefix(cmd, prefix) {
			return "", errors.New("failed: " + cmd)
		}
	}
	for prefix, out := range f.out {
		if strings.HasPrefix(cmd, prefix) {
			return out, nil
		}
	}
	return "", nil
}

func (f *fake) count(prefix string) int {
	n := 0
	for _, c := range f.ran {
		if strings.HasPrefix(c, prefix) {
			n++
		}
	}
	return n
}

func TestWindowSelectsExisting(t *testing.T) {
	f := &fake{}
	if err := Window(f, "/Users/me/.local/bin/cockpit"); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(f.ran, []string{"tmux select-window -t inbox"}) {
		t.Fatalf("ran %v", f.ran)
	}
}

func TestWindowCreatesWhenMissing(t *testing.T) {
	f := &fake{fail: map[string]bool{"tmux select-window": true}}
	if err := Window(f, "/Users/me/my bin/cockpit"); err != nil {
		t.Fatal(err)
	}
	want := "tmux new-window -n inbox '/Users/me/my bin/cockpit' inbox"
	if f.ran[1] != want {
		t.Fatalf("ran %q, want %q", f.ran[1], want)
	}
}

func TestLaunch(t *testing.T) {
	f := &fake{out: map[string]string{"tmux new-window": "%7\n"}}
	p := presets.Preset{Name: "shop", Folder: "/Users/me/My Projects/webshop", Options: []string{"--gh", "--egress-allowlist=it's"}}
	pane, err := Launch(f, p, "")
	if err != nil || pane != "%7" {
		t.Fatalf("pane %q, err %v", pane, err)
	}
	want := []string{
		"tmux new-window -P -F #{pane_id} -n shop -c /Users/me/My Projects/webshop",
		`tmux send-keys -t %7 claude-docker '/Users/me/My Projects/webshop' --gh '--egress-allowlist=it'\''s' Enter`,
	}
	if !reflect.DeepEqual(f.ran, want) {
		t.Fatalf("ran\n%v\nwant\n%v", f.ran, want)
	}
}

// Env assignments go before claude-docker as written, so `$(...)` runs in
// the window's shell when the line is typed.
func TestCommandEnv(t *testing.T) {
	p := presets.Preset{Name: "shop", Folder: "/x", Options: []string{"--gh"}, Env: []string{"GH_TOKEN=$(tool token work)", "A=1"}}
	if got, want := Command(p), "GH_TOKEN=$(tool token work) A=1 claude-docker /x --gh"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// A name typed at the start names the window instead of the preset.
func TestLaunchNamed(t *testing.T) {
	f := &fake{out: map[string]string{"tmux new-window": "%7\n"}}
	if _, err := Launch(f, presets.Preset{Name: "shop", Folder: "/x"}, "fix login"); err != nil {
		t.Fatal(err)
	}
	if want := "tmux new-window -P -F #{pane_id} -n fix login -c /x"; f.ran[0] != want {
		t.Fatalf("ran %q, want %q", f.ran[0], want)
	}
}

func TestLaunchWithoutWindowID(t *testing.T) {
	f := &fake{out: map[string]string{"tmux new-window": "\n"}}
	if _, err := Launch(f, presets.Preset{Name: "x", Folder: "/x"}, ""); err == nil {
		t.Fatal("expected an error")
	}
}

var now = time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)

// A runner where container c1 runs in pane %2 (as in the jump tests).
func paneRunner(capture string) *fake {
	created := now.Add(-10*time.Minute - 3*time.Second).Format(time.RFC3339Nano)
	return &fake{out: map[string]string{
		"docker inspect":    created + "\n",
		"tmux list-panes":   "%1 /dev/ttys001 0 main\n%2 /dev/ttys002 1 main\n",
		"ps -A":             "ttys002     10:05 docker run --rm -it --init claude-code:local\n",
		"tmux capture-pane": capture,
	}}
}

func TestPreviewLastNonBlankLines(t *testing.T) {
	var b strings.Builder
	for i := 1; i <= 20; i++ {
		b.WriteString("line " + string(rune('a'+i-1)) + "   \n\n")
	}
	p := &Previewer{R: paneRunner(b.String()), Now: func() time.Time { return now }}
	lines, err := p.Lines("c1")
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != PreviewLines || lines[0] != "line i" || lines[11] != "line t" {
		t.Fatalf("got %q", lines)
	}
}

func TestPreviewCachesPane(t *testing.T) {
	f := paneRunner("hello\n")
	p := &Previewer{R: f, Now: func() time.Time { return now }}
	for i := 0; i < 5; i++ {
		if _, err := p.Lines("c1"); err != nil {
			t.Fatal(err)
		}
	}
	if n := f.count("docker inspect"); n != 1 {
		t.Fatalf("pane looked up %d times, want once", n)
	}
	if n := f.count("tmux capture-pane -p -J -t %2"); n != 5 {
		t.Fatalf("captured %d times", n)
	}
	// A failed capture forgets the pane, so the next call looks it up again.
	f.fail = map[string]bool{"tmux capture-pane": true}
	if _, err := p.Lines("c1"); err == nil {
		t.Fatal("expected the capture error")
	}
	f.fail = nil
	if _, err := p.Lines("c1"); err != nil {
		t.Fatal(err)
	}
	if n := f.count("docker inspect"); n != 2 {
		t.Fatalf("pane looked up %d times after a failed capture, want 2", n)
	}
}

func TestPreviewOutsideTmux(t *testing.T) {
	f := paneRunner("")
	f.out["ps -A"] = ""
	p := &Previewer{R: f, Now: func() time.Time { return now }}
	if _, err := p.Lines("c1"); !errors.Is(err, ErrNoPane) {
		t.Fatalf("got %v", err)
	}
}

func TestEditorArgs(t *testing.T) {
	got := EditorArgs("/bin/zsh", "/cfg/presets")
	want := []string{"/bin/zsh", "-ic", `exec ${VISUAL:-${EDITOR:-vi}} "$1"`, "cockpit", "/cfg/presets"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q", got)
	}
	if got := EditorArgs("/opt/homebrew/bin/fish", "/p"); got[0] != "/bin/sh" || got[1] != "-c" {
		t.Fatalf("fish: %q", got)
	}
}

// The script really opens $1 with $EDITOR, the path as one word.
func TestEditorRuns(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "out")
	ed := filepath.Join(dir, "ed")
	os.WriteFile(ed, []byte("#!/bin/sh\nprintf '%s' \"$1\" > "+out+"\n"), 0o755)
	a := EditorArgs("/bin/sh", "/cfg/my presets")
	cmd := exec.Command(a[0], a[1:]...)
	cmd.Env = append(os.Environ(), "VISUAL=", "EDITOR="+ed)
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(out); string(b) != "/cfg/my presets" {
		t.Fatalf("editor got %q", b)
	}
}

func TestRenameWindow(t *testing.T) {
	f := paneRunner("")
	f.out["tmux display-message"] = "1\n"
	if err := RenameWindow(f, "c1", "-login bug", now); err != nil {
		t.Fatal(err)
	}
	if n := f.count("tmux rename-window -t %2 -- -login bug"); n != 1 {
		t.Fatalf("ran %v", f.ran)
	}
}

func TestRenameWindowKeepsSharedWindow(t *testing.T) {
	f := paneRunner("")
	f.out["tmux display-message"] = "2\n"
	if err := RenameWindow(f, "c1", "review", now); err != nil {
		t.Fatal(err)
	}
	if n := f.count("tmux rename-window"); n != 0 {
		t.Fatalf("renamed a window with two panes: %v", f.ran)
	}
}

func TestRenameWindowOutsideTmux(t *testing.T) {
	f := paneRunner("")
	f.out["ps -A"] = ""
	if err := RenameWindow(f, "c1", "review", now); err != nil {
		t.Fatalf("got %v", err)
	}
	if err := RenameWindow(f, "", "review", now); err != nil {
		t.Fatalf("no container: %v", err)
	}
}

// A preset without a name opens a window named by its label.
func TestLaunchNamelessWindow(t *testing.T) {
	f := &fake{out: map[string]string{"tmux new-window": "%7\n"}}
	if _, err := Launch(f, presets.Preset{Folder: "/x/web-shop", Options: []string{"--yolo"}}, ""); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(f.ran[0], "-n web-shop --yolo") {
		t.Fatalf("%v", f.ran)
	}
}

// zsh expands a word starting with "=" (=ls becomes /bin/ls): such a word is
// quoted, while "=" inside a word stays plain.
func TestQuoteLeadingEquals(t *testing.T) {
	for in, want := range map[string]string{"=ls": "'=ls'", "--opt=x": "--opt=x", "a=b": "a=b"} {
		if got := quote(in); got != want {
			t.Errorf("quote(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCommandTail(t *testing.T) {
	p := presets.Preset{Folder: "/home/me/shop-web", Options: []string{"--gh"}}
	if got := CommandTail(p, ""); got != Command(p) {
		t.Errorf("no tail: %q", got)
	}
	if got := CommandTail(p, "-- --resume abc"); got != "claude-docker /home/me/shop-web --gh -- --resume abc" {
		t.Errorf("tail: %q", got)
	}
	f := &fake{out: map[string]string{"tmux new-window": "%3\n", "tmux send-keys": ""}}
	if _, err := LaunchTail(f, p, "", "-- --resume abc"); err != nil {
		t.Fatal(err)
	}
	if last := f.ran[len(f.ran)-1]; last != "tmux send-keys -t %3 claude-docker /home/me/shop-web --gh -- --resume abc Enter" {
		t.Errorf("send-keys: %q", last)
	}
}

package launches

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestParseLauncher(t *testing.T) {
	cases := []struct {
		cmd  string
		args []string
		ok   bool
	}{
		{"claude-docker", []string{}, true},
		{"/usr/local/bin/claude-docker --yolo ~/Projects/web-shop", []string{"--yolo", "~/Projects/web-shop"}, true},
		{"bash /Users/x/src/claude-docker/run.sh --gh", []string{"--gh"}, true},
		{"claude-docker --gh -- \"fix the billing; drop it\"", []string{"--gh"}, true},
		{"claude-docker $(evil)", nil, false},
		{"claude-docker a;b", nil, false},
		{"bash /Users/x/bin/claude-docker /Users/x/git-work/cc-cockpit --yolo --gh -- fix it", []string{"/Users/x/git-work/cc-cockpit", "--yolo", "--gh"}, true},
		{"/bin/zsh /usr/local/bin/claude-docker --gh", []string{"--gh"}, true},
		{"vim claude-docker", nil, false},
		{"bash claude-docker-old --gh", nil, false},
		{"docker run --rm -it claude-code:local", nil, false},
		{"claude-docker " + strings.Repeat("a ", 21), nil, false},
		{"", nil, false},
	}
	for _, c := range cases {
		args, ok := ParseLauncher(c.cmd, Launcher)
		if ok != c.ok || (ok && !reflect.DeepEqual(args, c.args)) {
			t.Errorf("%q: %q, %v; want %q, %v", c.cmd, args, ok, c.args, c.ok)
		}
	}
}

const ps = `  101 ttys001  -zsh
  202 ttys004  /bin/bash /usr/local/bin/claude-docker --yolo
  203 ??       claude-docker --gh
  204 ttys007  bash /Users/x/src/claude-docker/run.sh ../infra --gh -- do it
  205 ttys008  claude-docker $(x)
  abc ttys009  claude-docker
  206 ttys010  bash /opt/homebrew/bin/claude-docker ~/w --gh
  207 ttys010  bash /opt/homebrew/Cellar/claude-docker/1.6.0/libexec/run.sh ~/w --gh
`

func TestParseProcs(t *testing.T) {
	// 202 is bash running the launcher script (a wrapper in ~/bin, say);
	// 203 has no terminal; 205 has a metacharacter; abc is no pid; 207 is the
	// launcher the shim 206 started, with the same arguments, so it counts once.
	want := []Proc{
		{PID: 202, TTY: "/dev/ttys004", Args: []string{"--yolo"}},
		{PID: 204, TTY: "/dev/ttys007", Args: []string{"../infra", "--gh"}},
		{PID: 206, TTY: "/dev/ttys010", Args: []string{"~/w", "--gh"}},
	}
	if got := ParseProcs(ps, Launcher); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v", got)
	}
}

func TestParseCwd(t *testing.T) {
	for out, want := range map[string]string{
		"p204\nfcwd\nn/home/me/Projects/web-shop\n": "/home/me/Projects/web-shop",
		"p204\nfcwd\n": "",
		"nrelative\n":  "",
		"":             "",
	} {
		if got := ParseCwd(out); got != want {
			t.Errorf("%q: %q want %q", out, got, want)
		}
	}
}

func TestSplit(t *testing.T) {
	cases := []struct {
		name, cwd string
		args      []string
		folder    string
		options   []string
	}{
		{"no folder: the cwd", "/w/web-shop", []string{"--yolo"}, "/w/web-shop", []string{"--yolo"}},
		{"nothing", "/w/web-shop", nil, "/w/web-shop", nil},
		{"relative", "/w/web-shop", []string{"../infra"}, "/w/infra", nil},
		{"home", "/w/x", []string{"~/Projects/billing-api", "--gh"}, "/home/me/Projects/billing-api", []string{"--gh"}},
		{"extra folders", "/w", []string{"--gh", "a", "b", "a", "--yolo"}, "/w/a", []string{"--gh", "/w/b", "--yolo"}},
		{"dot", "/w/web-shop", []string{"."}, "/w/web-shop", nil},
	}
	for _, c := range cases {
		folder, options := Split(c.cwd, c.args, "/home/me")
		if folder != c.folder || !reflect.DeepEqual(options, c.options) {
			t.Errorf("%s: %q %q; want %q %q", c.name, folder, options, c.folder, c.options)
		}
	}
}

type fake map[string]string

func (f fake) Run(name string, args ...string) (string, error) {
	if out, ok := f[name+" "+strings.Join(args, " ")]; ok {
		return out, nil
	}
	return "", errors.New("no such command")
}

func TestRunning(t *testing.T) {
	f := fake{
		"ps -A -o pid=,tty=,command=": "301 ttys010 claude-docker --yolo\n302 ttys011 claude-docker ~/Projects/infra\n303 ttys012 claude-docker\n",
		"lsof -a -p 301 -d cwd -Fn":   "p301\nfcwd\nn/home/me/Projects/web-shop\n",
		"lsof -a -p 302 -d cwd -Fn":   "p302\nfcwd\nn/tmp\n",
		// 303: lsof fails, the launcher is skipped.
	}
	got, err := Running(f, Launcher, "/home/me")
	if err != nil {
		t.Fatal(err)
	}
	want := []Launch{
		{Folder: "/home/me/Projects/web-shop", Options: []string{"--yolo"}, PID: 301, TTY: "/dev/ttys010"},
		{Folder: "/home/me/Projects/infra", PID: 302, TTY: "/dev/ttys011"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v", got)
	}
	if _, err := Running(fake{}, Launcher, "/h"); err == nil {
		t.Error("a failing ps must be an error")
	}
}

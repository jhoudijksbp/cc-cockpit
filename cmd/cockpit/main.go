// Command cockpit is cc-cockpit: one list, in tmux, of the Claude Code sessions
// that run in claude-docker containers, sorted by who needs you first.
//
//	cockpit feed      serve the sessions (runs in the feed container)
//	cockpit inbox     the list; Enter jumps to a session (tmux popup)
//	cockpit window    open or show the inbox in a tmux window of its own
//	cockpit status    one line for the tmux status bar
//	cockpit jump ID   switch tmux to the pane of session ID
//	cockpit open ID   a click on a notification: jump, bring Ghostty forward, log it
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"cc-cockpit/internal/alert"
	"cc-cockpit/internal/client"
	"cc-cockpit/internal/config"
	"cc-cockpit/internal/cost"
	"cc-cockpit/internal/feed"
	"cc-cockpit/internal/hub"
	"cc-cockpit/internal/inbox"
	"cc-cockpit/internal/jump"
	"cc-cockpit/internal/names"
	"cc-cockpit/internal/presets"
	"cc-cockpit/internal/priority"
	"cc-cockpit/internal/session"
	"cc-cockpit/internal/status"
)

var version = "dev"

const usage = `usage: cockpit <command>

  inbox           the list; Enter jumps, n new task, e edit presets, r name, p preview, 1-9 priority, q closes
  window          go to the home window "inbox" (prefix i), creating it when missing
  status          one line for the tmux status bar
  jump <session>  switch tmux to the pane of that session ID
  open <session>  what a click on a notification runs: jump there and bring Ghostty forward
  feed            serve the sessions (runs in the feed container)
  version         print the version
`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	var err error
	out := os.Stderr
	switch cmd, args := os.Args[1], os.Args[2:]; cmd {
	case "feed":
		err = runFeed(args)
	case "inbox":
		err = runInbox(args)
	case "window":
		// tmux's run-shell shows standard output, not standard error.
		out = os.Stdout
		err = runWindow()
	case "status":
		runStatus()
	case "jump":
		err = runJump(args)
	case "open":
		err = runOpen(args)
	case "version", "--version":
		fmt.Println("cockpit", version)
	case "help", "-h", "--help":
		fmt.Print(usage)
	default:
		fmt.Fprintf(os.Stderr, "cockpit: unknown command %q\n\n%s", cmd, usage)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(out, "cockpit:", err)
		os.Exit(1)
	}
}

func runFeed(args []string) error {
	fs := flag.NewFlagSet("feed", flag.ExitOnError)
	dir := fs.String("dir", "/h/sessions", "Claude Code's sessions directory (mounted read-only)")
	proc := fs.String("proc", "/proc", "the /proc tree of the Docker VM (--pid=host)")
	projects := fs.String("projects", "/h/projects", "Claude Code's transcripts, for the stats (read-only; empty = no stats)")
	teams := fs.String("teams", "/h/teams", "Claude Code's agent teams, for the teammates (read-only; empty = none)")
	listen := fs.String("listen", ":8080", "address to serve on")
	interval := fs.Duration("interval", time.Second, "how often to read the sessions")
	owner := fs.Bool("print-owner", false, "print the uid:gid that owns -dir and exit (install.sh runs the feed as it)")
	_ = fs.Parse(args)
	if *owner {
		st, err := os.Stat(*dir)
		if err != nil {
			return err
		}
		sys, ok := st.Sys().(*syscall.Stat_t)
		if !ok {
			return errors.New("no owner for " + *dir)
		}
		fmt.Printf("%d:%d\n", sys.Uid, sys.Gid)
		return nil
	}

	f := &feed.Feed{SessionsDir: *dir, ProcRoot: *proc, ProjectsDir: *projects, TeamsDir: *teams}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go f.Run(ctx, *interval)
	srv := &http.Server{Addr: *listen, Handler: f, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		<-ctx.Done()
		_ = srv.Shutdown(context.Background())
	}()
	fmt.Fprintf(os.Stderr, "cockpit feed %s: %s, serving %s\n", version, *dir, *listen)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func priorities() (*priority.Store, error) {
	return priority.Open(filepath.Join(config.Dir(), "priorities.json"))
}

func sessionNames() (*names.Store, error) {
	return names.Open(filepath.Join(config.Dir(), names.FileName))
}

func runInbox(args []string) error {
	fs := flag.NewFlagSet("inbox", flag.ExitOnError)
	_ = fs.Bool("stay", true, "kept for older tmux files; the inbox always stays open")
	_ = fs.Parse(args)
	prio, err := priorities()
	if err != nil {
		return err
	}
	nm, err := sessionNames()
	if err != nil {
		return err
	}
	url := config.FeedURL()
	pv := &hub.Previewer{R: jump.Exec{}}
	presetsPath := filepath.Join(config.Dir(), presets.FileName)
	prices, err := cost.Load(filepath.Join(config.Dir(), cost.FileName))
	notice := "Costs are estimates at list prices of " + cost.BuiltinDate + "; on a subscription nothing is billed per token."
	if err != nil {
		notice = "Check your prices file; from the wrong line on, built-in prices apply: " + err.Error()
	}
	m := inbox.Model{
		Fetch:       func() (session.Snapshot, error) { return client.Fetch(url, 2*time.Second) },
		Prio:        prio,
		Jump:        func(id string) error { return jump.To(jump.Exec{}, id, time.Now()) },
		Preview:     pv.Lines,
		Presets:     func() ([]presets.Preset, []error, error) { return presets.Load(presetsPath) },
		PresetsPath: presetsPath,
		Launch:      func(p presets.Preset, name string) (string, error) { return hub.Launch(jump.Exec{}, p, name) },
		PaneOf: func(container string) (string, error) {
			p, err := jump.Find(jump.Exec{}, container, time.Now())
			return p.ID, err
		},
		EditPresets: func() (*exec.Cmd, error) {
			if err := presets.Ensure(presetsPath); err != nil {
				return nil, err
			}
			return hub.Editor(presetsPath), nil
		},
		Names: nm,
		RenameWindow: func(container, name string) error {
			return hub.RenameWindow(jump.Exec{}, container, name, time.Now())
		},
		Prices: prices,
		Notice: notice,
	}
	_, err = tea.NewProgram(m, tea.WithAltScreen()).Run()
	return err
}

// runStatus never fails: the status bar must always get a line.
func runStatus() {
	prio, err := priorities()
	get := func(string) int { return priority.Default }
	if err == nil {
		get = prio.Get
	}
	snap, err := client.Fetch(config.FeedURL(), 300*time.Millisecond)
	fmt.Println(status.Line(snap, err, get))
	if err != nil {
		return
	}
	// P1 alerts (design S5); errors stay out of the status bar. A name the
	// user gave goes in the notification.
	if nm, err := sessionNames(); err == nil {
		names.Apply(snap.Sessions, nm.Get)
	}
	self, _ := os.Executable()
	n := alert.Notifier{R: jump.Exec{}, TerminalNotifier: alert.FindTerminalNotifier(), Self: self, Sound: config.Sound()}
	_ = alert.Run(config.StateDir(), snap.Sessions, get, n.Send)
}

func runJump(args []string) error {
	if len(args) != 1 {
		return errors.New("usage: cockpit jump <session-id>")
	}
	return jumpToSession(args[0])
}

func jumpToSession(id string) error {
	snap, err := client.Fetch(config.FeedURL(), 2*time.Second)
	if err != nil {
		return err
	}
	for _, s := range snap.Sessions {
		if s.ID == id || strings.HasPrefix(s.ID, id) {
			return jump.To(jump.Exec{}, s.ContainerID, time.Now())
		}
	}
	return fmt.Errorf("no live session %q", id)
}

// runOpen is what a click on a P1 notification runs (terminal-notifier
// -execute), outside tmux; it logs to the state directory.
func runOpen(args []string) error {
	if len(args) != 1 {
		return errors.New("usage: cockpit open <session-id>")
	}
	return alert.Click(jump.Exec{}, config.StateDir(), args[0], jumpToSession, time.Now())
}

// runWindow shows the home window, creating it when missing (design H1). It
// runs from tmux's run-shell, which may not set $TMUX.
func runWindow() error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	return hub.Window(jump.Exec{}, self)
}

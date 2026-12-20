// Command cockpit is cc-cockpit: one list, in tmux, of the Claude Code sessions
// that run in claude-docker containers, sorted by who needs you first.
//
//	cockpit feed      serve the sessions (runs in the feed container)
//	cockpit inbox     the list; Enter jumps to a session (tmux popup)
//	cockpit web       the sessions as a web page, grouped by preset
//	cockpit window    open or show the inbox in a tmux window of its own
//	cockpit status    one line for the tmux status bar
//	cockpit jump ID   switch tmux to the pane of session ID
//	cockpit open ID   a click on a notification: jump, bring Ghostty forward, log it
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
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
	"cc-cockpit/internal/confirm"
	"cc-cockpit/internal/cost"
	"cc-cockpit/internal/feed"
	"cc-cockpit/internal/history"
	"cc-cockpit/internal/hub"
	"cc-cockpit/internal/inbox"
	"cc-cockpit/internal/jump"
	"cc-cockpit/internal/names"
	"cc-cockpit/internal/presets"
	"cc-cockpit/internal/priority"
	"cc-cockpit/internal/session"
	"cc-cockpit/internal/status"
	"cc-cockpit/internal/units"
	"cc-cockpit/internal/web"
)

var version = "dev"

const usage = `usage: cockpit <command>

  inbox           the list; Enter jumps, n new task, e edit presets, r name, p preview, 1-9 priority, q closes
  web             serve the sessions as a web page on 127.0.0.1 (--listen, --origin)
  window          go to the home window "inbox" (prefix i), creating it when missing
  status          one line for the tmux status bar
  jump <session>  switch tmux to the pane of that session ID
  open <session>  what a click on a notification runs: jump there and bring Ghostty forward
  units           list the context units (--json for the machine view; --units <dir>)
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
	case "web":
		err = runWeb(args)
	case "units":
		err = runUnits(args, os.Stdout)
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
	registry := fs.String("registry", "/h/sessions.d", "claude-docker's session registry, a directory per container (read-only; empty = none)")
	proc := fs.String("proc", "/proc", "the /proc tree of the Docker VM (--pid=host)")
	projects := fs.String("projects", "/h/projects", "Claude Code's transcripts, for the stats (read-only; empty = no stats)")
	teams := fs.String("teams", "/h/teams", "Claude Code's agent teams, for the teammates (read-only; empty = none)")
	listen := fs.String("listen", ":8080", "address to serve on")
	interval := fs.Duration("interval", time.Second, "how often to read the sessions")
	owner := fs.Bool("print-owner", false, "print the uid:gid that owns -registry, else -dir, and exit (install.sh runs the feed as it)")
	_ = fs.Parse(args)
	if *owner {
		// The registry first: the session user creates it, while with a
		// registry the sessions directory may be no more than the mount
		// point of the containers' own, created by the engine as root.
		path := *dir
		if _, err := os.Stat(*registry); *registry != "" && err == nil {
			path = *registry
		}
		st, err := os.Stat(path)
		if err != nil {
			return err
		}
		sys, ok := st.Sys().(*syscall.Stat_t)
		if !ok {
			return errors.New("no owner for " + path)
		}
		fmt.Printf("%d:%d\n", sys.Uid, sys.Gid)
		return nil
	}

	f := &feed.Feed{SessionsDir: *dir, RegistryDir: *registry, ProcRoot: *proc, ProjectsDir: *projects, TeamsDir: *teams}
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
	prefsPath := filepath.Join(config.StateDir(), inbox.PrefsFileName)
	prices, err := cost.Load(filepath.Join(config.Dir(), cost.FileName))
	notice := "Costs are estimates at list prices of " + cost.BuiltinDate + "; on a subscription nothing is billed per token."
	if err != nil {
		notice = "Check your prices file; from the wrong line on, built-in prices apply: " + err.Error()
	}
	m := inbox.Model{
		Fetch:       func() (session.Snapshot, error) { return client.Fetch(url, 2*time.Second) },
		Prio:        prio,
		Jump:        func(id string) error { return jump.Go(jump.Exec{}, id, time.Now()) },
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
		Prices:    prices,
		Notice:    notice,
		Prefs:     inbox.LoadPrefs(prefsPath),
		SavePrefs: func(p inbox.Prefs) error { return inbox.SavePrefs(prefsPath, p) },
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
	// P1 alerts (design S5); errors stay out of the status bar. The name
	// shown is the user's, else Claude's if not automatic, else the default.
	nameOf := func(string) string { return "" }
	if nm, err := sessionNames(); err == nil {
		nameOf = nm.Get
	}
	ps, _, _ := presets.Load(filepath.Join(config.Dir(), presets.FileName)) // none: the repo's name
	names.Apply(snap.Sessions, nameOf, ps)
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
			return jump.Go(jump.Exec{}, s.ContainerID, time.Now())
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

// originFlag collects the repeatable --origin.
type originFlag []string

func (o *originFlag) String() string { return strings.Join(*o, ",") }

func (o *originFlag) Set(v string) error {
	if err := web.ValidateOrigin(v); err != nil {
		return err
	}
	*o = append(*o, v)
	return nil
}

// runUnits prints the context units of the units folder without a server:
// the JSON view with --json, else a short list. It writes no file.
func runUnits(args []string, w io.Writer) error {
	fs := flag.NewFlagSet("units", flag.ExitOnError)
	unitsDir := fs.String("units", "", "folder of context unit files (default: units in the config file)")
	asJSON := fs.Bool("json", false, "print the JSON view (version 1) instead of a list")
	_ = fs.Parse(args)
	dir := config.Units()
	if *unitsDir != "" {
		dir = *unitsDir
	}
	if home, err := os.UserHomeDir(); err == nil && (dir == "~" || strings.HasPrefix(dir, "~/")) {
		dir = filepath.Join(home, dir[1:])
	}
	if dir == "" {
		return errors.New("no units folder: pass --units <dir> or set units= in the config file")
	}
	us, errs, err := units.Load(dir, nil)
	if err != nil {
		return err
	}
	for _, e := range errs {
		fmt.Fprintln(os.Stderr, "cockpit: skipped", e)
	}
	v := units.BuildView(dir, us)
	if *asJSON {
		return json.NewEncoder(w).Encode(v)
	}
	for _, u := range v.Units {
		where := "parked"
		switch {
		case u.Ongoing:
			where = "ongoing"
		case u.Rank != nil:
			where = fmt.Sprintf("P%d", *u.Rank)
		}
		fmt.Fprintf(w, "%-8s %s (%s): %d open tasks\n", where, u.Name, u.Slug, len(u.Tasks))
	}
	return nil
}

// runWeb serves the web page on the host, where tmux and the stores are.
func runWeb(args []string) error {
	fs := flag.NewFlagSet("web", flag.ExitOnError)
	listen := fs.String("listen", web.DefaultListen, "loopback address to serve on")
	var origins originFlag
	fs.Var(&origins, "origin", "extra origin allowed to call the API, e.g. http://127.0.0.1:8000 (repeatable)")
	unitsDir := fs.String("units", "", "folder of context unit files (default: units in the config file)")
	histFile := fs.String("history", "", "file of ended sessions, for Resume (default: history in the config file)")
	unitStateFile := fs.String("unit-state", "", "file of the sessions, task links and launch of the units (default: unit_state in the config file, else unit-state.json in the state folder)")
	syncCmd := fs.String("sync-command", "", "shell command behind Sync now (default: sync_command in the config file)")
	template := fs.String("unit-template", "", "template for a new unit file (default: unit_template in the config file, else a built-in body)")
	_ = fs.Parse(args)
	if err := web.ValidateListen(*listen); err != nil {
		return err
	}
	prio, err := priorities()
	if err != nil {
		return err
	}
	nm, err := sessionNames()
	if err != nil {
		return err
	}
	prices, err := cost.Load(filepath.Join(config.Dir(), cost.FileName))
	if err != nil {
		// Like the inbox: from the wrong line on, built-in prices apply.
		fmt.Fprintln(os.Stderr, "cockpit: check your prices file:", err)
	}
	ln, err := net.Listen("tcp", *listen)
	if err != nil {
		return err
	}
	url := config.FeedURL()
	terminal, note := config.Terminal()
	if note != "" {
		fmt.Fprintln(os.Stderr, "cockpit:", note)
	}
	home, _ := os.UserHomeDir()
	tilde := func(p string) string {
		if p == "~" || strings.HasPrefix(p, "~/") {
			return filepath.Join(home, p[1:])
		}
		return p
	}
	units := config.Units()
	if *unitsDir != "" {
		units = tilde(*unitsDir)
	}
	histPath := config.History(units)
	if *histFile != "" {
		histPath = tilde(*histFile)
	}
	unitState := config.UnitState(units)
	if *unitStateFile != "" {
		unitState = tilde(*unitStateFile)
	}
	var hist *history.Store
	if histPath != "" && units != "" {
		hist = history.Open(histPath, time.Now)
	}
	sync := config.SyncCommand()
	if *syncCmd != "" {
		sync = *syncCmd
	}
	unitTemplate := config.UnitTemplate()
	if *template != "" {
		unitTemplate = tilde(*template)
	}
	h := web.New(web.Config{
		History:      hist,
		SyncCommand:  sync,
		UnitsDir:     units,
		UnitState:    unitState,
		UnitTemplate: unitTemplate,
		Port:         ln.Addr().(*net.TCPAddr).Port,
		Origins:      origins,
		Fetch:        func() (session.Snapshot, error) { return client.Fetch(url, 2*time.Second) },
		Prio:         prio,
		Names:        nm,
		PresetsPath:  filepath.Join(config.Dir(), presets.FileName),
		Prices:       prices,
		Runner:       jump.Exec{},
		Confirm:      confirm.Mac(jump.Exec{}),
		Terminal:     terminal,
		Home:         home,
		ExtraRoots:   []string{"/tmp"},
		Jump:         func(id string) error { return jump.Go(jump.Exec{}, id, time.Now()) },
		Rename: func(container, name string) error {
			return hub.RenameWindow(jump.Exec{}, container, name, time.Now())
		},
	})
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	h.MigrateUnits()
	if hist != nil { // the history is also kept while no page is open
		h.SweepPrompts()
		go func() {
			for {
				h.Observe()
				select {
				case <-ctx.Done():
					return
				case <-time.After(history.ObserveEvery):
				}
			}
		}()
	}
	srv := &http.Server{Handler: h, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		<-ctx.Done()
		_ = srv.Shutdown(context.Background())
	}()
	fmt.Fprintf(os.Stderr, "cockpit web %s: http://%s/, new sessions open in %s\n", version, ln.Addr(), terminal)
	if err := srv.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

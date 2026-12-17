package main

import (
	"errors"
	"flag"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"time"

	"cc-cockpit/internal/config"
	"cc-cockpit/internal/hook"
	"cc-cockpit/internal/web"
)

// runHook is `cockpit hook install|uninstall|print`: the SessionStart hook in
// claude-docker's settings file that gives each session its unit's context.
func runHook(args []string) error {
	if len(args) < 1 {
		return errors.New("usage: cockpit hook install|uninstall|print [--settings FILE] [--url URL]")
	}
	fs := flag.NewFlagSet("hook", flag.ExitOnError)
	home, _ := os.UserHomeDir()
	settings := fs.String("settings", filepath.Join(home, ".claude", "settings.docker.json"), "claude-docker's settings file")
	url := fs.String("url", hookURL(), "cockpit web as a container reaches it")
	_ = fs.Parse(args[1:])
	switch args[0] {
	case "install":
		changed, backup, err := hook.Install(*settings, *url, time.Now())
		if errors.Is(err, hook.ErrNoSettings) {
			return fmt.Errorf("%s does not exist; claude-docker uses it only when it does, so it is not created (see: cockpit hook print)", *settings)
		}
		if err != nil {
			return fmt.Errorf("%s: %w", *settings, err)
		}
		if changed {
			fmt.Printf("Added the unit context hook to %s (backup: %s)\n", *settings, backup)
		} else {
			fmt.Printf("The unit context hook is in %s already\n", *settings)
		}
	case "uninstall":
		changed, err := hook.Uninstall(*settings)
		if err != nil {
			return fmt.Errorf("%s: %w", *settings, err)
		}
		if changed {
			fmt.Printf("Removed the unit context hook from %s\n", *settings)
		}
	case "print":
		e, err := hook.Entry(*url)
		if err != nil {
			return err
		}
		fmt.Printf("Add this to \"hooks\" > \"SessionStart\" (a list) in %s:\n%s", *settings, hook.Encode(e))
	default:
		return fmt.Errorf("unknown hook command %q: install, uninstall or print", args[0])
	}
	return nil
}

// hookURL is cockpit web as a container reaches it: host.docker.internal at
// the port of `listen` in the config, else the default port.
func hookURL() string {
	addr := config.Listen()
	if addr == "" {
		addr = web.DefaultListen
	}
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		_, port, _ = net.SplitHostPort(web.DefaultListen)
	}
	return "http://host.docker.internal:" + port
}

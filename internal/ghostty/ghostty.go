// Package ghostty drives the Ghostty terminal on macOS: bringing it to the
// front, focusing the terminal on a tty and opening a tab. Every script gets
// its input as an argument (`on run argv`), never inside the script text.
package ghostty

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// Bundle is Ghostty's bundle identifier.
const Bundle = "com.mitchellh.ghostty"

// Runner runs a command and returns its standard output. jump.Runner fits.
type Runner interface {
	Run(name string, args ...string) (string, error)
}

var ttyRe = regexp.MustCompile(`^/dev/ttys[0-9]+$`)

// NormaliseTTY turns what ps prints (ttys012) into what Ghostty reports
// (/dev/ttys012). ok is false for anything that is not such a terminal.
func NormaliseTTY(tty string) (string, bool) {
	tty = strings.TrimSpace(tty)
	if !strings.HasPrefix(tty, "/dev/") {
		tty = "/dev/" + tty
	}
	return tty, ttyRe.MatchString(tty)
}

// Activate brings Ghostty to the front. `open -b` needs no Automation
// permission, unlike the AppleScript.
func Activate(r Runner) error {
	_, err := r.Run("open", "-b", Bundle)
	return err
}

// Focus shows the Ghostty terminal on tty ("ttys012" or "/dev/ttys012"): the
// app, its window, the tab and the terminal.
func Focus(r Runner, tty string) error {
	tty, ok := NormaliseTTY(tty)
	if !ok {
		return errors.New("invalid tty")
	}
	out, err := r.Run("osascript", "-e", focusScript, tty)
	if err != nil {
		return err
	}
	out = strings.TrimSpace(out)
	if rest, ok := strings.CutPrefix(out, "error:"); ok {
		return fmt.Errorf("Ghostty could not focus %s: %s", tty, strings.TrimSpace(rest))
	}
	if out != "ok" {
		return fmt.Errorf("Ghostty has no terminal on %s", tty)
	}
	return nil
}

// OpenTab opens a tab (or the first window) in folder and types line there.
// It returns the new terminal's tty in /dev/ form, "" when Ghostty did not
// say; a session started there cannot then be tied to the tab.
func OpenTab(r Runner, folder, line string) (tty string, err error) {
	// Absolute folder: it cannot pass as an osascript option. Same for line.
	if !strings.HasPrefix(folder, "/") {
		return "", errors.New("the folder must be an absolute path")
	}
	if line == "" || strings.HasPrefix(line, "-") {
		return "", errors.New("invalid command line")
	}
	out, err := r.Run("osascript", "-e", openScript, folder, line)
	if err != nil {
		return "", fmt.Errorf("could not open a Ghostty tab: %w", err)
	}
	out = strings.TrimSpace(out)
	if rest, ok := strings.CutPrefix(out, "error:"); ok {
		return "", fmt.Errorf("Ghostty could not open a tab: %s", strings.TrimSpace(rest))
	}
	if t, ok := NormaliseTTY(out); ok && out != "" {
		return t, nil
	}
	return "", nil
}

// focusScript finds the terminal first and acts afterwards. It walks by
// stable IDs, never by index: focusing reorders windows. The app is brought
// forward first, then its window, then tab and terminal; the other way round
// macOS sometimes leaves the browser in front.
const focusScript = `on run argv
  set target to item 1 of argv
  tell application "Ghostty"
    set found to missing value
    -- Store each ID list in a variable first: looping over "id of every
    -- window" directly yields references that cannot be used as an id.
    set wids to id of every window
    repeat with i from 1 to count of wids
      try
        set w to window id (item i of wids)
        set tids to id of every tab of w
        repeat with j from 1 to count of tids
          set t to tab id (item j of tids) of w
          set rids to id of every terminal of t
          repeat with k from 1 to count of rids
            set trm to terminal id (item k of rids) of t
            if (tty of trm) is target then
              set found to {w, t, trm}
              exit repeat
            end if
          end repeat
          if found is not missing value then exit repeat
        end repeat
      end try
      if found is not missing value then exit repeat
    end repeat
    if found is missing value then return "notfound"
    activate
    try
      activate window (item 1 of found)
    end try
    try
      select tab (item 2 of found)
    end try
    try
      focus (item 3 of found)
    on error e
      return "error: " & e
    end try
    return "ok"
  end tell
end run`

// openScript opens a tab in a folder and types a line. It returns the new
// tab's tty, or "ok".
const openScript = `on run argv
  set theDir to item 1 of argv
  set theLine to item 2 of argv
  tell application "Ghostty"
    activate
    try
      set cfg to new surface configuration
      set initial working directory of cfg to theDir
      set initial input of cfg to theLine & linefeed
      if (count of windows) is 0 then
        set w to new window with configuration cfg
        set t to selected tab of w
      else
        set t to new tab in front window with configuration cfg
      end if
    on error e
      return "error: " & e
    end try
    try
      return tty of focused terminal of t
    on error
      return "ok"
    end try
  end tell
end run`

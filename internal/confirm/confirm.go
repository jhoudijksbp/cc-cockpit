// Package confirm asks the user to confirm something in a native macOS
// dialog, outside the web page: an env line is shell code that runs at every
// start, so a page (or whoever drives it) must not be able to save one alone.
package confirm

import (
	"strings"

	"cc-cockpit/internal/jump"
)

// Title is the dialog's title.
const Title = "cc-cockpit"

// Timeout is how long the dialog waits, in seconds, before it counts as
// cancelled.
const Timeout = 120

// script shows argv's item 1 (the text) and item 2 (the title) and answers
// with the button, or "gave up". Nothing the user typed is in the script.
const script = `on run argv
	set r to display dialog (item 1 of argv) with title (item 2 of argv) buttons {"Cancel", "Save"} default button "Cancel" cancel button "Cancel" giving up after 120
	if gave up of r then return "gave up"
	return button returned of r
end run`

// Mac returns a function that shows line in the dialog and reports whether
// the user chose Save. Cancel, the timeout and closing the dialog are
// (false, nil); only a failure to show it is an error.
func Mac(r jump.Runner) func(line string) (bool, error) {
	return func(line string) (bool, error) {
		out, err := r.Run("osascript", "-e", script, "--",
			"Save this line? It runs as shell code at every start:\n\n"+line, Title)
		if err != nil {
			if strings.Contains(err.Error(), "User canceled") || strings.Contains(err.Error(), "(-128)") {
				return false, nil
			}
			return false, err
		}
		return strings.TrimSpace(out) == "Save", nil
	}
}

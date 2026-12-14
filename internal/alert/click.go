package alert

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"cc-cockpit/internal/ghostty"
	"cc-cockpit/internal/jump"
)

// ClickLog records each click on a notification and what came of it: the
// click runs outside tmux and any terminal, so nobody sees its errors.
const ClickLog = "click.log"

// maxLog is the size from which the log starts over.
const maxLog = 64 << 10

// Click handles a click on a session's notification: go to its pane, then
// bring Ghostty to the front (open -b needs no Automation permission, unlike
// terminal-notifier's -activate). Ghostty comes forward even when the jump
// fails. The outcome goes to the log in dir.
func Click(r jump.Runner, dir, id string, jumpTo func(id string) error, now time.Time) error {
	err := jumpTo(id)
	aerr := ghostty.Activate(r)
	result := "ok"
	switch {
	case err != nil:
		result = "jump: " + err.Error()
	case aerr != nil:
		result = "ghostty: " + aerr.Error()
	}
	logClick(dir, fmt.Sprintf("%s open %s: %s\n", now.Format(time.RFC3339), id, result))
	if err != nil {
		return err
	}
	return aerr
}

func logClick(dir, line string) {
	if os.MkdirAll(dir, 0o700) != nil {
		return
	}
	path := filepath.Join(dir, ClickLog)
	flags := os.O_CREATE | os.O_WRONLY | os.O_APPEND
	if st, err := os.Stat(path); err == nil && st.Size() > maxLog {
		flags |= os.O_TRUNC
	}
	f, err := os.OpenFile(path, flags, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.WriteString(line)
}

package hub

import (
	"os"
	"os/exec"
	"path/filepath"
)

// editorScript opens $1 in the user's editor: $VISUAL, else $EDITOR, else vi.
const editorScript = `exec ${VISUAL:-${EDITOR:-vi}} "$1"`

// EditorArgs is the command that opens path in the user's editor. It goes
// through their interactive shell: the inbox window runs with tmux's
// environment, which may lack the EDITOR and PATH set in ~/.zshrc. A shell
// that does not speak POSIX (fish) gives way to /bin/sh.
func EditorArgs(shell, path string) []string {
	switch filepath.Base(shell) {
	case "zsh", "bash", "ksh":
		return []string{shell, "-ic", editorScript, "cockpit", path}
	}
	return []string{"/bin/sh", "-c", editorScript, "cockpit", path}
}

// Editor returns the command that opens path in the user's editor.
func Editor(path string) *exec.Cmd {
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/zsh" // macOS's default
		if _, err := os.Stat(shell); err != nil {
			shell = "/bin/sh"
		}
	}
	a := EditorArgs(shell, path)
	return exec.Command(a[0], a[1:]...)
}

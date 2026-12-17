package procfs

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const idA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

// fakeProc builds a /proc tree. Each process: host pid, name, start time,
// NSpid line values, cgroup content.
type proc struct {
	pid    int
	comm   string
	start  string
	nspid  string
	cgroup string
}

func fakeProc(t *testing.T, self string, procs ...proc) string {
	t.Helper()
	root := t.TempDir()
	for _, p := range procs {
		dir := filepath.Join(root, fmt.Sprint(p.pid))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		// State (field 3), fields 4..21, then the start time as field 22.
		rest := strings.Repeat("0 ", 18) + p.start + " 0 0"
		stat := fmt.Sprintf("%d (%s) S %s", p.pid, p.comm, rest)
		must(t, os.WriteFile(filepath.Join(dir, "stat"), []byte(stat), 0o444))
		must(t, os.WriteFile(filepath.Join(dir, "status"), []byte("Name:\tx\nNSpid:\t"+p.nspid+"\nVmRSS:\t1\n"), 0o444))
		must(t, os.WriteFile(filepath.Join(dir, "cgroup"), []byte(p.cgroup), 0o444))
	}
	must(t, os.Symlink(self, filepath.Join(root, "self")))
	must(t, os.MkdirAll(filepath.Join(root, "sys"), 0o755)) // non-numeric entries are skipped
	return root
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestScanHostView(t *testing.T) {
	root := fakeProc(t, "900",
		proc{1, "init", "1", "1", "0::/\n"},
		proc{5001, "claude (main) x", "54850609", "5001\t1275", "0::/docker/" + idA + "\n"},
		proc{900, "cockpit", "99", "900", "0::/docker/bbbb\n"},
	)
	tab, err := Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	if !tab.HostView {
		t.Fatal("expected a host view")
	}
	if got, ok := tab.Procs[Key{"54850609", 1275}]; !ok || got != idA {
		t.Fatalf("claude process not found with its container: %q %v", got, ok)
	}
	if _, ok := tab.Procs[Key{"1", 1}]; !ok {
		t.Fatal("init not in table")
	}
}

func TestScanSystemdCgroup(t *testing.T) {
	root := fakeProc(t, "7",
		proc{1, "init", "1", "1", ""},
		proc{7, "claude", "10", "7\t397", "0::/system.slice/docker-" + idA + ".scope\n"},
	)
	tab, _ := Scan(root)
	if tab.Procs[Key{"10", 397}] != idA {
		t.Fatalf("got %+v", tab.Procs)
	}
}

func TestScanOwnNamespaceOnly(t *testing.T) {
	root := fakeProc(t, "1", proc{1, "cockpit", "5", "1", "0::/\n"})
	tab, err := Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	if tab.HostView {
		t.Fatal("a tree where the reader is PID 1 is not a host view")
	}
}

func TestScanMissingRoot(t *testing.T) {
	if _, err := Scan(filepath.Join(t.TempDir(), "none")); err == nil {
		t.Fatal("expected an error")
	}
}

// Claude lists the main claude processes only: not a claude process started
// by another one, not other commands.
func TestScanClaude(t *testing.T) {
	root := fakeProc(t, "900",
		proc{1, "init", "1", "1", ""},
		proc{10, "claude", "10", "10\t1463", "0::/docker/" + idA + "\n"},
		proc{11, "node", "11", "11\t1500", ""},
	)
	// pid 12: a claude child of pid 10.
	dir := filepath.Join(root, "12")
	must(t, os.MkdirAll(dir, 0o755))
	must(t, os.WriteFile(filepath.Join(dir, "stat"), []byte("12 (claude) S 10 "+strings.Repeat("0 ", 17)+"12 0"), 0o444))
	must(t, os.WriteFile(filepath.Join(dir, "status"), []byte("NSpid:\t12\t1600\n"), 0o444))
	must(t, os.WriteFile(filepath.Join(dir, "cgroup"), []byte(""), 0o444))
	tab, err := Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(tab.Claude) != 1 || tab.Claude[0] != (Proc{Key{"10", 1463}, 10, idA}) {
		t.Fatalf("claude processes: %+v", tab.Claude)
	}
	if _, ok := tab.Procs[Key{"12", 1600}]; !ok {
		t.Fatal("the child is still a live process")
	}
}

func TestSessionID(t *testing.T) {
	root := t.TempDir()
	fd := filepath.Join(root, "10", "fd")
	must(t, os.MkdirAll(fd, 0o755))
	must(t, os.Symlink("/dev/null", filepath.Join(fd, "0")))
	must(t, os.Symlink("socket:[123]", filepath.Join(fd, "1")))
	must(t, os.Symlink("/tmp/claude-501/-workspaces-cc-cockpit/551197dc-8384-4333-b544-0bf1fce82ce0/tasks", filepath.Join(fd, "34")))
	if got := SessionID(root, 10); got != "551197dc-8384-4333-b544-0bf1fce82ce0" {
		t.Fatalf("got %q", got)
	}
	if got := SessionID(root, 11); got != "" {
		t.Fatalf("no such process: %q", got)
	}
}

// A claude started from a session's shell inherits the shell's output file,
// which lies in the session's folder: that does not make it the session.
func TestSessionIDSkipsInheritedStdio(t *testing.T) {
	root := t.TempDir()
	fd := filepath.Join(root, "12", "fd")
	must(t, os.MkdirAll(fd, 0o755))
	out := "/tmp/claude-501/-workspaces-cc-cockpit/551197dc-8384-4333-b544-0bf1fce82ce0/tasks/b1.output"
	must(t, os.Symlink("pipe:[7]", filepath.Join(fd, "0")))
	must(t, os.Symlink(out, filepath.Join(fd, "1")))
	must(t, os.Symlink(out, filepath.Join(fd, "2")))
	must(t, os.Symlink(out, filepath.Join(fd, "5"))) // a duplicate of stdout
	if got := SessionID(root, 12); got != "" {
		t.Fatalf("got %q, want none from inherited stdio", got)
	}
}

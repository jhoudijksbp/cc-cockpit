package hook

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const userSettings = `{
    "model": "opus",
    "hooks": {
        "PreToolUse": [{"matcher": "Bash", "hooks": [{"type": "command", "command": "mine.sh"}]}],
        "SessionStart": [{"hooks": [{"type": "command", "command": "echo hello"}]}]
    },
    "env": {"FORCE_HYPERLINK": "1", "A": "<&>"}
}
`

var t0 = time.Date(2026, 12, 17, 20, 0, 0, 0, time.UTC)

func settings(t *testing.T, text string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "settings.docker.json")
	if err := os.WriteFile(p, []byte(text), 0o640); err != nil {
		t.Fatal(err)
	}
	return p
}

func read(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestInstallKeepsTheUsersSettingsAndIsIdempotent(t *testing.T) {
	p := settings(t, userSettings)
	changed, backup, err := Install(p, "http://host.docker.internal:47232", t0)
	if err != nil || !changed {
		t.Fatalf("%v %v", changed, err)
	}
	if read(t, backup) != userSettings || !strings.HasSuffix(backup, ".cc-cockpit-backup-20261217200000") {
		t.Errorf("backup %s", backup)
	}
	got := read(t, p)
	for _, want := range []string{`"model": "opus"`, `"command": "mine.sh"`, `"command": "echo hello"`, `"A": "<&>"`, `"timeout": 5`, "host.docker.internal:47232/session/context", Marker} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in\n%s", want, got)
		}
	}
	if i, j, k := strings.Index(got, `"model"`), strings.Index(got, `"hooks"`), strings.Index(got, `"env"`); !(i < j && j < k) {
		t.Errorf("key order lost:\n%s", got)
	}
	if strings.Index(got, "echo hello") > strings.Index(got, Marker) {
		t.Errorf("ours is not last:\n%s", got)
	}
	if fi, _ := os.Stat(p); fi.Mode().Perm() != 0o640 {
		t.Errorf("mode %v", fi.Mode())
	}
	// Again: nothing changes, no backup.
	if changed, backup, err := Install(p, "http://host.docker.internal:47232", t0.Add(time.Hour)); changed || backup != "" || err != nil {
		t.Fatalf("again: %v %q %v", changed, backup, err)
	}
	// Another port: the entry is replaced, not added.
	if changed, _, err := Install(p, "http://host.docker.internal:47233", t0.Add(2*time.Hour)); !changed || err != nil {
		t.Fatalf("port: %v %v", changed, err)
	}
	got = read(t, p)
	if strings.Count(got, Marker) != 1 || !strings.Contains(got, ":47233/") {
		t.Errorf("replaced:\n%s", got)
	}
	// Uninstall: only ours goes.
	if changed, err := Uninstall(p); !changed || err != nil {
		t.Fatalf("uninstall: %v %v", changed, err)
	}
	got = read(t, p)
	if strings.Contains(got, Marker) || !strings.Contains(got, "echo hello") || !strings.Contains(got, "mine.sh") {
		t.Errorf("uninstalled:\n%s", got)
	}
	if changed, err := Uninstall(p); changed || err != nil {
		t.Errorf("uninstall again: %v %v", changed, err)
	}
}

func TestInstallIntoAFileWithoutHooksAndUninstallCleansUp(t *testing.T) {
	p := settings(t, `{"model": "opus"}`)
	if _, _, err := Install(p, "http://host.docker.internal:47233", t0); err != nil {
		t.Fatal(err)
	}
	if changed, err := Uninstall(p); !changed || err != nil {
		t.Fatal(changed, err)
	}
	if got := read(t, p); got != "{\n  \"model\": \"opus\"\n}\n" {
		t.Errorf("%q", got)
	}
	// An empty file is an empty object.
	p = settings(t, "")
	if _, _, err := Install(p, "http://host.docker.internal:47233", t0); err != nil || !strings.Contains(read(t, p), Marker) {
		t.Fatal(err)
	}
}

func TestInstallRefusals(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "settings.docker.json")
	if _, _, err := Install(missing, "http://host.docker.internal:47233", t0); !errors.Is(err, ErrNoSettings) {
		t.Errorf("missing: %v", err)
	}
	if _, err := os.Stat(missing); err == nil {
		t.Error("created the settings file")
	}
	if changed, err := Uninstall(missing); changed || err != nil {
		t.Errorf("uninstall missing: %v %v", changed, err)
	}
	for _, text := range []string{"{", "[]", `{"hooks": []}`, `{"hooks": {"SessionStart": {}}}`, `{} {}`} {
		p := settings(t, text)
		if _, _, err := Install(p, "http://host.docker.internal:47233", t0); err == nil {
			t.Errorf("%s: no error", text)
		}
		if read(t, p) != text {
			t.Errorf("%s: file changed", text)
		}
	}
	for _, url := range []string{"http://host:47233/x", "http://host:47233'; rm -rf ~; '", "https://host:1", "http://host"} {
		if _, err := Command(url); err == nil {
			t.Errorf("%s accepted", url)
		}
	}
}

func TestTheCommandAsksTheServerAndNeverFails(t *testing.T) {
	if _, err := exec.LookPath("curl"); err != nil {
		t.Skip("no curl")
	}
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		got = r.URL.Path + " id=" + q.Get("id") + " cwd=" + q.Get("cwd") + " format=" + q.Get("format")
		_, _ = w.Write([]byte("# Context unit: Shop\n"))
	}))
	defer srv.Close()
	run := func(url, stdin string, env ...string) (string, error) {
		cmd, err := Command(url)
		if err != nil {
			t.Fatal(err)
		}
		c := exec.Command("sh", "-c", cmd)
		c.Stdin = strings.NewReader(stdin)
		c.Dir = t.TempDir()
		c.Env = append([]string{"PATH=" + os.Getenv("PATH"), "CLAUDE_PROJECT_DIR=/workspaces/shop"}, env...)
		out, err := c.Output()
		return string(out), err
	}
	out, err := run(srv.URL, `{"session_id": "abc-123", "cwd": "/workspaces/shop", "hook_event_name": "SessionStart", "source": "startup"}`)
	if err != nil || out != "# Context unit: Shop\n" {
		t.Fatalf("%q %v", out, err)
	}
	if got != "/session/context id=abc-123 cwd=/workspaces/shop format=text" {
		t.Errorf("asked %s", got)
	}
	// No ID in the input: the environment's.
	if out, err := run(srv.URL, `{}`, "CLAUDE_CODE_SESSION_ID=env-id"); err != nil || out == "" || !strings.Contains(got, "id=env-id") {
		t.Errorf("env: %q %v %s", out, err, got)
	}
	// No ID at all, or no server: nothing printed, exit 0.
	if out, err := run(srv.URL, `{}`); err != nil || out != "" {
		t.Errorf("no id: %q %v", out, err)
	}
	srv.Close()
	if out, err := run(srv.URL, `{"session_id": "abc"}`); err != nil || out != "" {
		t.Errorf("server down: %q %v", out, err)
	}
}

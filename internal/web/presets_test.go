package web

import (
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"cc-cockpit/internal/session"
)

const home = "/Users/me"

// macFake answers commands by prefix, in order, and records what ran.
type macFake struct {
	rules [][2]string // prefix, output
	errs  map[string]error
	ran   []string
}

func (f *macFake) Run(name string, args ...string) (string, error) {
	cmd := name + " " + strings.Join(args, " ")
	f.ran = append(f.ran, cmd)
	for p, err := range f.errs {
		if strings.HasPrefix(cmd, p) {
			return "", err
		}
	}
	for _, r := range f.rules {
		if strings.HasPrefix(cmd, r[0]) {
			return r[1], nil
		}
	}
	return "", errors.New("unexpected: " + cmd)
}

func (f *macFake) ranWith(prefix string) []string {
	var out []string
	for _, c := range f.ran {
		if strings.HasPrefix(c, prefix) {
			out = append(out, c)
		}
	}
	return out
}

// psOut is a process list with these launcher lines: web-shop with --yolo
// twice, billing-api (a preset) and infra with an extra folder.
const psOut = `  101 ttys001 claude-docker /Users/me/Projects/web-shop --yolo
  102 ttys002 claude-docker /Users/me/Projects/web-shop --yolo
  103 ttys003 claude-docker /Users/me/Projects/billing-api --gh
  104 ttys004 claude-docker /Users/me/Projects/infra --gh ~/Downloads
  105 ??      /usr/bin/zsh
`

const presetsText = `# my presets
billing  ~/Projects/billing-api  --gh   # work
env * GH_TOKEN=$(tool personal)
env billing GH_TOKEN=$(tool work)
env billing OTHER=1
`

const billingRaw = "billing  ~/Projects/billing-api  --gh   # work"

type confirmFake struct {
	answer bool
	err    error
	asked  []string
}

func (c *confirmFake) fn(line string) (bool, error) {
	c.asked = append(c.asked, line)
	return c.answer, c.err
}

// webEnv is newEnv with a fake Mac behind it.
func webEnv(t *testing.T, text string, ss ...session.Session) (*env, *macFake, *confirmFake) {
	t.Helper()
	t.Setenv("HOME", home)
	e := newEnv(t, text, ss...)
	f := &macFake{
		rules: [][2]string{
			{"ps -A -o pid=", psOut},
			{"lsof", "p1\nn/Users/me\n"},
			{"tmux new-window", "%7\n"},
			{"tmux send-keys", ""},
		},
		errs: map[string]error{},
	}
	c := &confirmFake{answer: true}
	e.srv.cfg.Runner, e.srv.cfg.Confirm, e.srv.cfg.Home = f, c.fn, home
	return e, f, c
}

func (e *env) body(t *testing.T, w *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil {
		t.Fatalf("%v: %s", err, w.Body)
	}
	return m
}

func (e *env) presets(t *testing.T) PresetsBody {
	t.Helper()
	w := e.do("GET", "/presets", "", "", "")
	if w.Code != 200 {
		t.Fatalf("GET /presets = %d %s", w.Code, w.Body)
	}
	var b PresetsBody
	if err := json.Unmarshal(w.Body.Bytes(), &b); err != nil {
		t.Fatal(err)
	}
	return b
}

func (e *env) file(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(e.presetsP)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestGetPresets(t *testing.T) {
	e, _, _ := webEnv(t, presetsText+"env nobody X=1\n")
	b := e.presets(t)
	if b.Terminal != "tmux" || !strings.HasSuffix(b.Path, "/presets") {
		t.Errorf("terminal/path: %q %q", b.Terminal, b.Path)
	}
	if len(b.Presets) != 1 {
		t.Fatalf("presets: %+v", b.Presets)
	}
	p := b.Presets[0]
	if p.Line != 2 || p.Raw != billingRaw || p.Name != "billing" || p.Label != "billing" ||
		p.Folder != "~/Projects/billing-api" || !reflect.DeepEqual(p.Options, []string{"--gh"}) {
		t.Errorf("preset: %+v", p)
	}
	// env * merged under the preset's own.
	if want := []string{"GH_TOKEN=$(tool work)", "OTHER=1"}; !reflect.DeepEqual(p.Env, want) {
		t.Errorf("env: %v", p.Env)
	}
	if len(b.Env) != 4 || b.Env[0].Target != "*" || b.Env[0].Name != "GH_TOKEN" || b.Env[0].Value != "$(tool personal)" || b.Env[0].Line != 3 {
		t.Errorf("env lines: %+v", b.Env)
	}
	if len(b.Errors) != 1 || !strings.Contains(b.Errors[0], "nobody") {
		t.Errorf("errors: %v", b.Errors)
	}
	// billing-api --gh is covered; web-shop --yolo runs twice.
	want := []SuggestionView{
		{Label: "web-shop --yolo", Folder: "~/Projects/web-shop", Options: []string{"--yolo"}, Sessions: 2},
		{Label: "infra --gh ~/Downloads", Folder: "~/Projects/infra", Options: []string{"--gh", "~/Downloads"}, Sessions: 1},
	}
	if !reflect.DeepEqual(b.Suggestions, want) {
		t.Errorf("suggestions: %+v", b.Suggestions)
	}
}

func TestGetPresetsEmptyAndNoMac(t *testing.T) {
	e, f, _ := webEnv(t, "")
	f.errs["ps"] = errors.New("no ps")
	b := e.presets(t)
	if len(b.Presets)+len(b.Suggestions) != 0 {
		t.Errorf("%+v", b)
	}
	raw := e.do("GET", "/presets", "", "", "").Body.String()
	for _, want := range []string{`"presets":[]`, `"suggestions":[]`, `"env":[]`, `"errors":[]`} {
		if !strings.Contains(raw, want) {
			t.Errorf("want %s: %s", want, raw)
		}
	}
}

func TestSuggestionCoveredAfterTildeExpansion(t *testing.T) {
	// The preset writes ~ and the launcher's folder is absolute.
	e, _, _ := webEnv(t, "infra  ~/Projects/infra  --gh  ~/Downloads\n")
	for _, s := range e.presets(t).Suggestions {
		if s.Folder == "~/Projects/infra" {
			t.Errorf("covered launch suggested: %+v", s)
		}
	}
}

func TestSavePreset(t *testing.T) {
	e, _, _ := webEnv(t, presetsText)
	w := e.post("/presets/save", `{"name":"web","folder":"~/Projects/web-shop","options":["--yolo"]}`)
	m := e.body(t, w)
	if w.Code != 200 || m["ok"] != true || !strings.Contains(e.file(t), "web  ~/Projects/web-shop  --yolo\n") {
		t.Fatalf("add: %d %s\n%s", w.Code, w.Body, e.file(t))
	}
	if n := len(m["presets"].(map[string]any)["presets"].([]any)); n != 2 {
		t.Errorf("fresh body has %d presets", n)
	}
	// Edit with the raw line; a rename moves the env lines too.
	w = e.post("/presets/save", `{"line":2,"raw":"`+billingRaw+`","name":"invoices","folder":"~/Projects/billing-api","options":["--gh"]}`)
	if w.Code != 200 {
		t.Fatalf("edit: %d %s", w.Code, w.Body)
	}
	got := e.file(t)
	if !strings.Contains(got, "invoices  ~/Projects/billing-api  --gh   # work\n") || !strings.Contains(got, "env invoices GH_TOKEN=$(tool work)") || strings.Contains(got, "env billing") {
		t.Errorf("rename:\n%s", got)
	}
}

func TestSavePresetRefusals(t *testing.T) {
	e, _, _ := webEnv(t, presetsText)
	for name, body := range map[string]string{
		"bad name":          `{"name":"/x","folder":"/f"}`,
		"folder with space": `{"name":"a","folder":"/my f"}`,
		"empty option":      `{"name":"a","folder":"/f","options":[""]}`,
		"line without raw":  `{"line":2,"name":"a","folder":"/f"}`,
		"raw without line":  `{"raw":"x","name":"a","folder":"/f"}`,
		"negative line":     `{"line":-1,"raw":"x","name":"a","folder":"/f"}`,
		"options a string":  `{"name":"a","folder":"/f","options":"--gh"}`,
	} {
		w := e.post("/presets/save", body)
		if w.Code != 400 {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
	if e.file(t) != presetsText {
		t.Error("file changed")
	}
	// Stale guard: 409 with the fresh body.
	w := e.post("/presets/save", `{"line":2,"raw":"billing  /old","name":"a","folder":"/f"}`)
	m := e.body(t, w)
	if w.Code != 409 || m["ok"] != false || !strings.Contains(m["reason"].(string), "changed") || m["presets"] == nil || e.file(t) != presetsText {
		t.Errorf("stale: %d %s", w.Code, w.Body)
	}
}

func TestDeletePreset(t *testing.T) {
	e, _, _ := webEnv(t, presetsText)
	if w := e.post("/presets/delete", `{"line":3,"raw":"`+billingRaw+`"}`); w.Code != 409 {
		t.Errorf("stale: %d", w.Code)
	}
	if w := e.post("/presets/delete", `{"line":2}`); w.Code != 400 {
		t.Errorf("no raw: %d", w.Code)
	}
	w := e.post("/presets/delete", `{"line":2,"raw":"`+billingRaw+`"}`)
	if w.Code != 200 || e.body(t, w)["ok"] != true {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if got := e.file(t); got != "# my presets\nenv * GH_TOKEN=$(tool personal)\n" {
		t.Errorf("its env lines go with it:\n%s", got)
	}
}

func TestSaveEnvConfirmsNewAndChangedLines(t *testing.T) {
	e, _, c := webEnv(t, presetsText)
	// New line: asked, with the exact line.
	w := e.post("/env/save", `{"target":"*","assignment":"A=$(tool x)"}`)
	if w.Code != 200 || e.body(t, w)["ok"] != true || !reflect.DeepEqual(c.asked, []string{EnvQuestion + "env * A=$(tool x)"}) {
		t.Fatalf("add: %d %s %v", w.Code, w.Body, c.asked)
	}
	if !strings.Contains(e.file(t), "env * A=$(tool x)\n") {
		t.Errorf("not written:\n%s", e.file(t))
	}
	// Unchanged line: no dialog.
	c.asked = nil
	w = e.post("/env/save", `{"line":3,"raw":"env * GH_TOKEN=$(tool personal)","target":"*","assignment":"GH_TOKEN=$(tool personal)"}`)
	if w.Code != 200 || len(c.asked) != 0 {
		t.Errorf("unchanged: %d %v", w.Code, c.asked)
	}
	// Changed value: asked.
	w = e.post("/env/save", `{"line":3,"raw":"env * GH_TOKEN=$(tool personal)","target":"*","assignment":"GH_TOKEN=$(tool other)"}`)
	if w.Code != 200 || !reflect.DeepEqual(c.asked, []string{EnvQuestion + "env * GH_TOKEN=$(tool other)"}) || !strings.Contains(e.file(t), "env * GH_TOKEN=$(tool other)\n") {
		t.Errorf("changed: %d %v\n%s", w.Code, c.asked, e.file(t))
	}
	// Changed target only: asked too.
	c.asked = nil
	w = e.post("/env/save", `{"line":5,"raw":"env billing OTHER=1","target":"*","assignment":"OTHER=1"}`)
	if w.Code != 200 || len(c.asked) != 1 {
		t.Errorf("target change: %d %v", w.Code, c.asked)
	}
}

func TestSaveEnvNotConfirmed(t *testing.T) {
	for name, c := range map[string]*confirmFake{
		"cancelled": {answer: false},
		"failed":    {err: errors.New("osascript: no")},
	} {
		e, _, _ := webEnv(t, presetsText)
		e.srv.cfg.Confirm = c.fn
		w := e.post("/env/save", `{"target":"*","assignment":"A=1"}`)
		m := e.body(t, w)
		if w.Code != 200 || m["ok"] != false || !strings.Contains(m["reason"].(string), "Mac") || e.file(t) != presetsText {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
	e, _, _ := webEnv(t, presetsText)
	e.srv.cfg.Confirm = nil
	w := e.post("/env/save", `{"target":"*","assignment":"A=1"}`)
	if e.body(t, w)["ok"] != false || e.file(t) != presetsText {
		t.Errorf("no confirm: %s", w.Body)
	}
}

func TestSaveEnvRefusals(t *testing.T) {
	e, _, c := webEnv(t, presetsText)
	for name, body := range map[string]string{
		"no equals":      `{"target":"*","assignment":"A"}`,
		"bad name":       `{"target":"*","assignment":"1A=x"}`,
		"comment":        `{"target":"*","assignment":"A=x #y"}`,
		"newline":        `{"target":"*","assignment":"A=x\ny"}`,
		"no target":      `{"target":"","assignment":"A=1"}`,
		"unknown preset": `{"target":"nobody","assignment":"A=1"}`,
		"line only":      `{"line":3,"target":"*","assignment":"A=1"}`,
	} {
		if w := e.post("/env/save", body); w.Code != 400 {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
	// Stale: 409 and the Mac is not asked.
	w := e.post("/env/save", `{"line":3,"raw":"env * OLD=1","target":"*","assignment":"A=1"}`)
	if w.Code != 409 || len(c.asked) != 0 || e.body(t, w)["presets"] == nil {
		t.Errorf("stale: %d %v %s", w.Code, c.asked, w.Body)
	}
	if e.file(t) != presetsText {
		t.Error("file changed")
	}
	// A long value passes the body limit of env lines, not of the others.
	long := strings.Repeat("a", 8<<10)
	if w := e.post("/env/save", `{"target":"*","assignment":"A=`+long+`"}`); w.Code != 200 {
		t.Errorf("long env: %d", w.Code)
	}
	if w := e.post("/presets/save", `{"name":"a","folder":"/f","options":["`+long+`"]}`); w.Code != 413 {
		t.Errorf("long preset body: %d", w.Code)
	}
}

func TestDeleteEnv(t *testing.T) {
	e, _, c := webEnv(t, presetsText)
	if w := e.post("/env/delete", `{"line":3,"raw":"env * nope"}`); w.Code != 409 {
		t.Errorf("stale: %d", w.Code)
	}
	if w := e.post("/env/delete", `{"line":3}`); w.Code != 400 {
		t.Errorf("no raw: %d", w.Code)
	}
	w := e.post("/env/delete", `{"line":3,"raw":"env * GH_TOKEN=$(tool personal)"}`)
	if w.Code != 200 || strings.Contains(e.file(t), "tool personal") || len(c.asked) != 0 {
		t.Errorf("%d %s asked=%v", w.Code, w.Body, c.asked)
	}
}

func TestNewSessionFromPresetInTmux(t *testing.T) {
	e, f, _ := webEnv(t, presetsText)
	w := e.post("/sessions/new", `{"preset":{"line":2,"raw":"`+billingRaw+`"}}`)
	m := e.body(t, w)
	if w.Code != 200 || m["ok"] != true || m["where"] != "tmux window billing" {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if got := f.ranWith("tmux new-window"); len(got) != 1 || got[0] != "tmux new-window -P -F #{pane_id} -n billing -c /Users/me/Projects/billing-api" {
		t.Errorf("new-window: %v", got)
	}
	got := f.ranWith("tmux send-keys")
	want := "tmux send-keys -t %7 GH_TOKEN=$(tool work) OTHER=1 claude-docker /Users/me/Projects/billing-api --gh Enter"
	if len(got) != 1 || got[0] != want {
		t.Errorf("send-keys: %v", got)
	}
	// A name names the window.
	f.ran = nil
	e.post("/sessions/new", `{"preset":{"line":2,"raw":"`+billingRaw+`"},"name":"invoices"}`)
	if got := f.ranWith("tmux new-window"); len(got) != 1 || !strings.Contains(got[0], "-n invoices ") {
		t.Errorf("named: %v", got)
	}
}

func TestNewSessionFromSuggestion(t *testing.T) {
	e, f, _ := webEnv(t, presetsText)
	w := e.post("/sessions/new", `{"suggestion":{"folder":"~/Projects/infra","options":["--gh","~/Downloads"]}}`)
	m := e.body(t, w)
	if w.Code != 200 || m["ok"] != true || m["where"] != "tmux window infra --gh ~/Downloads" {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	// env * applies; options are absolute on the command line.
	want := "tmux send-keys -t %7 GH_TOKEN=$(tool personal) claude-docker /Users/me/Projects/infra --gh /Users/me/Downloads Enter"
	if got := f.ranWith("tmux send-keys"); len(got) != 1 || got[0] != want {
		t.Errorf("send-keys: %v", got)
	}
}

func TestNewSessionRefusals(t *testing.T) {
	e, f, c := webEnv(t, presetsText)
	for name, body := range map[string]string{
		"neither":       `{}`,
		"both":          `{"preset":{"line":2,"raw":"x"},"suggestion":{"folder":"/x"}}`,
		"empty folder":  `{"suggestion":{"folder":"","options":[]}}`,
		"empty option":  `{"suggestion":{"folder":"~/Projects/web-shop","options":[""]}}`,
		"preset no raw": `{"preset":{"line":2}}`,
	} {
		if w := e.post("/sessions/new", body); w.Code != 400 {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
	// A launch that is no preset or running session's is checked like a folder
	// of a resume: these never reach the Mac.
	for name, c := range map[string]struct{ body, want string }{
		"outside home":      {`{"suggestion":{"folder":"/etc","options":[]}}`, "must be inside"},
		"missing folder":    {`{"suggestion":{"folder":"~/Projects/web-shop","options":["--yolo","--gh"]}}`, "does not exist"},
		"command in folder": {`{"suggestion":{"folder":"/x; reboot","options":[]}}`, "does not exist"},
	} {
		w := e.post("/sessions/new", c.body)
		if m := e.body(t, w); m["ok"] != false || !strings.Contains(m["reason"].(string), c.want) {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
	if len(c.asked) != 0 {
		t.Errorf("asked %v", c.asked)
	}
	// A preset that is not what the page saw: 409 and fresh presets.
	w := e.post("/sessions/new", `{"preset":{"line":2,"raw":"billing  /elsewhere"}}`)
	if w.Code != 409 || e.body(t, w)["presets"] == nil {
		t.Errorf("stale: %d %s", w.Code, w.Body)
	}
	if got := f.ranWith("tmux new-window"); len(got) != 0 {
		t.Errorf("nothing may start: %v", got)
	}
	// A tmux failure is the answer, not a crash.
	f.errs["tmux new-window"] = errors.New("no server")
	w = e.post("/sessions/new", `{"preset":{"line":2,"raw":"`+billingRaw+`"}}`)
	if m := e.body(t, w); w.Code != 200 || m["ok"] != false || !strings.Contains(m["reason"].(string), "no server") {
		t.Errorf("tmux failure: %d %s", w.Code, w.Body)
	}
}

func TestNewSessionInGhostty(t *testing.T) {
	e, f, _ := webEnv(t, presetsText)
	e.srv.cfg.Terminal = "ghostty"
	f.rules = append(f.rules, [2]string{"osascript", "/dev/ttys009\n"})
	w := e.post("/sessions/new", `{"preset":{"line":2,"raw":"`+billingRaw+`"}}`)
	m := e.body(t, w)
	if w.Code != 200 || m["ok"] != true || m["where"] != "a new Ghostty tab" {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if len(f.ranWith("tmux")) != 0 {
		t.Errorf("tmux used: %v", f.ran)
	}
	got := f.ranWith("osascript")
	if len(got) != 1 || !strings.HasSuffix(got[0], " /Users/me/Projects/billing-api GH_TOKEN=$(tool work) OTHER=1 claude-docker /Users/me/Projects/billing-api --gh") {
		t.Errorf("osascript: %v", got)
	}
	if e.presets(t).Terminal != "ghostty" {
		t.Error("terminal not reported")
	}
}

// pendingEnv has a feed with an old session and fake lookups of where a
// container runs; lookups counts them.
func pendingEnv(t *testing.T) (*env, *macFake, *time.Time, *int) {
	e, f, _ := webEnv(t, presetsText, sess("old", "/workspaces/x", session.Idle, time.Hour))
	clock := t0
	e.srv.cfg.Now = func() time.Time { return clock }
	lookups := 0
	e.srv.cfg.PaneOf = func(container string) (string, error) {
		lookups++
		switch container {
		case "c-new":
			return "%7", nil
		case "c-other":
			return "%8", nil
		}
		return "", errors.New("unknown " + container)
	}
	e.srv.cfg.TTYOf = func(container string) (string, error) {
		lookups++
		switch container {
		case "c-new":
			return "/dev/ttys009", nil
		case "c-other":
			return "/dev/ttys010", nil
		}
		return "", errors.New("unknown " + container)
	}
	return e, f, &clock, &lookups
}

func TestPendingNameByPane(t *testing.T) {
	e, _, _, lookups := pendingEnv(t)
	e.post("/sessions/new", `{"preset":{"line":2,"raw":"`+billingRaw+`"},"name":"invoices"}`)
	// The old session is never looked up; the one in another pane is, and passed.
	e.snap.Sessions = append(e.snap.Sessions, sess("other", "/workspaces/y", session.Idle, 0))
	e.state(t)
	if e.names.Get("other") != "" || e.names.Get("old") != "" {
		t.Fatal("named the wrong session")
	}
	if *lookups != 1 {
		t.Errorf("lookups %d", *lookups)
	}
	e.snap.Sessions = append(e.snap.Sessions, sess("new", "/workspaces/billing-api", session.Idle, 0))
	st := e.state(t)
	if e.names.Get("new") != "invoices" {
		t.Fatalf("name %q", e.names.Get("new"))
	}
	named := false
	for _, g := range st.Groups {
		for _, s := range g.Sessions {
			named = named || s.Name == "invoices"
		}
	}
	if !named {
		t.Error("the state of the same request does not show the name")
	}
	// Done: no pending left, so nothing is looked up any more.
	*lookups = 0
	e.state(t)
	if *lookups != 0 {
		t.Errorf("lookups after done: %d", *lookups)
	}
}

func TestPendingNameByTTY(t *testing.T) {
	e, f, _, _ := pendingEnv(t)
	e.srv.cfg.Terminal = "ghostty"
	f.rules = append(f.rules, [2]string{"osascript", "/dev/ttys009\n"})
	e.post("/sessions/new", `{"preset":{"line":2,"raw":"`+billingRaw+`"},"name":"invoices"}`)
	e.snap.Sessions = append(e.snap.Sessions, sess("other", "/workspaces/y", session.Idle, 0), sess("new", "/workspaces/billing-api", session.Idle, 0))
	e.state(t)
	if e.names.Get("new") != "invoices" || e.names.Get("other") != "" {
		t.Errorf("names: new=%q other=%q", e.names.Get("new"), e.names.Get("other"))
	}
}

func TestPendingNameNeverOverwritesAName(t *testing.T) {
	e, _, _, lookups := pendingEnv(t)
	e.post("/sessions/new", `{"preset":{"line":2,"raw":"`+billingRaw+`"},"name":"invoices"}`)
	e.snap.Sessions = append(e.snap.Sessions, sess("new", "/workspaces/billing-api", session.Idle, 0))
	if err := e.names.Set("new", "mine"); err != nil {
		t.Fatal(err)
	}
	e.state(t)
	if e.names.Get("new") != "mine" || *lookups != 0 {
		t.Errorf("name %q, lookups %d", e.names.Get("new"), *lookups)
	}
}

func TestPendingNameExpires(t *testing.T) {
	e, _, clock, lookups := pendingEnv(t)
	e.post("/sessions/new", `{"preset":{"line":2,"raw":"`+billingRaw+`"},"name":"invoices"}`)
	*clock = clock.Add(PendingFor - time.Second)
	e.snap.Sessions = append(e.snap.Sessions, sess("slow", "/workspaces/billing-api", session.Idle, 0))
	e.snap.Sessions[1].ContainerID = "c-new"
	e.state(t)
	if e.names.Get("slow") != "invoices" {
		t.Fatalf("within the time: %q", e.names.Get("slow"))
	}
	// A second start, then too late.
	e.post("/sessions/new", `{"preset":{"line":2,"raw":"`+billingRaw+`"},"name":"again"}`)
	*clock = clock.Add(PendingFor + time.Second)
	*lookups = 0
	e.snap.Sessions = append(e.snap.Sessions, sess("late", "/workspaces/billing-api", session.Idle, 0))
	e.snap.Sessions[2].ContainerID = "c-new"
	e.state(t)
	if e.names.Get("late") != "" || *lookups != 0 {
		t.Errorf("expired name used: %q, lookups %d", e.names.Get("late"), *lookups)
	}
}

func TestNameWithoutATerminalIsSaidSo(t *testing.T) {
	e, f, _, _ := pendingEnv(t)
	e.srv.cfg.Terminal = "ghostty"
	f.rules = append(f.rules, [2]string{"osascript", "ok\n"}) // Ghostty gave no tty
	w := e.post("/sessions/new", `{"preset":{"line":2,"raw":"`+billingRaw+`"},"name":"invoices"}`)
	if m := e.body(t, w); m["ok"] != true || !strings.Contains(m["where"].(string), "cannot be given") {
		t.Errorf("%s", w.Body)
	}
}

func TestLookupsDefaultToJump(t *testing.T) {
	// Without the PaneOf/TTYOf hooks, the jump package answers over Runner.
	e, f, _ := webEnv(t, presetsText)
	if _, err := e.srv.paneOf("abc"); err == nil {
		t.Error("expected an error from the fake")
	}
	if _, err := e.srv.ttyOf("abc"); err == nil {
		t.Error("expected an error from the fake")
	}
	if len(f.ranWith("docker inspect")) != 2 {
		t.Errorf("ran %v", f.ran)
	}
}

func TestNewRoutesNeedOrigin(t *testing.T) {
	e, _, _ := webEnv(t, presetsText)
	for _, p := range []string{"/presets/save", "/presets/delete", "/env/save", "/env/delete", "/sessions/new"} {
		if w := e.do("POST", p, "", "application/json", `{}`); w.Code != 403 {
			t.Errorf("%s without Origin: %d", p, w.Code)
		}
		if w := e.do("POST", p, "http://evil.example", "application/json", `{}`); w.Code != 403 {
			t.Errorf("%s with foreign Origin: %d", p, w.Code)
		}
		if w := e.post(p, `{}`); w.Code == 403 {
			t.Errorf("%s refused our own origin", p)
		}
		if w := e.do("POST", p, "http://127.0.0.1:47232", "text/plain", `{}`); w.Code != 415 {
			t.Errorf("%s as text/plain: %d", p, w.Code)
		}
		if w := e.do("GET", p, "", "", ""); w.Code != 405 {
			t.Errorf("GET %s: %d", p, w.Code)
		}
	}
}

// Saving a preset asks on the Mac only in two narrow cases: a preset with env
// lines of its own that is renamed, moved or added, and a new folder among
// the options. Everything else saves at once.
func TestSavePresetAsksOnlyWhenNeeded(t *testing.T) {
	cases := []struct {
		name, body string
		ask        bool
		mentions   string
	}{
		{"flag only", `{"line":2,"raw":"` + billingRaw + `","name":"billing","folder":"~/Projects/billing-api","options":["--gh","--yolo"]}`, false, ""},
		{"new preset without env", `{"name":"shop","folder":"~/Projects/web-shop","options":["--gh"]}`, false, ""},
		{"rename of a preset with env", `{"line":2,"raw":"` + billingRaw + `","name":"billing2","folder":"~/Projects/billing-api","options":["--gh"]}`, true, "GH_TOKEN, OTHER"},
		{"move of a preset with env", `{"line":2,"raw":"` + billingRaw + `","name":"billing","folder":"~/Projects/other","options":["--gh"]}`, true, "~/Projects/other"},
		{"new preset taking a name with env", `{"name":"billing","folder":"~/Projects/other","options":[]}`, true, "GH_TOKEN"},
		{"an extra folder", `{"name":"shop","folder":"~/Projects/web-shop","options":["~/.ssh"]}`, true, "~/.ssh"},
	}
	for _, tc := range cases {
		e, _, c := webEnv(t, presetsText)
		w := e.post("/presets/save", tc.body)
		if w.Code != 200 || e.body(t, w)["ok"] != true {
			t.Errorf("%s: %d %s", tc.name, w.Code, w.Body)
			continue
		}
		if (len(c.asked) == 1) != tc.ask {
			t.Errorf("%s: asked %v, want ask=%v", tc.name, c.asked, tc.ask)
			continue
		}
		if tc.ask && !strings.Contains(c.asked[0], tc.mentions) {
			t.Errorf("%s: dialog %q does not mention %q", tc.name, c.asked[0], tc.mentions)
		}
	}
}

// Cancel on the Mac writes nothing.
func TestSavePresetCancelled(t *testing.T) {
	e, _, c := webEnv(t, presetsText)
	c.answer = false
	w := e.post("/presets/save", `{"name":"shop","folder":"~/Projects/web-shop","options":["~"]}`)
	if m := e.body(t, w); m["ok"] != false || e.file(t) != presetsText {
		t.Errorf("%d %s\n%s", w.Code, w.Body, e.file(t))
	}
}

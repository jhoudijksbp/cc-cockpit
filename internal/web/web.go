// Package web serves cc-cockpit's web page: the live sessions grouped by
// preset, with the same priorities and names as the inbox. It runs on the host
// (`cockpit web`), reads the feed like the inbox does and jumps tmux like
// `cockpit jump`.
//
// The server only answers to loopback. A browser page on another local origin
// (a docs site on 127.0.0.1:8000, say) may call it when the user lists that
// origin with --origin; every other origin and every foreign Host is refused,
// so a web page elsewhere cannot drive it (CORS alone does not stop a
// "simple" POST, and DNS rebinding changes the Host, not the address).
package web

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"cc-cockpit/internal/cost"
	"cc-cockpit/internal/history"
	"cc-cockpit/internal/jump"
	"cc-cockpit/internal/names"
	"cc-cockpit/internal/presets"
	"cc-cockpit/internal/priority"
	"cc-cockpit/internal/session"
	"cc-cockpit/internal/units"
)

//go:embed static
var staticFS embed.FS

// DefaultListen is where `cockpit web` listens unless told otherwise.
const DefaultListen = "127.0.0.1:47232"

// MaxBody is the largest POST body accepted; the requests are tiny.
const MaxBody = 4 << 10

// MaxEnvBody is the limit for saving an env line: a value can be long shell
// code.
const MaxEnvBody = 16 << 10

var originRE = regexp.MustCompile(`^https?://[a-z0-9.-]+(:\d+)?$`)

// ValidateOrigin accepts scheme, host and optional port, nothing else: it is
// compared byte for byte with the Origin header the browser sends.
func ValidateOrigin(o string) error {
	if !originRE.MatchString(o) {
		return fmt.Errorf("origin %q: want http(s)://host[:port], lowercase, no path", o)
	}
	return nil
}

// ValidateListen refuses an address that is not loopback: the page can switch
// tmux windows, so it must not be reachable from the network.
func ValidateListen(addr string) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("listen %q: %w", addr, err)
	}
	if host == "localhost" {
		return nil
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		return nil
	}
	return fmt.Errorf("listen %q: only loopback addresses (127.0.0.1, [::1], localhost) are allowed", addr)
}

// Config holds what the server needs. Everything that touches the outside
// world is a field, so tests run without a feed or tmux.
type Config struct {
	// Port is the port the server listens on, for the Host and Origin checks.
	Port int
	// Origins are the extra origins allowed to call the API (--origin).
	Origins []string

	Fetch       func() (session.Snapshot, error)
	Prio        *priority.Store
	Names       *names.Store
	PresetsPath string
	// UnitsDir is the folder of context unit files; "" shows no units view.
	UnitsDir string
	// UnitState is the file that holds the sessions, task links and launch of
	// the units; needed with UnitsDir.
	UnitState string
	// UnitTemplate is the file a new unit is made from; "" uses the built-in body.
	UnitTemplate string
	// DocTemplate is the file a new task document is made from; "" uses task.md
	// beside UnitTemplate, else the built-in body.
	DocTemplate string
	// Rekey is told when an auto group became a unit file (key -> slug), so
	// the session history can follow; nil is fine.
	Rekey func(rekeys []units.Rekey)
	// History remembers the sessions seen live, to resume ended ones; nil: no
	// "recent" lists and no resume. Run Server.Observe on a ticker to keep it
	// while no page is open.
	History *history.Store
	// SyncCommand is the shell command "Sync now" runs; "" shows no sync.
	// SyncTimeout (default DefaultSyncTimeout) bounds it; SyncRun replaces
	// the shell, for tests.
	SyncCommand string
	SyncTimeout time.Duration
	SyncRun     func(ctx context.Context, command string) (string, error)
	// PromptDir holds the files a first prompt is handed over in; the
	// default is a folder in the temp directory.
	PromptDir string
	// LaunchOf finds how a live session's launcher was started, for the
	// history; nil looks it up by the session's terminal on Runner.
	LaunchOf func(session.Session) *history.Launch
	// Prices estimate the cost; nil shows no cost.
	Prices cost.Table
	// Jump switches tmux to the session's pane (by container ID).
	Jump func(containerID string) error
	// Rename names the session's tmux window.
	Rename func(containerID, name string) error
	Now    func() time.Time

	// Starting sessions (presets.go). Runner runs tmux, ps and osascript on
	// the Mac; Confirm asks a question in a native dialog (true for OK).
	Runner  jump.Runner
	Confirm func(text string) (bool, error)
	// Terminal is where a new session opens: "tmux" (default) or "ghostty".
	Terminal string
	// Home expands and shortens "~"; Launcher is the claude-docker command
	// name looked for in the process list (default launches.Launcher).
	Home     string
	Launcher string
	// ExtraRoots are folders besides Home a session may start in (e.g. /tmp).
	ExtraRoots []string
	// PaneOf and TTYOf find the tmux pane or Ghostty tty that runs a
	// container, to name a new session; they default to the jump package on
	// Runner.
	PaneOf func(containerID string) (string, error)
	TTYOf  func(containerID string) (string, error)
}

// Server is the HTTP handler of `cockpit web`.
type Server struct {
	cfg     Config
	hosts   map[string]bool
	origins map[string]bool
	mux     *http.ServeMux

	mu      sync.Mutex
	pending []pendingName
	looked  map[string]string // "pane:<id>" or "tty:<id>" -> where it runs

	ext unitExt // units, history and sync (sessions_units.go, sync.go)

	asking atomic.Bool // a typed launch waits for OK on the Mac (presets.go)
}

// New builds the handler.
func New(cfg Config) *Server {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	p := strconv.Itoa(cfg.Port)
	s := &Server{cfg: cfg, hosts: map[string]bool{}, origins: map[string]bool{}, mux: http.NewServeMux()}
	for _, h := range []string{"127.0.0.1", "localhost"} {
		s.hosts[h+":"+p] = true
		s.origins["http://"+h+":"+p] = true
	}
	s.hosts["[::1]:"+p] = true
	s.origins["http://[::1]:"+p] = true
	for _, o := range cfg.Origins {
		s.origins[o] = true
	}
	s.mux.HandleFunc("/", s.static)
	s.mux.HandleFunc("/state", s.api(http.MethodGet, s.state))
	s.mux.HandleFunc("/priority", s.api(http.MethodPost, s.setPriority))
	s.mux.HandleFunc("/name", s.api(http.MethodPost, s.setName))
	s.mux.HandleFunc("/go", s.api(http.MethodPost, s.goTo))
	s.mux.HandleFunc("/presets", s.api(http.MethodGet, s.getPresets))
	s.mux.HandleFunc("/presets/save", s.api(http.MethodPost, s.savePreset))
	s.mux.HandleFunc("/presets/delete", s.api(http.MethodPost, s.deletePreset))
	s.mux.HandleFunc("/env/save", s.api(http.MethodPost, s.saveEnv))
	s.mux.HandleFunc("/env/delete", s.api(http.MethodPost, s.deleteEnv))
	s.mux.HandleFunc("/sessions/new", s.api(http.MethodPost, s.newSession))
	s.registerUnitWrites()
	s.registerSessionsUnits()
	s.registerUnitContext()
	s.registerSessionContext()
	return s
}

// ServeHTTP checks the Host header of every request, then routes it.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !s.hosts[strings.ToLower(r.Host)] && !s.sessionHost(r) {
		http.Error(w, "forbidden host", http.StatusForbidden)
		return
	}
	s.mux.ServeHTTP(w, r)
}

var staticFiles = map[string]struct{ file, typ string }{
	"/":            {"static/index.html", "text/html; charset=utf-8"},
	"/index.html":  {"static/index.html", "text/html; charset=utf-8"},
	"/cockpit.js":  {"static/cockpit.js", "text/javascript; charset=utf-8"},
	"/cockpit.css": {"static/cockpit.css", "text/css; charset=utf-8"},
	// Barlow Condensed (SIL OFL 1.1, static/fonts/OFL.txt), the face of the strip titles.
	"/fonts/barlow-condensed-500.woff2": {"static/fonts/barlow-condensed-500.woff2", "font/woff2"},
	"/fonts/barlow-condensed-700.woff2": {"static/fonts/barlow-condensed-700.woff2", "font/woff2"},
}

func (s *Server) static(w http.ResponseWriter, r *http.Request) {
	f, ok := staticFiles[r.URL.Path]
	if !ok {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	b, err := staticFS.ReadFile(f.file)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	// A site that embeds the page loads the fonts cross-origin, and browsers only use a font
	// across origins with CORS: allow the sites the API allows, no others.
	if origin := r.Header.Get("Origin"); origin != "" && s.origins[origin] && strings.HasPrefix(r.URL.Path, "/fonts/") {
		w.Header().Add("Vary", "Origin")
		w.Header().Set("Access-Control-Allow-Origin", origin)
	}
	w.Header().Set("Content-Type", f.typ)
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Method == http.MethodGet {
		_, _ = w.Write(b)
	}
}

// api wraps an API route: Origin rules, CORS headers, the preflight, the
// method, and no-store JSON.
func (s *Server) api(method string, h func(http.ResponseWriter, *http.Request)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		switch {
		case origin != "" && !s.origins[origin]:
			http.Error(w, "forbidden origin", http.StatusForbidden)
			return
		case origin == "" && r.Method != http.MethodGet:
			// A POST (and a preflight) from a browser always carries Origin.
			http.Error(w, "origin required", http.StatusForbidden)
			return
		}
		if origin != "" {
			w.Header().Add("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Origin", origin)
		}
		if r.Method == http.MethodOptions {
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
			w.Header().Set("Access-Control-Max-Age", "600")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.Method != method {
			w.Header().Set("Allow", method+", OPTIONS")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		h(w, r)
	}
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, code int, reason string) {
	writeJSON(w, code, map[string]any{"ok": false, "reason": reason})
}

// decode reads a JSON POST body; it answers the error itself and returns false.
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	return decodeMax(w, r, v, MaxBody)
}

func decodeMax(w http.ResponseWriter, r *http.Request, v any, limit int64) bool {
	mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mt != "application/json" {
		fail(w, http.StatusUnsupportedMediaType, "Content-Type must be application/json")
		return false
	}
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			fail(w, http.StatusRequestEntityTooLarge, "body too large")
		} else {
			fail(w, http.StatusBadRequest, "cannot read the body")
		}
		return false
	}
	if err := json.Unmarshal(b, v); err != nil {
		fail(w, http.StatusBadRequest, "malformed JSON: "+err.Error())
		return false
	}
	return true
}

func (s *Server) state(w http.ResponseWriter, r *http.Request) {
	snap, err := s.cfg.Fetch()
	if err == nil {
		s.resolvePending(snap)
	}
	writeJSON(w, http.StatusOK, s.build(snap, err))
}

// find fetches the feed and looks the session up; it answers the error itself.
func (s *Server) find(w http.ResponseWriter, id string) (session.Snapshot, session.Session, bool) {
	if id == "" {
		fail(w, http.StatusBadRequest, "id is required")
		return session.Snapshot{}, session.Session{}, false
	}
	snap, err := s.cfg.Fetch()
	if err != nil {
		fail(w, http.StatusServiceUnavailable, err.Error()) // the client says what failed
		return snap, session.Session{}, false
	}
	for _, x := range snap.Sessions {
		if x.ID == id {
			return snap, x, true
		}
	}
	fail(w, http.StatusNotFound, "no live session "+id)
	return snap, session.Session{}, false
}

func (s *Server) setPriority(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID       string `json:"id"`
		Priority *int   `json:"priority"`
	}
	if !decode(w, r, &req) {
		return
	}
	if req.Priority == nil || *req.Priority < priority.Highest || *req.Priority > priority.Lowest {
		fail(w, http.StatusBadRequest, fmt.Sprintf("priority must be %d to %d", priority.Highest, priority.Lowest))
		return
	}
	snap, _, ok := s.find(w, req.ID)
	if !ok {
		return
	}
	if err := s.cfg.Prio.Set(req.ID, *req.Priority); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "state": s.build(snap, nil)})
}

func (s *Server) setName(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	if !decode(w, r, &req) {
		return
	}
	snap, sess, ok := s.find(w, req.ID)
	if !ok {
		return
	}
	if err := s.cfg.Names.Set(req.ID, req.Name); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	// Like the inbox: the tmux window gets the name the inbox row shows: the
	// user's, or when cleared Claude's own (if not automatic) or the default
	// name. The name is stored either way, so a failure here is not the
	// user's problem.
	if s.cfg.Rename != nil {
		ps, _, _ := presets.Load(s.cfg.PresetsPath) // none: the repo's name
		row := []session.Session{sess}
		names.Apply(row, s.cfg.Names.Get, ps)
		if row[0].Name != "" {
			_ = s.cfg.Rename(sess.ContainerID, row[0].Name)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "state": s.build(snap, nil)})
}

func (s *Server) goTo(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID string `json:"id"`
	}
	if !decode(w, r, &req) {
		return
	}
	_, sess, ok := s.find(w, req.ID)
	if !ok {
		return
	}
	if err := s.cfg.Jump(sess.ContainerID); err != nil {
		// 200: the page shows the reason on the row.
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "reason": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

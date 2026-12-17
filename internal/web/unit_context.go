package web

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"cc-cockpit/internal/units"
)

// registerUnitContext adds the routes of a unit's context on the page.
func (s *Server) registerUnitContext() {
	s.mux.HandleFunc("/units/links/open", s.api(http.MethodPost, s.openPathLink))
}

// openPathLink is {key, url}: open a `path` link of that unit in Finder. Only
// a path the unit lists, that exists inside the home folder (symlinks
// followed), is opened. A plain folder opens as a Finder window; anything else
// (a file, an app or another bundle) is only shown in its folder, so a click
// never runs anything.
func (s *Server) openPathLink(w http.ResponseWriter, r *http.Request) {
	if s.cfg.UnitsDir == "" {
		http.NotFound(w, r)
		return
	}
	var body struct {
		Key string `json:"key"`
		URL string `json:"url"`
	}
	if !decodeMax(w, r, &body, 4<<10) {
		return
	}
	refuse := func(reason string) { writeJSON(w, http.StatusOK, map[string]any{"ok": false, "reason": reason}) }
	us, _, err := units.Load(s.cfg.UnitsDir)
	if err != nil {
		refuse("could not read the unit files")
		return
	}
	listed := false
	for _, u := range us {
		if u.Slug != body.Key {
			continue
		}
		for _, l := range u.Links {
			listed = listed || (l.Kind == "path" && l.URL == body.URL)
		}
	}
	if !listed {
		refuse("no such folder or file on this unit")
		return
	}
	real, err := filepath.EvalSymlinks(body.URL)
	if err != nil {
		refuse("that folder or file does not exist")
		return
	}
	home := ""
	if roots := s.roots(); len(roots) > 0 {
		home = roots[0]
	}
	if home == "" || !(real == home || strings.HasPrefix(real, home+string(filepath.Separator))) {
		refuse("only a folder or file inside your home folder can be opened")
		return
	}
	if s.cfg.Runner == nil {
		fail(w, http.StatusInternalServerError, errNoRunner.Error())
		return
	}
	args := []string{"-R", real}
	if fi, err := os.Stat(real); err == nil && fi.IsDir() && !strings.Contains(filepath.Base(real), ".") {
		args = []string{real}
	}
	if _, err := s.cfg.Runner.Run("open", args...); err != nil {
		refuse("could not open it: " + err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

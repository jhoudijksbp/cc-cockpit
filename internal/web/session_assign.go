package web

import (
	"net/http"

	"cc-cockpit/internal/units"
)

// registerSessionUnits adds GET /session/units (the read view of the units)
// and POST /session/assign (a session in no unit picks one), for /cu:context.
func (s *Server) registerSessionUnits() {
	s.mux.HandleFunc("/session/units", s.sessionAPI(http.MethodGet, func(w http.ResponseWriter, r *http.Request) {
		us, _, err := s.unitStore().Load()
		if err != nil {
			writeJSON(w, http.StatusOK, map[string]any{"ok": false, "reason": "could not read the unit files: " + err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, units.BuildView(s.cfg.UnitsDir, us))
	}))
	s.mux.HandleFunc("/session/assign", s.sessionAPI(http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if !decodeMax(w, r, &body, 4<<10) {
			return
		}
		if body == nil {
			fail(w, http.StatusBadRequest, "bad request")
			return
		}
		writeJSON(w, http.StatusOK, s.sessionAssign(body))
	}))
}

// sessionAssign is POST /session/assign: it moves a session to a unit like
// the page does (opMove), but only a session that is in no unit or in the
// "Which unit?" group may do it: what the owner set on the page, and a repo
// that exactly one active unit lists, win. It never creates a unit.
func (s *Server) sessionAssign(body map[string]any) map[string]any {
	reject := func(reason string) map[string]any { return map[string]any{"ok": false, "reason": reason} }
	sid, _ := body["id"].(string)
	slug, _ := body["unit"].(string)
	if sid == "" {
		return reject("'id' is missing: pass the session ID ($CLAUDE_CODE_SESSION_ID)")
	}
	if slug == "" {
		return reject("'unit' is missing: pass the slug of a unit from GET /session/units")
	}
	us, _, err := s.unitStore().Load()
	if err != nil {
		return reject("could not read the unit files: " + err.Error())
	}
	var target *units.Unit
	for i := range us {
		if us[i].Slug == slug {
			target = &us[i]
		}
	}
	switch {
	case target == nil:
		return reject("unknown context unit: " + slug)
	case target.Status == "archived":
		return reject("the context unit " + target.Name + " is archived")
	case target.Status == "parked":
		return reject("the context unit " + target.Name + " is parked: the owner unparks it on the cockpit page first")
	}
	snap, ferr := s.cfg.Fetch()
	in := unitInput(snap, ferr)
	if ferr != nil {
		return reject("the session feed is unreachable")
	}
	g, ok := groupOfSession(units.Compute(us, in.Live), sid)
	if !ok {
		return reject("the cockpit does not see this session yet: try again in a few seconds")
	}
	if g.Key != units.Ambiguous && !g.Auto {
		return reject("this session is already in the context unit " + g.Name + ": only the owner moves it, on the cockpit page")
	}
	if _, err := s.unitStore().Apply("/sessions/move", map[string]any{"id": sid, "to": slug}, in); err != nil {
		return reject(err.Error())
	}
	return map[string]any{"ok": true, "unit": slug}
}

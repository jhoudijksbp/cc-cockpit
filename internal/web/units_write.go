package web

import (
	"errors"
	"net/http"

	"cc-cockpit/internal/units"
)

// registerUnitWrites adds the routes that change context units. They answer
// 404 until a units folder is configured. The folder is read per request, so
// the handlers follow Config.UnitsDir.
func (s *Server) registerUnitWrites() {
	for route, limit := range units.Routes {
		route, limit := route, limit
		s.mux.HandleFunc(route, s.api(http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
			if s.cfg.UnitsDir == "" {
				http.NotFound(w, r)
				return
			}
			s.writeUnits(w, r, s.unitStore(), route, limit)
		}))
	}
}

// writeUnits runs one write route: it takes a feed snapshot (to know which
// sessions exist and which group they are in), applies the write and answers
// with the new state.
func (s *Server) writeUnits(w http.ResponseWriter, r *http.Request, st *units.Store, route string, limit int64) {
	var body map[string]any
	if !decodeMax(w, r, &body, limit) {
		return
	}
	if body == nil { // JSON null: the helper wants an object
		fail(w, http.StatusBadRequest, "bad request")
		return
	}
	snap, feedErr := s.cfg.Fetch()
	in := unitInput(snap, feedErr)
	res, err := st.Apply(route, body, in)
	if err != nil {
		var rj *units.Reject
		var we *units.WriteError
		switch {
		case errors.As(err, &rj), errors.As(err, &we):
			// 200, like the helper: the page shows the reason.
			writeJSON(w, http.StatusOK, map[string]any{"ok": false, "reason": err.Error()})
		default:
			fail(w, http.StatusInternalServerError, err.Error())
		}
		return
	}
	s.rekey(res.Rekeys)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "state": s.build(snap, feedErr)})
}

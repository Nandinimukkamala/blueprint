package httpapi

import (
	"net/http"

	"blueprint/internal/auth"
	"blueprint/internal/gen"
)

// getPrototype is the clickable prototype of one version, derived from its model (no LLM call).
func (s *Server) getPrototype(w http.ResponseWriter, r *http.Request) {
	pid, ok := pathID(w, r)
	if !ok {
		return
	}
	version, ok := versionParam(w, r)
	if !ok {
		return
	}
	raw, err := s.store.ModelJSON(r.Context(), auth.UserID(r.Context()), pid, version)
	if err != nil {
		s.storeErr(w, r, err)
		return
	}
	m, err := gen.Decode(raw)
	if err != nil {
		s.serverErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, gen.BuildPrototype(m))
}

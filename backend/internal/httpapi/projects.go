package httpapi

import (
	"net/http"
	"strings"

	"blueprint/internal/auth"
	"blueprint/internal/store"
)

func (s *Server) createProject(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || len(in.Name) > 200 || len(in.Description) > 5000 {
		writeErr(w, http.StatusBadRequest, "validation", "name is required (max 200 chars); description max 5000")
		return
	}
	p, err := s.store.CreateProject(r.Context(), auth.UserID(r.Context()), in.Name, in.Description)
	if err != nil {
		s.serverErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, p)
}

func (s *Server) listProjects(w http.ResponseWriter, r *http.Request) {
	limit, after, ok := pageParams(w, r)
	if !ok {
		return
	}
	ps, err := s.store.ListProjects(r.Context(), auth.UserID(r.Context()), limit, after)
	if err != nil {
		s.listErr(w, r, err)
		return
	}
	writePage(w, ps, limit, func(p store.Project) string { return store.TimeKey(p.CreatedAt, p.ID) })
}

func (s *Server) getProject(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	p, err := s.store.GetProject(r.Context(), auth.UserID(r.Context()), id)
	if err != nil {
		s.storeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) deleteProject(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := s.store.DeleteProject(r.Context(), auth.UserID(r.Context()), id); err != nil {
		s.storeErr(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

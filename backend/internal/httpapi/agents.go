package httpapi

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"

	"blueprint/internal/agents"
	"blueprint/internal/auth"
	"blueprint/internal/store"
)

const maxQuestionRunes = 2000

// decodeOptionalJSON reads a JSON body that may be absent.
func decodeOptionalJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	if r.ContentLength == 0 {
		return true
	}
	return decodeJSON(w, r, dst)
}

// ownedProject answers 404 unless the project exists and belongs to the caller.
func (s *Server) ownedProject(w http.ResponseWriter, r *http.Request) (string, bool) {
	pid, ok := pathID(w, r)
	if !ok {
		return "", false
	}
	if _, err := s.store.GetProject(r.Context(), auth.UserID(r.Context()), pid); err != nil {
		s.storeErr(w, r, err)
		return "", false
	}
	return pid, true
}

func noModel(w http.ResponseWriter) {
	writeErr(w, http.StatusConflict, "no_model", "analyze the project first, or ask about a version that exists")
}

func (s *Server) askAgent(w http.ResponseWriter, r *http.Request) {
	pid, ok := s.ownedProject(w, r)
	if !ok {
		return
	}
	agent := chi.URLParam(r, "agent")
	if agent != agents.Auto && !slices.Contains(s.agents, agent) {
		writeErr(w, http.StatusNotFound, "not_found", "not found")
		return
	}
	var in struct {
		Question string `json:"question"`
		Version  int    `json:"version"`
		Lens     string `json:"lens"` // current selection, used only by agent "auto" to break ties
		Item     string `json:"item"`
		AsRole   string `json:"as_role"` // answer as this role: its hidden fields are not shown to the agent
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	in.Question = strings.TrimSpace(in.Question)
	if in.Question == "" || utf8.RuneCountInString(in.Question) > maxQuestionRunes || in.Version < 0 || len(in.AsRole) > 100 || len(in.Lens) > 100 || len(in.Item) > 200 {
		writeErr(w, http.StatusBadRequest, "validation", "question is required (max 2000 characters); version must be positive")
		return
	}
	if agent == agents.Auto {
		agent = agents.Route(in.Question, in.Lens, in.Item)
	}
	id, version, err := s.store.StartAsk(r.Context(), auth.UserID(r.Context()), pid, agent, in.Question, strings.TrimSpace(in.AsRole), in.Version)
	if errors.Is(err, store.ErrNotFound) {
		noModel(w)
		return
	}
	if err != nil {
		s.serverErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"run_id": id, "version": version, "agent": agent})
}

func (s *Server) getAgentRun(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	a, err := s.store.AgentRunForOwner(r.Context(), auth.UserID(r.Context()), id)
	if err != nil {
		s.storeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, a)
}

func (s *Server) agentRunEvents(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	jobID, err := s.store.JobForAgentRun(r.Context(), auth.UserID(r.Context()), id)
	if err != nil {
		s.storeErr(w, r, err)
		return
	}
	s.streamJob(w, r, jobID)
}

func (s *Server) runAll(w http.ResponseWriter, r *http.Request) {
	pid, ok := s.ownedProject(w, r)
	if !ok {
		return
	}
	var in struct {
		Version int `json:"version"`
	}
	if !decodeOptionalJSON(w, r, &in) {
		return
	}
	if in.Version < 0 {
		writeErr(w, http.StatusBadRequest, "validation", "version must be positive")
		return
	}
	jobID, version, err := s.store.StartRunAll(r.Context(), auth.UserID(r.Context()), pid, in.Version, s.cfg.MaxAttempts)
	if errors.Is(err, store.ErrNotFound) {
		noModel(w)
		return
	}
	if err != nil {
		s.serverErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"job_id": jobID, "version": version})
}

func (s *Server) listArtifacts(w http.ResponseWriter, r *http.Request) {
	pid, ok := pathID(w, r)
	if !ok {
		return
	}
	version, ok := versionParam(w, r)
	if !ok {
		return
	}
	as, err := s.store.ListArtifacts(r.Context(), auth.UserID(r.Context()), pid, version)
	if err != nil {
		s.storeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, as)
}

func (s *Server) getArtifact(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	a, err := s.store.ArtifactForOwner(r.Context(), auth.UserID(r.Context()), id)
	if err != nil {
		s.storeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, a)
}

func (s *Server) listSkills(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.skills.List())
}

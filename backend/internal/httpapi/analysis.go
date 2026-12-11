package httpapi

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"strconv"

	"blueprint/internal/auth"
	"blueprint/internal/gen"
	"blueprint/internal/store"
)

// versionParam reads ?version= (absent = 0 = latest finished).
func versionParam(w http.ResponseWriter, r *http.Request) (int, bool) {
	v := r.URL.Query().Get("version")
	if v == "" {
		return 0, true
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 {
		writeErr(w, http.StatusBadRequest, "bad_request", "version must be a positive integer")
		return 0, false
	}
	return n, true
}

func (s *Server) startAnalysis(w http.ResponseWriter, r *http.Request) {
	pid, ok := pathID(w, r)
	if !ok {
		return
	}
	jobID, version, err := s.store.StartAnalysis(r.Context(), auth.UserID(r.Context()), pid, s.cfg.MaxAttempts)
	if errors.Is(err, store.ErrNoDocuments) {
		writeErr(w, http.StatusConflict, "no_documents", "upload at least one document that was read successfully before analyzing")
		return
	}
	if errors.Is(err, store.ErrBusy) {
		writeErr(w, http.StatusConflict, "analysis_running", "an analysis is already running for this project; wait for it to finish")
		return
	}
	if errors.Is(err, store.ErrAtCapacity) {
		w.Header().Set("Retry-After", "30")
		writeErr(w, http.StatusTooManyRequests, "at_capacity", "too many analyses are running right now; try again shortly")
		return
	}
	if err != nil {
		s.storeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"job_id": jobID, "version": version})
}

func (s *Server) listAnalyses(w http.ResponseWriter, r *http.Request) {
	pid, ok := pathID(w, r)
	if !ok {
		return
	}
	owner := auth.UserID(r.Context())
	if _, err := s.store.GetProject(r.Context(), owner, pid); err != nil {
		s.storeErr(w, r, err)
		return
	}
	limit, after, ok := pageParams(w, r)
	if !ok {
		return
	}
	as, err := s.store.ListAnalyses(r.Context(), owner, pid, limit, after)
	if err != nil {
		s.listErr(w, r, err)
		return
	}
	writePage(w, as, limit, func(a store.Analysis) string { return strconv.Itoa(a.Version) })
}

func (s *Server) getModel(w http.ResponseWriter, r *http.Request) {
	pid, ok := pathID(w, r)
	if !ok {
		return
	}
	version, ok := versionParam(w, r)
	if !ok {
		return
	}
	b, err := s.store.ModelJSON(r.Context(), auth.UserID(r.Context()), pid, version)
	if err != nil {
		s.storeErr(w, r, err)
		return
	}
	// The stored model of a version never changes, but overrides apply to every version, so the
	// body can: revalidate each time (no-cache) and let the ETag turn an unchanged model into a 304.
	sum := sha256.Sum256(b)
	etag := `"` + hex.EncodeToString(sum[:16]) + `"`
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "private, no-cache")
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(b)
}

func (s *Server) getAnnotations(w http.ResponseWriter, r *http.Request) {
	pid, ok := pathID(w, r)
	if !ok {
		return
	}
	version, ok := versionParam(w, r)
	if !ok {
		return
	}
	a, err := s.store.Annotations(r.Context(), auth.UserID(r.Context()), pid, version)
	if err != nil {
		s.storeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, a)
}

func (s *Server) entityCount(w http.ResponseWriter, r *http.Request) {
	pid, ok := pathID(w, r)
	if !ok {
		return
	}
	version, ok := versionParam(w, r)
	if !ok {
		return
	}
	n, v, err := s.store.EntityCount(r.Context(), auth.UserID(r.Context()), pid, version)
	if err != nil {
		s.storeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"version": v, "count": n})
}

func (s *Server) getEvidence(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	d, err := s.store.EvidenceDetail(r.Context(), auth.UserID(r.Context()), id)
	if err != nil {
		s.storeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

// modelDiff compares two finished versions (?from=&to=, both required).
func (s *Server) modelDiff(w http.ResponseWriter, r *http.Request) {
	pid, ok := pathID(w, r)
	if !ok {
		return
	}
	var ms [2]gen.Model
	for i, p := range []string{"from", "to"} {
		v, err := strconv.Atoi(r.URL.Query().Get(p))
		if err != nil || v < 1 {
			writeErr(w, http.StatusBadRequest, "bad_request", "from and to must be positive version numbers")
			return
		}
		raw, err := s.store.ModelJSON(r.Context(), auth.UserID(r.Context()), pid, v)
		if err != nil {
			s.storeErr(w, r, err)
			return
		}
		if ms[i], err = gen.Decode(raw); err != nil {
			s.serverErr(w, r, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, gen.Diff(ms[0], ms[1]))
}

// usage reports today's token use against the per-project daily budget (0 = unlimited).
func (s *Server) usage(w http.ResponseWriter, r *http.Request) {
	pid, ok := pathID(w, r)
	if !ok {
		return
	}
	if _, err := s.store.GetProject(r.Context(), auth.UserID(r.Context()), pid); err != nil {
		s.storeErr(w, r, err)
		return
	}
	n, err := s.store.LLMTokensToday(r.Context(), pid)
	if err != nil {
		s.serverErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int64{"tokens_today": n, "budget": s.cfg.LLM.TokenBudget})
}

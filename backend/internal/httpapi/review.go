package httpapi

import (
	"errors"
	"net/http"

	"blueprint/internal/auth"
	"blueprint/internal/gen"
	"blueprint/internal/store"
)

type reviewResponse struct {
	gen.Review
	Version   int                 `json:"version"`
	Sentences []store.PossibleGap `json:"sentences"` // uncovered normative sentences; listed after the queue, not part of its progress
	Baseline  *store.Baseline     `json:"baseline"`
}

// getReview is the review queue of one version: what is still undecided, and N of M reviewed.
func (s *Server) getReview(w http.ResponseWriter, r *http.Request) {
	pid, ok := pathID(w, r)
	if !ok {
		return
	}
	version, ok := versionParam(w, r)
	if !ok {
		return
	}
	ctx, uid := r.Context(), auth.UserID(r.Context())
	beforeRaw, afterRaw, v, err := s.store.ReviewModels(ctx, uid, pid, version)
	if err != nil {
		s.storeErr(w, r, err)
		return
	}
	before, err1 := gen.Decode(beforeRaw)
	after, err2 := gen.Decode(afterRaw)
	if err1 != nil || err2 != nil {
		s.serverErr(w, r, errOr(err1, err2))
		return
	}
	decided, err := s.store.GapDecisions(ctx, pid)
	if err != nil {
		s.serverErr(w, r, err)
		return
	}
	base, runID, err := s.store.CurrentBaseline(ctx, uid, pid)
	if err != nil {
		s.serverErr(w, r, err)
		return
	}
	var baseModel *gen.Model
	if base != nil && base.Version != v {
		raw, err := s.store.ModelJSONRun(ctx, runID)
		if err == nil {
			if m, err := gen.Decode(raw); err == nil {
				baseModel = &m
			}
		}
	}
	an, err := s.store.Annotations(ctx, uid, pid, v)
	if err != nil {
		s.serverErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, reviewResponse{Review: gen.ReviewQueue(before, after, decided, baseModel), Version: v, Sentences: an.PossibleGaps, Baseline: base})
}

func errOr(a, b error) error {
	if a != nil {
		return a
	}
	return b
}

// setGapDecision accepts or rejects a rule-based gap (action "" clears the decision, which is how undo works).
func (s *Server) setGapDecision(w http.ResponseWriter, r *http.Request) {
	pid, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		GapID  string `json:"gap_id"`
		Action string `json:"action"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	if err := s.store.SetGapDecision(r.Context(), auth.UserID(r.Context()), pid, in.GapID, in.Action); err != nil {
		if errors.Is(err, store.ErrInvalid) {
			writeErr(w, http.StatusBadRequest, "validation", err.Error())
			return
		}
		s.storeErr(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// undismissGap brings a dismissed possible-gap sentence back (undo of a dismissal).
func (s *Server) undismissGap(w http.ResponseWriter, r *http.Request) {
	pid, ok := pathID(w, r)
	if !ok {
		return
	}
	var in store.Selection
	if !decodeJSON(w, r, &in) {
		return
	}
	if !uuidRe.MatchString(in.ChunkID) {
		writeErr(w, http.StatusBadRequest, "validation", "chunk_id is required")
		return
	}
	if err := s.store.UndismissGap(r.Context(), auth.UserID(r.Context()), pid, in); err != nil {
		s.storeErr(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) getBaseline(w http.ResponseWriter, r *http.Request) {
	pid, ok := pathID(w, r)
	if !ok {
		return
	}
	if _, err := s.store.GetProject(r.Context(), auth.UserID(r.Context()), pid); err != nil {
		s.storeErr(w, r, err)
		return
	}
	b, _, err := s.store.CurrentBaseline(r.Context(), auth.UserID(r.Context()), pid)
	if err != nil {
		s.serverErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"baseline": b})
}

// approveBaseline marks a version as the approved baseline. It blocks nothing; it is shown in the header, diff and exports.
func (s *Server) approveBaseline(w http.ResponseWriter, r *http.Request) {
	pid, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		Version int    `json:"version"`
		Note    string `json:"note"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	b, err := s.store.ApproveBaseline(r.Context(), auth.UserID(r.Context()), pid, in.Version, in.Note)
	if err != nil {
		if errors.Is(err, store.ErrInvalid) {
			writeErr(w, http.StatusBadRequest, "validation", err.Error())
			return
		}
		s.storeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, b)
}

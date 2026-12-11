package httpapi

import (
	"errors"
	"net/http"

	"blueprint/internal/auth"
	"blueprint/internal/gen"
	"blueprint/internal/store"
)

// setOverride records a person's decision (confirm, edit or reject) about one item of the model.
func (s *Server) setOverride(w http.ResponseWriter, r *http.Request) {
	pid, ok := pathID(w, r)
	if !ok {
		return
	}
	var in store.Override
	if !decodeJSON(w, r, &in) {
		return
	}
	if err := in.Validate(); err != nil {
		writeErr(w, http.StatusBadRequest, "validation", err.Error())
		return
	}
	if err := s.store.SetOverride(r.Context(), auth.UserID(r.Context()), pid, in); err != nil {
		s.storeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, in)
}

// clearOverride undoes a decision (type and name come as query parameters).
func (s *Server) clearOverride(w http.ResponseWriter, r *http.Request) {
	pid, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := s.store.ClearOverride(r.Context(), auth.UserID(r.Context()), pid, r.URL.Query().Get("subject_type"), r.URL.Query().Get("name")); err != nil {
		s.storeErr(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) listOverrides(w http.ResponseWriter, r *http.Request) {
	pid, ok := pathID(w, r)
	if !ok {
		return
	}
	if _, err := s.store.GetProject(r.Context(), auth.UserID(r.Context()), pid); err != nil {
		s.storeErr(w, r, err)
		return
	}
	list, err := s.store.Overrides(r.Context(), pid)
	if err != nil {
		s.serverErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// getGaps builds the gaps report from the (decision-adjusted) model with plain rules.
func (s *Server) getGaps(w http.ResponseWriter, r *http.Request) {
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
	writeJSON(w, http.StatusOK, gen.Gaps(m))
}

// undoOverride reverts the latest decision change that is still in effect.
func (s *Server) undoOverride(w http.ResponseWriter, r *http.Request) {
	pid, ok := pathID(w, r)
	if !ok {
		return
	}
	h, err := s.store.UndoOverride(r.Context(), auth.UserID(r.Context()), pid)
	if errors.Is(err, store.ErrNothingToUndo) {
		writeErr(w, http.StatusConflict, "nothing_to_undo", "there is no decision to undo")
		return
	}
	if err != nil {
		s.storeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, h)
}

func (s *Server) overrideHistory(w http.ResponseWriter, r *http.Request) {
	pid, ok := pathID(w, r)
	if !ok {
		return
	}
	if _, err := s.store.GetProject(r.Context(), auth.UserID(r.Context()), pid); err != nil {
		s.storeErr(w, r, err)
		return
	}
	list, err := s.store.OverrideHistory(r.Context(), auth.UserID(r.Context()), pid)
	if err != nil {
		s.serverErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// addManual stores an item added from a selection, or a quote attached to an item.
func (s *Server) addManual(w http.ResponseWriter, r *http.Request) {
	pid, ok := pathID(w, r)
	if !ok {
		return
	}
	var in store.ManualItem
	if !decodeJSON(w, r, &in) {
		return
	}
	if err := in.Validate(); err != nil || !uuidRe.MatchString(in.Selection.ChunkID) {
		if err == nil {
			err = errors.New("selection.chunk_id must be a chunk id")
		}
		writeErr(w, http.StatusBadRequest, "validation", err.Error())
		return
	}
	if err := s.store.AddManual(r.Context(), auth.UserID(r.Context()), pid, in); err != nil {
		if errors.Is(err, store.ErrInvalid) {
			writeErr(w, http.StatusBadRequest, "validation", err.Error())
			return
		}
		s.storeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, in)
}

// deleteManual removes a manual item (action, subject_type and name as query parameters).
func (s *Server) deleteManual(w http.ResponseWriter, r *http.Request) {
	pid, ok := pathID(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	if err := s.store.DeleteManual(r.Context(), auth.UserID(r.Context()), pid, q.Get("action"), q.Get("subject_type"), q.Get("name")); err != nil {
		s.storeErr(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// dismissGap hides one possible-gap sentence.
func (s *Server) dismissGap(w http.ResponseWriter, r *http.Request) {
	pid, ok := pathID(w, r)
	if !ok {
		return
	}
	var in store.Selection
	if !decodeJSON(w, r, &in) {
		return
	}
	if !uuidRe.MatchString(in.ChunkID) || in.Start < 0 || in.End <= in.Start {
		writeErr(w, http.StatusBadRequest, "validation", "chunk_id and start < end are required")
		return
	}
	if err := s.store.DismissGap(r.Context(), auth.UserID(r.Context()), pid, in); err != nil {
		s.storeErr(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

package httpapi

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"blueprint/internal/auth"
	"blueprint/internal/store"
)

func terminal(status string) bool {
	return status == "done" || status == "failed" || status == "cancelled" || status == "dead"
}

// jobEvents streams job_events as SSE. Resume with the Last-Event-ID header.
func (s *Server) jobEvents(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if _, err := s.store.JobForOwner(r.Context(), auth.UserID(r.Context()), id); err != nil {
		s.storeErr(w, r, err)
		return
	}
	s.streamJob(w, r, id)
}

// streamJob streams the events of a job the caller is already allowed to see.
func (s *Server) streamJob(w http.ResponseWriter, r *http.Request, id string) {
	fl, ok := w.(http.Flusher)
	if !ok {
		s.serverErr(w, r, fmt.Errorf("response writer cannot flush"))
		return
	}
	defer s.m.SSE()()
	var last int64
	if v := r.Header.Get("Last-Event-ID"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 0 {
			writeErr(w, http.StatusBadRequest, "bad_request", "invalid Last-Event-ID")
			return
		}
		last = n
	}
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	fl.Flush()

	write := func(evs []store.Event) {
		for _, e := range evs {
			fmt.Fprintf(w, "id: %d\nevent: %s\ndata: %s\n\n", e.ID, e.Type, e.Data)
			last = e.ID
		}
		fl.Flush()
	}
	poll := time.NewTicker(500 * time.Millisecond)
	defer poll.Stop()
	beat := time.NewTicker(15 * time.Second)
	defer beat.Stop()
	for {
		evs, status, err := s.store.EventsAfter(r.Context(), id, last)
		if err != nil {
			return // client gone or DB error; the client reconnects with Last-Event-ID
		}
		write(evs)
		if len(evs) > 0 {
			continue // drain full batches before waiting
		}
		if terminal(status) {
			// events are written before the status flips, so one more read is complete
			if evs, _, err := s.store.EventsAfter(r.Context(), id, last); err == nil && len(evs) > 0 {
				write(evs)
				continue
			}
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-beat.C:
			fmt.Fprint(w, ": keepalive\n\n")
			fl.Flush()
		case <-poll.C:
		}
	}
}

// cancelJob stops a queued or running job. A job that already finished answers 409.
func (s *Server) cancelJob(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := s.store.CancelJob(r.Context(), auth.UserID(r.Context()), id); err != nil {
		if errors.Is(err, store.ErrNotCancellable) {
			writeErr(w, http.StatusConflict, "job_finished", "the job has already finished")
			return
		}
		s.storeErr(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) retryJob(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	err := s.store.RetryJob(r.Context(), auth.UserID(r.Context()), id)
	switch {
	case errors.Is(err, store.ErrNotRetryable):
		writeErr(w, http.StatusConflict, "not_dead", "only a job that ran out of attempts can be retried")
	case errors.Is(err, store.ErrBusy):
		writeErr(w, http.StatusConflict, "analysis_running", "another analysis is already running for this project")
	case err != nil:
		s.storeErr(w, r, err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

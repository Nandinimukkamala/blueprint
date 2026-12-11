package httpapi

import (
	"bytes"
	"context"
	"net/http"

	"blueprint/internal/auth"
)

// recorder keeps what the handler wrote so it can be replayed for a repeated Idempotency-Key.
type recorder struct {
	http.ResponseWriter
	status int
	body   bytes.Buffer
}

func (r *recorder) WriteHeader(c int) { r.status = c; r.ResponseWriter.WriteHeader(c) }
func (r *recorder) Write(b []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	if r.body.Len() < 64<<10 {
		r.body.Write(b)
	}
	return r.ResponseWriter.Write(b)
}

// idempotent makes a POST safe to repeat: with an Idempotency-Key header, the first 2xx response is stored
// and replayed for the same user, path and key. Failed requests are forgotten so the client can retry.
// shortcut: the request body is not compared with the first one, add a hash if clients reuse keys carelessly.
func (s *Server) idempotent(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.Header.Get("Idempotency-Key")
		if key == "" {
			next.ServeHTTP(w, r)
			return
		}
		if len(key) > 200 {
			writeErr(w, http.StatusBadRequest, "bad_request", "Idempotency-Key is too long")
			return
		}
		owner, route := auth.UserID(r.Context()), r.Method+" "+r.URL.Path
		fresh, status, body, err := s.store.IdemBegin(r.Context(), owner, route, key)
		if err != nil {
			s.serverErr(w, r, err)
			return
		}
		if !fresh {
			if status == 0 {
				writeErr(w, http.StatusConflict, "request_in_progress", "a request with this Idempotency-Key is still running")
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Idempotent-Replay", "true")
			w.WriteHeader(status)
			_, _ = w.Write(body)
			return
		}
		rec := &recorder{ResponseWriter: w}
		next.ServeHTTP(rec, r)
		bg := context.WithoutCancel(r.Context())
		if rec.status >= 200 && rec.status < 300 && rec.body.Len() < 64<<10 {
			err = s.store.IdemFinish(bg, owner, route, key, rec.status, rec.body.Bytes())
		} else {
			err = s.store.IdemRelease(bg, owner, route, key)
		}
		if err != nil {
			s.log.Error("saving idempotency key", "err", err)
		}
	})
}

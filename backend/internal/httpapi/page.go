package httpapi

import (
	"encoding/base64"
	"errors"
	"net/http"
	"strconv"

	"blueprint/internal/store"
)

const (
	defaultLimit = 50
	maxLimit     = 200
)

// pageParams reads ?limit= and ?cursor=; the cursor is opaque to clients (base64 of the store's key).
func pageParams(w http.ResponseWriter, r *http.Request) (limit int, after string, ok bool) {
	limit = defaultLimit
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > maxLimit {
			writeErr(w, http.StatusBadRequest, "bad_request", "limit must be between 1 and "+strconv.Itoa(maxLimit))
			return 0, "", false
		}
		limit = n
	}
	if c := r.URL.Query().Get("cursor"); c != "" {
		b, err := base64.RawURLEncoding.DecodeString(c)
		if err != nil {
			writeErr(w, http.StatusBadRequest, "bad_cursor", "invalid cursor")
			return 0, "", false
		}
		after = string(b)
	}
	return limit, after, true
}

// writePage sends {items, next_cursor}. items holds up to limit+1 rows; key gives the cursor key of a row.
func writePage[T any](w http.ResponseWriter, items []T, limit int, key func(T) string) {
	var next *string
	if len(items) > limit {
		items = items[:limit]
		c := base64.RawURLEncoding.EncodeToString([]byte(key(items[limit-1])))
		next = &c
	}
	if items == nil {
		items = []T{}
	}
	writeJSON(w, http.StatusOK, struct {
		Items      []T     `json:"items"`
		NextCursor *string `json:"next_cursor"`
	}{items, next})
}

// listErr maps a bad cursor to 400 and everything else as storeErr does.
func (s *Server) listErr(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, store.ErrBadCursor) {
		writeErr(w, http.StatusBadRequest, "bad_cursor", "invalid cursor")
		return
	}
	s.storeErr(w, r, err)
}

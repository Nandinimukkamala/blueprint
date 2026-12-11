package httpapi

import (
	"net/http"
	"net/mail"
	"strings"
	"sync"

	"blueprint/internal/auth"
	"blueprint/internal/store"
)

type credentials struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

func (s *Server) register(w http.ResponseWriter, r *http.Request) {
	if !s.login.allow(r) {
		w.Header().Set("Retry-After", "60")
		writeErr(w, http.StatusTooManyRequests, "rate_limited", "too many attempts, try again later")
		return
	}
	var c credentials
	if !decodeJSON(w, r, &c) {
		return
	}
	email := strings.ToLower(strings.TrimSpace(c.Email))
	if _, err := mail.ParseAddress(email); err != nil || len(email) > 254 {
		writeErr(w, http.StatusBadRequest, "validation", "a valid email is required")
		return
	}
	if len(c.Password) < 8 || len(c.Password) > 128 {
		writeErr(w, http.StatusBadRequest, "validation", "password must be 8 to 128 characters")
		return
	}
	hash, err := auth.HashPassword(c.Password)
	if err != nil {
		s.serverErr(w, r, err)
		return
	}
	u, err := s.store.CreateUser(r.Context(), email, hash)
	if err == store.ErrDuplicate {
		writeErr(w, http.StatusConflict, "email_taken", "email already registered")
		return
	}
	if err != nil {
		s.serverErr(w, r, err)
		return
	}
	s.issue(w, r, u, http.StatusCreated)
}

var (
	dummyOnce sync.Once
	dummyHash string
)

func (s *Server) loginHandler(w http.ResponseWriter, r *http.Request) {
	if !s.login.allow(r) {
		w.Header().Set("Retry-After", "60")
		writeErr(w, http.StatusTooManyRequests, "rate_limited", "too many login attempts, try again later")
		return
	}
	var c credentials
	if !decodeJSON(w, r, &c) {
		return
	}
	u, err := s.store.UserByEmail(r.Context(), strings.ToLower(strings.TrimSpace(c.Email)))
	hash := u.PasswordHash
	if err != nil { // unknown user: still burn a hash so timing does not reveal it
		dummyOnce.Do(func() { dummyHash, _ = auth.HashPassword("dummy-password") })
		hash = dummyHash
	}
	if !auth.CheckPassword(c.Password, hash) || err != nil {
		writeErr(w, http.StatusUnauthorized, "invalid_credentials", "invalid email or password")
		return
	}
	s.issue(w, r, u, http.StatusOK)
}

func (s *Server) issue(w http.ResponseWriter, r *http.Request, u store.User, status int) {
	tok, err := auth.IssueToken(s.cfg.JWTSecret, u.ID, s.cfg.TokenTTL)
	if err != nil {
		s.serverErr(w, r, err)
		return
	}
	writeJSON(w, status, map[string]any{"token": tok, "user": map[string]string{"id": u.ID, "email": u.Email}})
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	u, err := s.store.UserByID(r.Context(), auth.UserID(r.Context()))
	if err != nil {
		s.storeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"id": u.ID, "email": u.Email})
}

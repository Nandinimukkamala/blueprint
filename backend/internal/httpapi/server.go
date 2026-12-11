// Package httpapi is the REST + SSE layer: decode, validate, call store, encode.
package httpapi

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"blueprint/internal/auth"
	"blueprint/internal/config"
	"blueprint/internal/obs"
	"blueprint/internal/skills"
	"blueprint/internal/store"
)

type Server struct {
	cfg    config.Config
	store  *store.Store
	log    *slog.Logger
	login  *ipLimiter
	user   *ipLimiter
	agents []string
	skills *skills.Set
	m      *obs.Metrics // nil = no metrics
}

// New builds the HTTP handler. agents lists the agent names the ask endpoint accepts.
func New(cfg config.Config, st *store.Store, log *slog.Logger, agents []string, sk *skills.Set) http.Handler {
	return NewObserved(cfg, st, log, agents, sk, nil)
}

// NewObserved is New with Prometheus metrics (served at /metrics, outside /api so the web proxy does not publish it).
func NewObserved(cfg config.Config, st *store.Store, log *slog.Logger, agents []string, sk *skills.Set, m *obs.Metrics) http.Handler {
	s := &Server{cfg: cfg, store: st, log: log, login: newIPLimiter(cfg.LoginRPM), user: newIPLimiter(cfg.UserRPM), agents: agents, skills: sk, m: m}
	r := chi.NewRouter()
	r.Use(middleware.RequestID, s.requestIDHeader, s.securityHeaders, s.cors, middleware.Recoverer, s.accessLog)
	r.Get("/healthz", s.healthz)
	r.Method(http.MethodGet, "/metrics", s.m.Handler())
	r.Route("/api", func(r chi.Router) {
		r.Get("/openapi.yaml", serveOpenAPI)
		r.Post("/auth/register", s.register)
		r.Post("/auth/login", s.loginHandler)
		r.Group(func(r chi.Router) {
			r.Use(s.requireAuth)
			r.Get("/me", s.me)
			r.Post("/projects", s.createProject)
			r.Get("/projects", s.listProjects)
			r.Get("/projects/{id}", s.getProject)
			r.Delete("/projects/{id}", s.deleteProject)
			r.With(s.userLimit, s.idempotent).Post("/projects/{id}/documents", s.uploadDocument)
			r.Get("/projects/{id}/documents", s.listDocuments)
			r.Delete("/documents/{id}", s.deleteDocument)
			r.Get("/documents/{id}/chunks", s.listChunks)
			r.Get("/documents/{id}/content", s.documentContent)
			r.Get("/projects/{id}/annotations", s.getAnnotations)
			r.With(s.userLimit, s.idempotent).Post("/projects/{id}/analyses", s.startAnalysis)
			r.Get("/projects/{id}/analyses", s.listAnalyses)
			r.Get("/projects/{id}/model", s.getModel)
			r.Get("/projects/{id}/model/diff", s.modelDiff)
			r.Get("/projects/{id}/gaps", s.getGaps)
			r.Get("/projects/{id}/overrides", s.listOverrides)
			r.Put("/projects/{id}/overrides", s.setOverride)
			r.Delete("/projects/{id}/overrides", s.clearOverride)
			r.Post("/projects/{id}/overrides/undo", s.undoOverride)
			r.Post("/projects/{id}/manual-items", s.addManual)
			r.Delete("/projects/{id}/manual-items", s.deleteManual)
			r.Post("/projects/{id}/possible-gaps/dismiss", s.dismissGap)
			r.Get("/projects/{id}/overrides/history", s.overrideHistory)
			r.Get("/projects/{id}/review", s.getReview)
			r.Get("/projects/{id}/prototype", s.getPrototype)
			r.Put("/projects/{id}/gap-decisions", s.setGapDecision)
			r.Delete("/projects/{id}/possible-gaps/dismiss", s.undismissGap)
			r.Get("/projects/{id}/baseline", s.getBaseline)
			r.Post("/projects/{id}/baseline", s.approveBaseline)
			r.Get("/projects/{id}/model/entities/count", s.entityCount)
			r.Get("/projects/{id}/usage", s.usage)
			r.Get("/evidence/{id}", s.getEvidence)
			r.With(s.userLimit, s.idempotent).Post("/projects/{id}/agents/run-all", s.runAll)
			r.With(s.userLimit).Post("/projects/{id}/agents/{agent}/ask", s.askAgent)
			r.Get("/agent-runs/{id}", s.getAgentRun)
			r.Get("/agent-runs/{id}/events", s.agentRunEvents)
			r.Get("/projects/{id}/artifacts", s.listArtifacts)
			r.Get("/artifacts/{id}", s.getArtifact)
			r.Get("/jobs/{id}/events", s.jobEvents)
			r.Post("/jobs/{id}/cancel", s.cancelJob)
			r.Post("/jobs/{id}/retry", s.retryJob)
			r.Get("/skills", s.listSkills)
		})
	})
	return r
}

//go:embed openapi.yaml
var openapiYAML []byte

func serveOpenAPI(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/yaml")
	_, _ = w.Write(openapiYAML)
}

func (s *Server) healthz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.store.Ping(ctx); err != nil {
		s.log.Error("healthz ping", "err", err)
		writeErr(w, http.StatusServiceUnavailable, "unavailable", "database unavailable")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) accessLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
		start := time.Now()
		r = r.WithContext(obs.With(r.Context(), "request_id", middleware.GetReqID(r.Context())))
		next.ServeHTTP(ww, r)
		route := "unmatched" // the route pattern, never the raw path: ids would blow up the label set
		if rc := chi.RouteContext(r.Context()); rc != nil && rc.RoutePattern() != "" {
			route = rc.RoutePattern()
		}
		s.m.HTTP(r.Method, route, strconv.Itoa(ww.Status()), time.Since(start))
		s.log.InfoContext(r.Context(), "request", "id", middleware.GetReqID(r.Context()), "method", r.Method,
			"path", r.URL.Path, "status", ww.Status(), "ms", time.Since(start).Milliseconds())
	})
}

func (s *Server) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tok, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok {
			writeErr(w, http.StatusUnauthorized, "unauthorized", "missing bearer token")
			return
		}
		id, err := auth.ParseToken(s.cfg.JWTSecret, tok)
		if err != nil {
			writeErr(w, http.StatusUnauthorized, "unauthorized", "invalid or expired token")
			return
		}
		next.ServeHTTP(w, r.WithContext(auth.WithUserID(r.Context(), id)))
	})
}

type errBody struct {
	Error struct {
		Code      string `json:"code"`
		Message   string `json:"message"`
		Details   any    `json:"details,omitempty"`
		RequestID string `json:"request_id,omitempty"`
	} `json:"error"`
}

func writeErr(w http.ResponseWriter, status int, code, msg string) {
	var b errBody
	b.Error.Code, b.Error.Message = code, msg
	b.Error.RequestID = w.Header().Get("X-Request-Id") // set by requestIDHeader before any handler runs
	writeJSON(w, status, b)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// serverErr logs the real error and returns a generic 500 (never leaks internals).
func (s *Server) serverErr(w http.ResponseWriter, r *http.Request, err error) {
	s.log.Error("internal error", "id", middleware.GetReqID(r.Context()), "path", r.URL.Path, "err", err)
	writeErr(w, http.StatusInternalServerError, "internal", "internal error")
}

// storeErr maps expected store errors to HTTP and everything else to 500.
func (s *Server) storeErr(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, store.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "not_found", "not found")
		return
	}
	s.serverErr(w, r, err)
}

// decodeJSON reads a size-limited JSON body.
func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "invalid JSON body")
		return false
	}
	return true
}

var uuidRe = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// pathID returns the {id} URL param, or writes 404 when it is not a UUID.
func pathID(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := chi.URLParam(r, "id")
	if !uuidRe.MatchString(id) {
		writeErr(w, http.StatusNotFound, "not_found", "not found")
		return "", false
	}
	return id, true
}

func (s *Server) requestIDHeader(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Request-Id", middleware.GetReqID(r.Context()))
		next.ServeHTTP(w, r)
	})
}

// securityHeaders suits a JSON API: nothing it returns should be rendered, framed or cached.
func (s *Server) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
		h.Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

// cors allows one browser origin (WEB_ORIGIN). The built app is served same-origin through
// nginx and needs none; this exists for a separately hosted frontend.
func (s *Server) cors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if o := r.Header.Get("Origin"); o != "" && s.cfg.WebOrigin != "" && o == s.cfg.WebOrigin {
			h := w.Header()
			h.Set("Access-Control-Allow-Origin", o)
			h.Set("Access-Control-Allow-Headers", "Authorization, Content-Type, Last-Event-ID")
			h.Set("Access-Control-Allow-Methods", "GET, POST, DELETE, OPTIONS")
			h.Set("Access-Control-Expose-Headers", "X-Request-Id")
			h.Add("Vary", "Origin")
			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// userLimit throttles the expensive endpoints per signed-in user (after requireAuth).
func (s *Server) userLimit(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.user.allowKey(auth.UserID(r.Context())) {
			w.Header().Set("Retry-After", "60")
			writeErr(w, http.StatusTooManyRequests, "rate_limited", "too many requests, slow down and try again shortly")
			return
		}
		next.ServeHTTP(w, r)
	})
}

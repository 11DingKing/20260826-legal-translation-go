package httpapi

import (
	"log/slog"
	"net/http"

	"github.com/11DingKing/20260826-legal-translation-go/internal/service"
	"github.com/11DingKing/20260826-legal-translation-go/internal/storage"
)

type Server struct {
	db       *storage.Database
	services service.Services
	logger   *slog.Logger
}

func New(db *storage.Database, services service.Services, logger *slog.Logger) *Server {
	if logger == nil {
		logger = slog.Default()
	}
	return &Server{db: db, services: services, logger: logger}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.health)
	mux.HandleFunc("GET /readyz", s.ready)
	mux.HandleFunc("POST /v1/auth/login", s.login)
	mux.HandleFunc("POST /v1/auth/logout", s.authenticated(s.logout))
	mux.HandleFunc("GET /v1/auth/me", s.authenticated(s.me))
	mux.HandleFunc("POST /v1/users", s.authenticated(s.createUser))
	mux.HandleFunc("POST /v1/cases", s.authenticated(s.createCase))
	mux.HandleFunc("GET /v1/cases", s.authenticated(s.listCases))
	mux.HandleFunc("GET /v1/cases/{caseID}", s.authenticated(s.getCase))
	mux.HandleFunc("POST /v1/cases/{caseID}/withdraw", s.authenticated(s.withdrawCase))
	mux.HandleFunc("POST /v1/cases/{caseID}/assignments", s.authenticated(s.assign))
	mux.HandleFunc("POST /v1/documents/{documentID}/versions", s.authenticated(s.submitVersion))
	mux.HandleFunc("POST /v1/versions/{versionID}/reviews", s.authenticated(s.reviewVersion))
	mux.HandleFunc("POST /v1/cases/{caseID}/confirm", s.authenticated(s.confirmDelivery))
	mux.HandleFunc("POST /v1/cases/{caseID}/archive", s.authenticated(s.archiveCase))
	mux.HandleFunc("POST /v1/cases/{caseID}/destroy", s.authenticated(s.destroyCase))
	mux.HandleFunc("POST /v1/cases/{caseID}/terms", s.authenticated(s.addTerm))
	mux.HandleFunc("GET /v1/cases/{caseID}/terms", s.authenticated(s.listTerms))
	mux.HandleFunc("GET /v1/cases/{caseID}/audit", s.authenticated(s.auditTrail))
	return s.middleware(mux)
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "alive"})
}

func (s *Server) ready(w http.ResponseWriter, r *http.Request) {
	health := s.db.Health(r.Context())
	if !health.Ready {
		writeJSON(w, http.StatusServiceUnavailable, health)
		return
	}
	writeJSON(w, http.StatusOK, health)
}

func meta(r *http.Request) service.RequestMeta {
	return service.RequestMeta{RequestID: requestID(r.Context()), IdempotencyKey: r.Header.Get("Idempotency-Key"),
		Method: r.Method, Path: r.URL.Path}
}

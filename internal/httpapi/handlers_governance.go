package httpapi

import (
	"net/http"

	"github.com/11DingKing/20260826-legal-translation-go/internal/domain"
	"github.com/11DingKing/20260826-legal-translation-go/internal/security"
	"github.com/11DingKing/20260826-legal-translation-go/internal/service"
)

func (s *Server) addTerm(w http.ResponseWriter, r *http.Request) {
	identity, ok := principal(r.Context())
	if !ok {
		writeError(w, r, domain.ErrUnauthorized)
		return
	}
	var input service.TermInput
	if err := decodeJSON(w, r, &input); err != nil {
		writeError(w, r, err)
		return
	}
	result, err := s.services.Terminology.Add(r.Context(), identity, r.PathValue("caseID"), input, meta(r))
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, result)
}

func (s *Server) listTerms(w http.ResponseWriter, r *http.Request) {
	identity, ok := principal(r.Context())
	if !ok {
		writeError(w, r, domain.ErrUnauthorized)
		return
	}
	result, err := s.services.Terminology.List(r.Context(), identity, r.PathValue("caseID"), requestID(r.Context()))
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": result})
}

func (s *Server) auditTrail(w http.ResponseWriter, r *http.Request) {
	identity, ok := principal(r.Context())
	if !ok {
		writeError(w, r, domain.ErrUnauthorized)
		return
	}
	result, err := s.services.Queries.AuditTrail(r.Context(), identity, r.PathValue("caseID"), requestID(r.Context()))
	if err != nil {
		writeError(w, r, err)
		return
	}
	if err := security.VerifyAuditChain(result); err != nil {
		s.logger.ErrorContext(r.Context(), "stored audit chain failed verification", "case_id", r.PathValue("caseID"), "error", err)
		writeError(w, r, domain.ErrUnavailable)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": result, "verified": true})
}

package httpapi

import (
	"net/http"
	"time"

	"github.com/11DingKing/20260826-legal-translation-go/internal/domain"
	"github.com/11DingKing/20260826-legal-translation-go/internal/service"
)

func (s *Server) assign(w http.ResponseWriter, r *http.Request) {
	identity, ok := principal(r.Context())
	if !ok {
		writeError(w, r, domain.ErrUnauthorized)
		return
	}
	var input service.AssignInput
	if err := decodeJSON(w, r, &input); err != nil {
		writeError(w, r, err)
		return
	}
	result, err := s.services.Assignments.Assign(r.Context(), identity, r.PathValue("caseID"), input, meta(r))
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, result)
}

func (s *Server) submitVersion(w http.ResponseWriter, r *http.Request) {
	identity, ok := principal(r.Context())
	if !ok {
		writeError(w, r, domain.ErrUnauthorized)
		return
	}
	var input service.SubmitVersionInput
	if err := decodeJSON(w, r, &input); err != nil {
		writeError(w, r, err)
		return
	}
	result, err := s.services.Translations.Submit(detachedWorkflowContext(r.Context()), identity, r.PathValue("documentID"), input, meta(r))
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, result)
}

func (s *Server) reviewVersion(w http.ResponseWriter, r *http.Request) {
	identity, ok := principal(r.Context())
	if !ok {
		writeError(w, r, domain.ErrUnauthorized)
		return
	}
	var input service.ReviewInput
	if err := decodeJSON(w, r, &input); err != nil {
		writeError(w, r, err)
		return
	}
	result, err := s.services.Reviews.Decide(detachedWorkflowContext(r.Context()), identity, r.PathValue("versionID"), input, meta(r))
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, result)
}

func (s *Server) confirmDelivery(w http.ResponseWriter, r *http.Request) {
	identity, ok := principal(r.Context())
	if !ok {
		writeError(w, r, domain.ErrUnauthorized)
		return
	}
	var input service.ConfirmDeliveryInput
	if err := decodeJSON(w, r, &input); err != nil {
		writeError(w, r, err)
		return
	}
	result, err := s.services.Delivery.Confirm(r.Context(), identity, r.PathValue("caseID"), input, meta(r))
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, result)
}

func (s *Server) archiveCase(w http.ResponseWriter, r *http.Request) {
	identity, ok := principal(r.Context())
	if !ok {
		writeError(w, r, domain.ErrUnauthorized)
		return
	}
	var input struct {
		RetentionUntil  time.Time `json:"retention_until"`
		ExpectedVersion int64     `json:"expected_version"`
	}
	if err := decodeJSON(w, r, &input); err != nil {
		writeError(w, r, err)
		return
	}
	result, err := s.services.Retention.Archive(r.Context(), identity, r.PathValue("caseID"), input.RetentionUntil, input.ExpectedVersion, meta(r))
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) destroyCase(w http.ResponseWriter, r *http.Request) {
	identity, ok := principal(r.Context())
	if !ok {
		writeError(w, r, domain.ErrUnauthorized)
		return
	}
	var input service.DestroyInput
	if err := decodeJSON(w, r, &input); err != nil {
		writeError(w, r, err)
		return
	}
	result, err := s.services.Retention.Destroy(r.Context(), identity, r.PathValue("caseID"), input, meta(r))
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, result)
}

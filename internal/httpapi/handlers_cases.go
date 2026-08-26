package httpapi

import (
	"net/http"
	"strconv"
	"time"

	"github.com/11DingKing/20260826-legal-translation-go/internal/domain"
	"github.com/11DingKing/20260826-legal-translation-go/internal/service"
)

func (s *Server) createCase(w http.ResponseWriter, r *http.Request) {
	identity, ok := principal(r.Context())
	if !ok {
		writeError(w, r, domain.ErrUnauthorized)
		return
	}
	var input service.CreateCaseInput
	if err := decodeJSON(w, r, &input); err != nil {
		writeError(w, r, err)
		return
	}
	result, err := s.services.Cases.Create(r.Context(), identity, input, meta(r))
	if err != nil {
		writeError(w, r, err)
		return
	}
	status := http.StatusCreated
	if result.Replayed {
		status = http.StatusOK
	}
	writeJSON(w, status, result)
}

func (s *Server) listCases(w http.ResponseWriter, r *http.Request) {
	identity, ok := principal(r.Context())
	if !ok {
		writeError(w, r, domain.ErrUnauthorized)
		return
	}
	filter := domain.CaseFilter{Status: domain.CaseStatus(r.URL.Query().Get("status")),
		CoordinatorID: r.URL.Query().Get("coordinator_id"), SortDescending: r.URL.Query().Get("sort") == "deadline_desc"}
	if raw := r.URL.Query().Get("limit"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil {
			writeError(w, r, &domain.FieldError{Field: "limit", Problem: "must be an integer"})
			return
		}
		filter.Limit = value
	}
	if raw := r.URL.Query().Get("offset"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil {
			writeError(w, r, &domain.FieldError{Field: "offset", Problem: "must be an integer"})
			return
		}
		filter.Offset = value
	}
	if raw := r.URL.Query().Get("deadline_before"); raw != "" {
		value, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			writeError(w, r, &domain.FieldError{Field: "deadline_before", Problem: "must be RFC3339"})
			return
		}
		filter.DeadlineBefore = &value
	}
	result, err := s.services.Queries.Cases(r.Context(), identity, filter)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) getCase(w http.ResponseWriter, r *http.Request) {
	identity, ok := principal(r.Context())
	if !ok {
		writeError(w, r, domain.ErrUnauthorized)
		return
	}
	result, err := s.services.Queries.Case(r.Context(), identity, r.PathValue("caseID"), requestID(r.Context()))
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) withdrawCase(w http.ResponseWriter, r *http.Request) {
	identity, ok := principal(r.Context())
	if !ok {
		writeError(w, r, domain.ErrUnauthorized)
		return
	}
	var input struct {
		ExpectedVersion int64  `json:"expected_version"`
		Reason          string `json:"reason"`
	}
	if err := decodeJSON(w, r, &input); err != nil {
		writeError(w, r, err)
		return
	}
	result, err := s.services.Cases.Withdraw(r.Context(), identity, r.PathValue("caseID"), input.ExpectedVersion, input.Reason, meta(r))
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

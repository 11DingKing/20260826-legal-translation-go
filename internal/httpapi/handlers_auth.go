package httpapi

import (
	"net/http"

	"github.com/11DingKing/20260826-legal-translation-go/internal/domain"
)

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := decodeJSON(w, r, &input); err != nil {
		writeError(w, r, err)
		return
	}
	result, err := s.services.Auth.Login(r.Context(), input.Email, input.Password, requestID(r.Context()))
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	identity, ok := principal(r.Context())
	if !ok {
		writeError(w, r, domain.ErrUnauthorized)
		return
	}
	if err := s.services.Auth.Logout(r.Context(), identity, requestID(r.Context())); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	identity, ok := principal(r.Context())
	if !ok {
		writeError(w, r, domain.ErrUnauthorized)
		return
	}
	writeJSON(w, http.StatusOK, identity)
}

func (s *Server) createUser(w http.ResponseWriter, r *http.Request) {
	identity, ok := principal(r.Context())
	if !ok {
		writeError(w, r, domain.ErrUnauthorized)
		return
	}
	var input struct {
		Email       string      `json:"email"`
		DisplayName string      `json:"display_name"`
		Role        domain.Role `json:"role"`
		Password    string      `json:"password"`
		Capacity    int         `json:"capacity"`
		Timezone    string      `json:"timezone"`
	}
	if err := decodeJSON(w, r, &input); err != nil {
		writeError(w, r, err)
		return
	}
	user, err := s.services.Auth.CreateUser(r.Context(), identity, domain.User{Email: input.Email,
		DisplayName: input.DisplayName, Role: input.Role, Capacity: input.Capacity, Timezone: input.Timezone},
		input.Password, requestID(r.Context()))
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, user)
}

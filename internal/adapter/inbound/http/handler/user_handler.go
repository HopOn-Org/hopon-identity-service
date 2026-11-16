package handler

import (
	"context"
	"hopon-identity-service/internal/adapter/inbound/http/middleware"
	"hopon-identity-service/internal/domain"
	"hopon-identity-service/internal/usecase/user"
	"net/http"
)

type UserProfileGetter interface {
	Execute(context.Context, string) (domain.User, error)
}
type UserProfileUpdater interface {
	Execute(context.Context, string, user.UpdateProfileInput) (domain.User, error)
}
type UserHandler struct {
	get    UserProfileGetter
	update UserProfileUpdater
}

func NewUserHandler(get UserProfileGetter, update UserProfileUpdater) *UserHandler {
	return &UserHandler{get: get, update: update}
}

func (h *UserHandler) GetProfile(w http.ResponseWriter, r *http.Request) {
	principal, ok := middleware.CurrentUser(r.Context())
	if !ok {
		profileError(w, domain.ErrUnauthorized)
		return
	}
	if h.get == nil {
		http.Error(w, "Profile service unavailable", http.StatusServiceUnavailable)
		return
	}
	profile, err := h.get.Execute(r.Context(), principal.KeycloakID)
	if err != nil {
		profileError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, userResponse(profile))
}

func (h *UserHandler) UpdateProfile(w http.ResponseWriter, r *http.Request) {
	principal, ok := middleware.CurrentUser(r.Context())
	if !ok {
		profileError(w, domain.ErrUnauthorized)
		return
	}
	if h.update == nil {
		http.Error(w, "Profile service unavailable", http.StatusServiceUnavailable)
		return
	}
	var body struct {
		FirstName string  `json:"first_name"`
		LastName  string  `json:"last_name"`
		Email     *string `json:"email"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	profile, err := h.update.Execute(r.Context(), principal.KeycloakID, user.UpdateProfileInput{FirstName: body.FirstName, LastName: body.LastName, Email: body.Email})
	if err != nil {
		profileError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, userResponse(profile))
}

func UserSample(w http.ResponseWriter, r *http.Request) {
	writeSampleResponse(w, "user")
}

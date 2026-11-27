package handler

import (
	"context"
	"hopon-identity-service/internal/adapter/inbound/http/middleware"
	"hopon-identity-service/internal/platform/security"
	"hopon-identity-service/internal/usecase/admin"
	"net/http"
	"strconv"
)

type AdminUsersLister interface {
	Execute(context.Context, int, int) ([]admin.User, error)
}
type AdminUserCreator interface {
	Execute(context.Context, admin.CreateInput) (admin.User, error)
}
type AdminUserUpdater interface {
	Execute(context.Context, string, string, admin.UpdateInput) (admin.User, error)
}
type AdminUserAuthorizer interface {
	Execute(context.Context, string, bool) error
}
type AdminUsersHandler struct {
	list       AdminUsersLister
	create     AdminUserCreator
	update     AdminUserUpdater
	authorizer AdminUserAuthorizer
}

func NewAdminUsersHandler(list AdminUsersLister, create AdminUserCreator, update AdminUserUpdater, authorizer AdminUserAuthorizer) *AdminUsersHandler {
	return &AdminUsersHandler{list: list, create: create, update: update, authorizer: authorizer}
}
func (h *AdminUsersHandler) authorize(w http.ResponseWriter, r *http.Request, write bool) (security.AuthenticatedUser, bool) {
	if h == nil || h.authorizer == nil || h.list == nil || h.create == nil || h.update == nil {
		http.Error(w, "Service Unavailable", http.StatusServiceUnavailable)
		return security.AuthenticatedUser{}, false
	}
	actor, ok := middleware.CurrentUser(r.Context())
	if !ok {
		http.Error(w, "Unauthorized", 401)
		return security.AuthenticatedUser{}, false
	}
	if err := h.authorizer.Execute(r.Context(), actor.KeycloakID, write); err != nil {
		profileError(w, err)
		return security.AuthenticatedUser{}, false
	}
	return actor, true
}

func (h *AdminUsersHandler) List(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.authorize(w, r, false); !ok {
		return
	}
	limit, offset := 50, 0
	var err error
	if r.URL.Query().Has("limit") {
		limit, err = strconv.Atoi(r.URL.Query().Get("limit"))
		if err != nil {
			http.Error(w, "Invalid limit", 400)
			return
		}
	}
	if r.URL.Query().Has("offset") {
		offset, err = strconv.Atoi(r.URL.Query().Get("offset"))
		if err != nil {
			http.Error(w, "Invalid offset", 400)
			return
		}
	}
	values, err := h.list.Execute(r.Context(), limit, offset)
	if err != nil {
		profileError(w, err)
		return
	}
	writeJSON(w, 200, values)
}

func (h *AdminUsersHandler) Create(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.authorize(w, r, true); !ok {
		return
	}
	var in admin.CreateInput
	if !readJSON(w, r, &in) {
		return
	}
	value, err := h.create.Execute(r.Context(), in)
	if err != nil {
		profileError(w, err)
		return
	}
	writeJSON(w, 201, value)
}

func (h *AdminUsersHandler) Update(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.authorize(w, r, true)
	if !ok {
		return
	}
	var in admin.UpdateInput
	if !readJSON(w, r, &in) {
		return
	}
	value, err := h.update.Execute(r.Context(), actor.KeycloakID, r.PathValue("keycloak_user_id"), in)
	if err != nil {
		profileError(w, err)
		return
	}
	writeJSON(w, 200, value)
}

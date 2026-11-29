package handler

import (
	"context"
	"hopon-identity-service/internal/adapter/inbound/http/middleware"
	"hopon-identity-service/internal/domain"
	"hopon-identity-service/internal/usecase/vehicle"
	"net/http"
	"strconv"
)

type RegisteredVehiclesLister interface {
	Execute(context.Context, string, domain.VerificationStatus, int, int) ([]vehicle.RegisteredVehicle, error)
}
type AdminVehiclesHandler struct{ list RegisteredVehiclesLister }

func NewAdminVehiclesHandler(list RegisteredVehiclesLister) *AdminVehiclesHandler {
	return &AdminVehiclesHandler{list}
}
func (h *AdminVehiclesHandler) List(w http.ResponseWriter, r *http.Request) {
	actor, ok := middleware.CurrentUser(r.Context())
	if !ok {
		profileError(w, domain.ErrUnauthorized)
		return
	}
	if h == nil || h.list == nil {
		http.Error(w, "Service Unavailable", 503)
		return
	}
	limit, offset := 20, 0
	var err error
	if r.URL.Query().Has("limit") {
		limit, err = strconv.Atoi(r.URL.Query().Get("limit"))
		if err != nil {
			profileError(w, domain.ErrInvalidInput)
			return
		}
	}
	if r.URL.Query().Has("offset") {
		offset, err = strconv.Atoi(r.URL.Query().Get("offset"))
		if err != nil {
			profileError(w, domain.ErrInvalidInput)
			return
		}
	}
	values, err := h.list.Execute(r.Context(), actor.KeycloakID, domain.VerificationStatus(r.URL.Query().Get("status")), limit, offset)
	if err != nil {
		profileError(w, err)
		return
	}
	if values == nil {
		values = []vehicle.RegisteredVehicle{}
	}
	writeJSON(w, 200, map[string]any{"vehicles": values, "limit": limit, "offset": offset})
}

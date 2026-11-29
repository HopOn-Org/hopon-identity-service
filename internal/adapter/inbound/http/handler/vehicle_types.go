package handler

import (
	"hopon-identity-service/internal/domain"
	"hopon-identity-service/internal/usecase/vehicle"
	"net/http"
	"strconv"
)

type VehicleTypesHandler struct{ service *vehicle.CatalogService }

func NewVehicleTypesHandler(service *vehicle.CatalogService) *VehicleTypesHandler {
	return &VehicleTypesHandler{service}
}
func (h *VehicleTypesHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if h == nil || h.service == nil {
		http.Error(w, "Service Unavailable", 503)
		return
	}
	if r.Method == http.MethodGet {
		values, err := h.service.List(r.Context())
		if err != nil {
			profileError(w, err)
			return
		}
		writeJSON(w, 200, values)
		return
	}
	var in vehicle.CatalogInput
	if !readJSON(w, r, &in) {
		return
	}
	var value vehicle.CatalogEntry
	var err error
	status := http.StatusCreated
	if r.Method == http.MethodPut {
		id, parseErr := strconv.Atoi(r.PathValue("vehicle_type_id"))
		if parseErr != nil || id < 1 {
			profileError(w, domain.ErrInvalidInput)
			return
		}
		value, err = h.service.Update(r.Context(), id, in)
		status = http.StatusOK
	} else {
		value, err = h.service.Create(r.Context(), in)
	}
	if err != nil {
		profileError(w, err)
		return
	}
	writeJSON(w, status, value)
}

// ValidateInternal is mounted behind the internal token middleware.
func (h *VehicleTypesHandler) ValidateInternal(w http.ResponseWriter, r *http.Request) {
	if h == nil || h.service == nil {
		internalError(w, http.StatusServiceUnavailable, "service_unavailable")
		return
	}
	var input struct {
		VehicleID   int    `json:"vehicle_id"`
		VehicleType string `json:"vehicle_type"`
	}
	if err := decodeInternalJSON(w, r, &input); err != nil {
		internalError(w, http.StatusBadRequest, "invalid_request")
		return
	}
	valid, err := h.service.Validate(r.Context(), input.VehicleID, input.VehicleType)
	if err != nil {
		internalError(w, http.StatusServiceUnavailable, "service_unavailable")
		return
	}
	writeInternalJSON(w, http.StatusOK, valid)
}

// ListInternal is protected by the separate app internal token middleware.
func (h *VehicleTypesHandler) ListInternal(w http.ResponseWriter, r *http.Request) {
	if h == nil || h.service == nil {
		internalError(w, http.StatusServiceUnavailable, "service_unavailable")
		return
	}
	entries, err := h.service.List(r.Context())
	if err != nil {
		internalError(w, http.StatusServiceUnavailable, "service_unavailable")
		return
	}
	types := make([]string, 0, len(entries))
	for _, entry := range entries {
		types = append(types, entry.Code)
	}
	writeInternalJSON(w, http.StatusOK, map[string]any{"types": types})
}

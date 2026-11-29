package handler

import (
	"errors"
	"github.com/google/uuid"
	"hopon-identity-service/internal/adapter/inbound/http/middleware"
	"hopon-identity-service/internal/domain"
	"hopon-identity-service/internal/platform/observability"
	"hopon-identity-service/internal/usecase/driver"
	"io"
	"net/http"
	"strconv"
	"time"
)

type DriverHandler struct{ service *driver.Service }

func NewDriverHandler(service *driver.Service) *DriverHandler {
	return &DriverHandler{service: service}
}
func (h *DriverHandler) subject(w http.ResponseWriter, r *http.Request, admin bool) (string, bool) {
	p, ok := middleware.CurrentUser(r.Context())
	if !ok {
		driverError(w, r, domain.ErrUnauthorized)
		return "", false
	}
	if admin {
		allowed := false
		for _, role := range p.RealmRoles {
			if role == "ADMIN" || role == "SUPER_ADMIN" {
				allowed = true
			}
		}
		if !allowed {
			driverError(w, r, domain.ErrForbidden)
			return "", false
		}
	}
	if h.service == nil {
		driverError(w, r, driver.ErrStorage)
		return "", false
	}
	return p.KeycloakID, true
}
func driverError(w http.ResponseWriter, r *http.Request, err error) {
	observability.LogError(r.Context(), "driver_request_failed", err)
	status, code := 503, "driver_service_unavailable"
	switch {
	case errors.Is(err, domain.ErrUnauthorized):
		status, code = 401, "unauthorized"
	case errors.Is(err, domain.ErrForbidden), errors.Is(err, domain.ErrAccountSuspended):
		status, code = 403, "forbidden"
	case errors.Is(err, domain.ErrNotFound):
		status, code = 404, "not_found"
	case errors.Is(err, domain.ErrInvalidInput):
		status, code = 400, "invalid_request"
	case errors.Is(err, domain.ErrAlreadyExists):
		status, code = 409, "already_exists"
	case errors.Is(err, driver.ErrIncomplete):
		status, code = 409, "application_incomplete"
	case errors.Is(err, driver.ErrDocumentTooLarge):
		status, code = 413, "document_too_large"
	}
	writeJSON(w, status, map[string]string{"error": code})
}
func validPathIDs(r *http.Request) bool {
	for _, key := range []string{"driver_id", "vehicle_id", "document_id"} {
		if v := r.PathValue(key); v != "" {
			if len(v) != 36 {
				return false
			}
			parsed, err := uuid.Parse(v)
			if err != nil {
				return false
			}
			r.SetPathValue(key, parsed.String())
		}
	}
	return true
}
func (h *DriverHandler) respond(w http.ResponseWriter, r *http.Request, a driver.Application, err error) {
	if err != nil {
		driverError(w, r, err)
		return
	}
	writeJSON(w, 200, a.Response(time.Now().UTC()))
}

func (h *DriverHandler) Self(w http.ResponseWriter, r *http.Request) {
	subject, ok := h.subject(w, r, false)
	if !ok {
		return
	}
	a, err := h.service.View(r.Context(), subject, "", false)
	h.respond(w, r, a, err)
}
func (h *DriverHandler) License(w http.ResponseWriter, r *http.Request) {
	subject, ok := h.subject(w, r, false)
	if !ok {
		return
	}
	var input driver.LicenseInput
	if !readJSON(w, r, &input) {
		return
	}
	a, err := h.service.SaveLicense(r.Context(), subject, input)
	h.respond(w, r, a, err)
}
func (h *DriverHandler) Vehicle(w http.ResponseWriter, r *http.Request) {
	subject, ok := h.subject(w, r, false)
	if !ok {
		return
	}
	if !validPathIDs(r) {
		driverError(w, r, domain.ErrInvalidInput)
		return
	}
	var input driver.VehicleInput
	if !readJSON(w, r, &input) {
		return
	}
	a, err := h.service.SaveVehicle(r.Context(), subject, r.PathValue("vehicle_id"), input)
	h.respond(w, r, a, err)
}
func (h *DriverHandler) Submit(w http.ResponseWriter, r *http.Request) {
	subject, ok := h.subject(w, r, false)
	if !ok {
		return
	}
	a, err := h.service.Submit(r.Context(), subject)
	h.respond(w, r, a, err)
}
func (h *DriverHandler) UploadDocument(w http.ResponseWriter, r *http.Request) {
	subject, ok := h.subject(w, r, false)
	if !ok {
		return
	}
	if !validPathIDs(r) {
		driverError(w, r, domain.ErrInvalidInput)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, driver.MaxDocumentBytes+(64<<10))
	err := r.ParseMultipartForm(driver.MaxDocumentBytes + (64 << 10))
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			driverError(w, r, driver.ErrDocumentTooLarge)
		} else {
			driverError(w, r, domain.ErrInvalidInput)
		}
		return
	}
	if len(r.MultipartForm.File) != 1 || len(r.MultipartForm.File["document"]) != 1 {
		driverError(w, r, domain.ErrInvalidInput)
		return
	}
	for key, values := range r.MultipartForm.Value {
		if (key != "document_type" && key != "expires_at") || len(values) != 1 {
			driverError(w, r, domain.ErrInvalidInput)
			return
		}
	}
	file, header, err := r.FormFile("document")
	if err != nil {
		driverError(w, r, domain.ErrInvalidInput)
		return
	}
	defer file.Close()
	if header.Size > driver.MaxDocumentBytes {
		driverError(w, r, driver.ErrDocumentTooLarge)
		return
	}
	data, err := io.ReadAll(io.LimitReader(file, driver.MaxDocumentBytes+1))
	if err != nil {
		driverError(w, r, domain.ErrInvalidInput)
		return
	}
	a, err := h.service.UploadDocument(r.Context(), subject, r.PathValue("vehicle_id"), r.FormValue("document_type"), r.FormValue("expires_at"), data)
	h.respond(w, r, a, err)
}
func (h *DriverHandler) Document(w http.ResponseWriter, r *http.Request) { h.readDocument(w, r, false) }
func (h *DriverHandler) AdminDocument(w http.ResponseWriter, r *http.Request) {
	h.readDocument(w, r, true)
}
func (h *DriverHandler) readDocument(w http.ResponseWriter, r *http.Request, admin bool) {
	subject, ok := h.subject(w, r, admin)
	if !ok {
		return
	}
	if !validPathIDs(r) {
		driverError(w, r, domain.ErrInvalidInput)
		return
	}
	data, mime, err := h.service.ReadDocument(r.Context(), subject, r.PathValue("driver_id"), r.PathValue("vehicle_id"), r.PathValue("document_id"), admin)
	if err != nil {
		driverError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Content-Disposition", `attachment; filename="document"`)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(200)
	_, _ = w.Write(data)
}
func (h *DriverHandler) Eligibility(w http.ResponseWriter, r *http.Request) {
	subject, ok := h.subject(w, r, false)
	if !ok {
		return
	}
	h.eligibility(w, r, subject, false)
}
func (h *DriverHandler) InternalEligibility(w http.ResponseWriter, r *http.Request) {
	if h.service == nil {
		driverError(w, r, driver.ErrStorage)
		return
	}
	h.eligibility(w, r, "", true)
}
func (h *DriverHandler) eligibility(w http.ResponseWriter, r *http.Request, subject string, internal bool) {
	if !validPathIDs(r) {
		driverError(w, r, domain.ErrInvalidInput)
		return
	}
	vehicleID := r.URL.Query().Get("vehicle_id")
	if vehicleID != "" {
		parsed, err := uuid.Parse(vehicleID)
		if err != nil {
			driverError(w, r, domain.ErrInvalidInput)
			return
		}
		vehicleID = parsed.String()
	}
	a, err := h.service.View(r.Context(), subject, r.PathValue("driver_id"), internal)
	if err != nil {
		driverError(w, r, err)
		return
	}
	if vehicleID != "" {
		found := false
		for _, v := range a.Vehicles {
			if v.Vehicle.ID == vehicleID {
				found = true
			}
		}
		if !found {
			driverError(w, r, domain.ErrNotFound)
			return
		}
	}
	writeJSON(w, 200, a.Eligibility(time.Now().UTC(), vehicleID))
}
func (h *DriverHandler) AdminDetail(w http.ResponseWriter, r *http.Request) {
	subject, ok := h.subject(w, r, true)
	if !ok {
		return
	}
	if !validPathIDs(r) {
		driverError(w, r, domain.ErrInvalidInput)
		return
	}
	a, err := h.service.View(r.Context(), subject, r.PathValue("driver_id"), true)
	h.respond(w, r, a, err)
}
func (h *DriverHandler) AdminList(w http.ResponseWriter, r *http.Request) {
	subject, ok := h.subject(w, r, true)
	if !ok {
		return
	}
	limit, offset := 20, 0
	var err error
	if v := r.URL.Query().Get("limit"); v != "" {
		limit, err = strconv.Atoi(v)
		if err != nil {
			driverError(w, r, domain.ErrInvalidInput)
			return
		}
	}
	if v := r.URL.Query().Get("offset"); v != "" {
		offset, err = strconv.Atoi(v)
		if err != nil {
			driverError(w, r, domain.ErrInvalidInput)
			return
		}
	}
	status := domain.VerificationStatus(r.URL.Query().Get("status"))
	values, err := h.service.List(r.Context(), subject, status, limit, offset)
	if err != nil {
		driverError(w, r, err)
		return
	}
	result := []map[string]any{}
	for _, v := range values {
		entry := driver.DriverResponse(v.DriverProfile)
		entry["first_name"] = v.FirstName
		entry["last_name"] = v.LastName
		result = append(result, entry)
	}
	writeJSON(w, 200, map[string]any{"drivers": result, "limit": limit, "offset": offset})
}
func (h *DriverHandler) AdminReview(w http.ResponseWriter, r *http.Request) {
	subject, ok := h.subject(w, r, true)
	if !ok {
		return
	}
	if !validPathIDs(r) {
		driverError(w, r, domain.ErrInvalidInput)
		return
	}
	var input driver.ReviewInput
	if !readJSON(w, r, &input) {
		return
	}
	kind := "driver"
	vehicle, doc := r.PathValue("vehicle_id"), r.PathValue("document_id")
	if vehicle != "" {
		kind = "vehicle"
	}
	if doc != "" {
		kind = "driver_document"
		if vehicle != "" {
			kind = "vehicle_document"
		}
	}
	a, err := h.service.Review(r.Context(), subject, r.PathValue("driver_id"), vehicle, doc, kind, input)
	h.respond(w, r, a, err)
}

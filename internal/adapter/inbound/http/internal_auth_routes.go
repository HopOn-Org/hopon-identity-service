package http

import (
	"hopon-identity-service/internal/adapter/inbound/http/handler"
	"net/http"
)

type InternalDriverEndpoints struct {
	VehicleTypes *handler.VehicleTypesHandler
	Auth         *handler.InternalAuthHandler
	Workflow     *handler.DriverHandler
}

func RegisterInternalAuthRoutes(mux *http.ServeMux, h *handler.InternalAuthHandler, authenticate func(http.Handler) http.Handler, drivers ...InternalDriverEndpoints) {
	internal := http.NewServeMux()
	var driver InternalDriverEndpoints
	if len(drivers) > 0 {
		driver = drivers[0]
	}
	if driver.VehicleTypes != nil {
		internal.HandleFunc("POST /internal/vehicle-types/validate", driver.VehicleTypes.ValidateInternal)
	}
	if h != nil {
		internal.HandleFunc("POST /internal/auth/otp/request", handler.DispatchInternalOTP(h, driver.Auth, false))
		internal.HandleFunc("POST /internal/auth/otp/verify", handler.DispatchInternalOTP(h, driver.Auth, true))
		internal.HandleFunc("POST /internal/auth/passenger/register", h.RegisterPassenger)
	}
	if driver.Auth != nil {
		internal.HandleFunc("POST /internal/auth/driver/register", driver.Auth.RegisterDriver)
	}
	if driver.Workflow != nil {
		internal.HandleFunc("GET /internal/drivers/{driver_id}/eligibility", driver.Workflow.InternalEligibility)
	}
	if authenticate == nil {
		mux.HandleFunc("/internal/", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
		})
		return
	}
	mux.Handle("/internal/", authenticate(internal))
}

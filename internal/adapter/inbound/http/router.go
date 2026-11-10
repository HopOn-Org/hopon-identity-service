package http

import (
	"net/http"

	"hopon-identity-service/internal/adapter/inbound/http/handler"
)

func NewRouter() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/health", handler.Health)
	mux.HandleFunc("GET /api/users/sample", handler.UserSample)
	mux.HandleFunc("GET /api/passengers/sample", handler.PassengerSample)
	mux.HandleFunc("GET /api/drivers/sample", handler.DriverSample)
	mux.HandleFunc("GET /api/phone-verifications/sample", handler.PhoneSample)
	mux.HandleFunc("GET /api/vehicles/sample", handler.VehicleSample)

	return mux
}

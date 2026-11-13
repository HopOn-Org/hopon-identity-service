package http

import (
	"net/http"

	"hopon-identity-service/internal/adapter/inbound/http/handler"
	"hopon-identity-service/internal/adapter/inbound/http/middleware"
	"hopon-identity-service/internal/platform/security"
)

func NewRouter() http.Handler {
	mux := http.NewServeMux()
	authenticate := middleware.Authentication(security.NewJWTValidator())

	mux.HandleFunc("GET /api/health", handler.Health)
	mux.HandleFunc("GET /api/ready", handler.Ready)

	mux.Handle(
		"GET /api/users/sample",
		authenticate(http.HandlerFunc(handler.UserSample)),
	)

	mux.Handle(
		"GET /api/passengers/sample",
		authenticate(middleware.RequireRole("PASSENGER")(http.HandlerFunc(handler.PassengerSample))),
	)

	mux.Handle(
		"GET /api/drivers/sample",
		authenticate(middleware.RequireRole("DRIVER")(http.HandlerFunc(handler.DriverSample))),
	)

	mux.Handle(
		"GET /api/phone-verifications/sample",
		authenticate(http.HandlerFunc(handler.PhoneSample)),
	)

	mux.Handle(
		"GET /api/vehicles/sample",
		authenticate(middleware.RequireRole("DRIVER")(http.HandlerFunc(handler.VehicleSample))),
	)

	return mux
}

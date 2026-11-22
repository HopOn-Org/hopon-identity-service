package http

import (
	"net/http"

	"hopon-identity-service/internal/adapter/inbound/http/handler"
	"hopon-identity-service/internal/adapter/inbound/http/middleware"
	"hopon-identity-service/internal/platform/security"
)

type Dependencies struct {
	TokenValidator       middleware.TokenValidator
	Users                *handler.UserHandler
	Passengers           *handler.PassengerHandler
	InternalAuth         *handler.InternalAuthHandler
	InternalAuthenticate func(http.Handler) http.Handler
}

func NewRouter(dependencies ...Dependencies) http.Handler {
	mux := http.NewServeMux()
	deps := Dependencies{}
	if len(dependencies) > 0 {
		deps = dependencies[0]
	}
	if deps.TokenValidator == nil {
		deps.TokenValidator = security.NewJWTValidator()
	}
	if deps.Users == nil {
		deps.Users = handler.NewUserHandler(nil, nil)
	}
	if deps.Passengers == nil {
		deps.Passengers = handler.NewPassengerHandler(nil, nil)
	}
	authenticate := middleware.Authentication(deps.TokenValidator)
	if deps.InternalAuth != nil {
		RegisterInternalAuthRoutes(mux, deps.InternalAuth, deps.InternalAuthenticate)
	}
	mux.Handle("GET /api/v1/users/me", authenticate(http.HandlerFunc(deps.Users.GetProfile)))
	mux.Handle("PUT /api/v1/users/me", authenticate(http.HandlerFunc(deps.Users.UpdateProfile)))
	mux.Handle("PUT /api/v1/users/me/photo", authenticate(http.HandlerFunc(deps.Users.UploadPhoto)))
	mux.Handle("DELETE /api/v1/users/me/photo", authenticate(http.HandlerFunc(deps.Users.RemovePhoto)))
	mux.Handle("GET /api/v1/passengers/me", authenticate(middleware.RequireRole("PASSENGER")(http.HandlerFunc(deps.Passengers.GetProfile))))
	mux.HandleFunc("POST /api/v1/passengers/register", deps.Passengers.Register)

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

	return middleware.RequestLogging(mux)
}

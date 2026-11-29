package http

import (
	"net/http"

	"hopon-identity-service/internal/adapter/inbound/http/handler"
	"hopon-identity-service/internal/adapter/inbound/http/middleware"
	"hopon-identity-service/internal/platform/security"
)

type Dependencies struct {
	AdminVehicles           *handler.AdminVehiclesHandler
	AppInternalAuthenticate func(http.Handler) http.Handler
	VehicleTypes            *handler.VehicleTypesHandler
	AdminUsers              *handler.AdminUsersHandler
	Drivers                 *handler.DriverHandler
	DriverAuth              *handler.InternalAuthHandler
	TokenValidator          middleware.TokenValidator
	Users                   *handler.UserHandler
	Passengers              *handler.PassengerHandler
	InternalAuth            *handler.InternalAuthHandler
	InternalAuthenticate    func(http.Handler) http.Handler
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
	if deps.Drivers == nil {
		deps.Drivers = handler.NewDriverHandler(nil)
	}

	appTypes := http.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "Unauthorized", http.StatusUnauthorized) }))
	if deps.AppInternalAuthenticate != nil {
		appTypes = deps.AppInternalAuthenticate(http.HandlerFunc(deps.VehicleTypes.ListInternal))
	}
	mux.Handle("GET /internal/vehicle-types", appTypes)

	authenticate := middleware.Authentication(deps.TokenValidator)
	mux.Handle("GET /api/v1/admin/vehicles", authenticate(middleware.RequireAnyRole("ADMIN", "SUPER_ADMIN")(http.HandlerFunc(deps.AdminVehicles.List))))
	for _, pattern := range []string{"GET /api/v1/admin/vehicle-types", "POST /api/v1/admin/vehicle-types", "PUT /api/v1/admin/vehicle-types/{vehicle_type_id}"} {
		mux.Handle(pattern, authenticate(middleware.RequireAnyRole("ADMIN", "SUPER_ADMIN")(deps.VehicleTypes)))
	}

	mux.Handle("GET /api/v1/admin/users", authenticate(middleware.RequireAnyRole("ADMIN", "SUPER_ADMIN")(http.HandlerFunc(deps.AdminUsers.List))))
	mux.Handle("POST /api/v1/admin/users", authenticate(middleware.RequireRole("SUPER_ADMIN")(http.HandlerFunc(deps.AdminUsers.Create))))
	mux.Handle("PUT /api/v1/admin/users/{keycloak_user_id}", authenticate(middleware.RequireRole("SUPER_ADMIN")(http.HandlerFunc(deps.AdminUsers.Update))))

	if deps.InternalAuth != nil || deps.VehicleTypes != nil {
		RegisterInternalAuthRoutes(mux, deps.InternalAuth, deps.InternalAuthenticate, InternalDriverEndpoints{Auth: deps.DriverAuth, Workflow: deps.Drivers, VehicleTypes: deps.VehicleTypes})
	}

	mux.Handle("GET /api/v1/users/me", authenticate(http.HandlerFunc(deps.Users.GetProfile)))
	mux.Handle("PUT /api/v1/users/me", authenticate(http.HandlerFunc(deps.Users.UpdateProfile)))
	mux.Handle("PUT /api/v1/users/me/photo", authenticate(http.HandlerFunc(deps.Users.UploadPhoto)))
	mux.Handle("DELETE /api/v1/users/me/photo", authenticate(http.HandlerFunc(deps.Users.RemovePhoto)))
	mux.Handle("GET /api/v1/passengers/me", authenticate(middleware.RequireRole("PASSENGER")(http.HandlerFunc(deps.Passengers.GetProfile))))
	mux.HandleFunc("POST /api/v1/passengers/register", deps.Passengers.Register)

	for pattern, fn := range map[string]http.HandlerFunc{
		"GET /api/v1/drivers/me":                                                       deps.Drivers.Self,
		"PUT /api/v1/drivers/me/license":                                               deps.Drivers.License,
		"POST /api/v1/drivers/me/vehicles":                                             deps.Drivers.Vehicle,
		"PUT /api/v1/drivers/me/vehicles/{vehicle_id}":                                 deps.Drivers.Vehicle,
		"POST /api/v1/drivers/me/documents":                                            deps.Drivers.UploadDocument,
		"POST /api/v1/drivers/me/vehicles/{vehicle_id}/documents":                      deps.Drivers.UploadDocument,
		"GET /api/v1/drivers/me/documents/{document_id}/content":                       deps.Drivers.Document,
		"GET /api/v1/drivers/me/vehicles/{vehicle_id}/documents/{document_id}/content": deps.Drivers.Document,
		"POST /api/v1/drivers/me/submit":                                               deps.Drivers.Submit,
		"GET /api/v1/drivers/me/eligibility":                                           deps.Drivers.Eligibility,
	} {
		mux.Handle(pattern, authenticate(fn))
	}

	for pattern, fn := range map[string]http.HandlerFunc{
		"GET /api/v1/admin/drivers":                                                                   deps.Drivers.AdminList,
		"GET /api/v1/admin/drivers/{driver_id}":                                                       deps.Drivers.AdminDetail,
		"POST /api/v1/admin/drivers/{driver_id}/review":                                               deps.Drivers.AdminReview,
		"POST /api/v1/admin/drivers/{driver_id}/documents/{document_id}/review":                       deps.Drivers.AdminReview,
		"POST /api/v1/admin/drivers/{driver_id}/vehicles/{vehicle_id}/review":                         deps.Drivers.AdminReview,
		"POST /api/v1/admin/drivers/{driver_id}/vehicles/{vehicle_id}/documents/{document_id}/review": deps.Drivers.AdminReview,
		"GET /api/v1/admin/drivers/{driver_id}/documents/{document_id}/content":                       deps.Drivers.AdminDocument,
		"GET /api/v1/admin/drivers/{driver_id}/vehicles/{vehicle_id}/documents/{document_id}/content": deps.Drivers.AdminDocument,
	} {
		mux.Handle(pattern, authenticate(middleware.RequireAnyRole("ADMIN", "SUPER_ADMIN")(fn)))
	}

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

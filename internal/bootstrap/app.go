package bootstrap

import (
	"context"
	"fmt"
	"net/http"

	apphttp "hopon-identity-service/internal/adapter/inbound/http"
	"hopon-identity-service/internal/adapter/inbound/http/handler"
	"hopon-identity-service/internal/adapter/outbound/gcs"
	"hopon-identity-service/internal/adapter/outbound/keycloak"
	"hopon-identity-service/internal/adapter/outbound/postgres"
	"hopon-identity-service/internal/platform/config"
	"hopon-identity-service/internal/platform/database"
	"hopon-identity-service/internal/platform/security"
	"hopon-identity-service/internal/usecase/admin"
	"hopon-identity-service/internal/usecase/driver"
	"hopon-identity-service/internal/usecase/passenger"
	"hopon-identity-service/internal/usecase/phoneverification"
	"hopon-identity-service/internal/usecase/user"
	"hopon-identity-service/internal/usecase/vehicle"

	"github.com/jackc/pgx/v5/pgxpool"
)

type App struct {
	http.Handler
	db        *pgxpool.Pool
	photos    *gcs.PhotoStorage
	documents *gcs.PhotoStorage
}

func NewApp(ctx context.Context, cfg config.Config) (*App, error) {
	pool, err := database.NewPostgres(ctx, cfg.Database)
	if err != nil {
		return nil, fmt.Errorf("initialize database: %w", err)
	}

	var appAuthenticate func(http.Handler) http.Handler
	if cfg.AppInternalToken != "" {
		auth, authErr := security.NewAppInternalAuthenticator(cfg.AppInternalToken)
		if authErr != nil {
			pool.Close()
			return nil, fmt.Errorf("initialize app internal authentication: %w", authErr)
		}
		appAuthenticate = auth.Middleware
	}
	users := postgres.NewUserRepository(pool)
	passengers := postgres.NewPassengerRepository(pool)
	var registration handler.PassengerRegistrar
	var otp handler.RegistrationOTPVerifier
	var internalAuth *InternalAuthComponents
	var internalDeps InternalAuthDependencies
	var adminUsers *handler.AdminUsersHandler
	var identities *keycloak.AdminClient
	if cfg.Keycloak.ClientSecret != "" {
		identities, err = keycloak.NewAdminClient(keycloak.Config{BaseURL: cfg.Keycloak.BaseURL, Realm: cfg.Keycloak.Realm, ClientSecret: cfg.Keycloak.ClientSecret})
		if err != nil {
			pool.Close()
			return nil, fmt.Errorf("initialize admin identity provider: %w", err)
		}
		adminRepository := postgres.NewAdminUserRepository(pool)
		adminUsers = handler.NewAdminUsersHandler(
			admin.NewListUsers(identities),
			admin.NewCreateUser(identities, adminRepository),
			admin.NewUpdateUser(identities, adminRepository),
			admin.NewAuthorize(identities),
		)
	}
	if cfg.Keycloak.ClientSecret != "" && cfg.OTPVerifierSecret != "" {
		matcher, err := security.NewOTPVerifier(cfg.OTPVerifierSecret)
		if err != nil {
			pool.Close()
			return nil, err
		}
		otp = phoneverification.NewVerifyOTP(postgres.NewPhoneVerificationStore(pool), matcher)
		registration = passenger.NewRegister(postgres.NewPassengerRegistrationStore(pool), identities)
		internalDeps = InternalAuthDependencies{Pool: pool, InternalToken: cfg.InternalToken, LogOTPCodes: cfg.LogOTPCodes, RequestOTP: phoneverification.NewRequestOTP(postgres.NewPhoneVerificationRepository(pool), matcher, matcher), OTPMatcher: matcher, Register: registration, Identities: identities}
		internalDeps.DriverRegister = driver.NewRegister(postgres.NewDriverRegistrationStore(pool), identities)
	}
	var photos *gcs.PhotoStorage
	var photoUploader handler.UserPhotoUploader
	var photoRemover handler.UserPhotoRemover
	if cfg.GCSBucketName != "" {
		photos, err = gcs.NewPhotoStorage(ctx, cfg.GCSBucketName)
		if err != nil {
			pool.Close()
			return nil, err
		}
		photoUploader = user.NewUploadPhoto(users, photos)
		photoRemover = user.NewRemovePhoto(users, photos)
	}
	deps := apphttp.Dependencies{Users: handler.NewUserHandler(user.NewGetProfile(users), user.NewUpdateProfile(users, users), photoUploader).WithPhotoRemover(photoRemover), Passengers: handler.NewPassengerHandler(registration, passenger.NewGetProfile(users, passengers), otp)}
	var documents driver.DocumentStorage
	deps.AdminUsers = adminUsers
	deps.AdminVehicles = handler.NewAdminVehiclesHandler(vehicle.NewListRegistered(postgres.NewVehicleRepository(pool)))
	deps.AppInternalAuthenticate = appAuthenticate
	deps.VehicleTypes = handler.NewVehicleTypesHandler(vehicle.NewCatalogService(postgres.NewVehicleCatalogRepository(pool)))
	documentClient := photos
	if cfg.GCSDocumentBucketName != "" && cfg.GCSDocumentBucketName != cfg.GCSBucketName {
		documentClient, err = gcs.NewPhotoStorage(ctx, cfg.GCSDocumentBucketName)
		if err != nil {
			if photos != nil {
				photos.Close()
			}
			pool.Close()
			return nil, err
		}
	}
	if documentClient != nil {
		documents = documentClient
	}
	deps.Drivers = handler.NewDriverHandler(driver.NewService(postgres.NewDriverWorkflowStore(pool), documents))
	if cfg.InternalToken != "" {
		internalAuth, err = BuildInternalAuth(internalDeps)
		if err != nil {
			pool.Close()
			if documentClient != nil && documentClient != photos {
				documentClient.Close()
			}
			if photos != nil {
				photos.Close()
			}
			return nil, fmt.Errorf("initialize internal authentication: %w", err)
		}
		deps.InternalAuth, deps.InternalAuthenticate = internalAuth.Handler, internalAuth.Middleware
		deps.DriverAuth = internalAuth.DriverHandler
	}
	return &App{
		Handler:   apphttp.NewRouter(deps),
		db:        pool,
		photos:    photos,
		documents: documentClient,
	}, nil
}

// Close releases the database and GCS clients owned by the application.
func (a *App) Close() {
	if a.documents != nil && a.documents != a.photos {
		a.documents.Close()
	}
	if a.photos != nil {
		a.photos.Close()
	}
	a.db.Close()
}

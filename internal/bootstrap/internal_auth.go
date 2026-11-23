package bootstrap

import (
	"context"
	"errors"
	"math"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"hopon-identity-service/internal/adapter/inbound/http/handler"
	"hopon-identity-service/internal/adapter/outbound/keycloak"
	"hopon-identity-service/internal/adapter/outbound/postgres"
	"hopon-identity-service/internal/domain"
	"hopon-identity-service/internal/platform/observability"
	"hopon-identity-service/internal/platform/security"
	"hopon-identity-service/internal/usecase/driver"
	"hopon-identity-service/internal/usecase/passenger"
	"hopon-identity-service/internal/usecase/phoneverification"
)

type InternalOTPSender interface {
	SendOTP(context.Context, string, string) error
}

type InternalIdentityProvider interface {
	SyncPassengerProfile(context.Context, domain.User) error
	GetUserByID(context.Context, string) (domain.Identity, error)
	AssignRealmRole(context.Context, string, domain.IdentityRole) error
}

type InternalAuthDependencies struct {
	DriverRegister *driver.Register
	Pool           *pgxpool.Pool
	InternalToken  string
	LogOTPCodes    bool
	RequestOTP     *phoneverification.RequestOTP
	OTPMatcher     phoneverification.OTPMatcher
	Register       handler.PassengerRegistrar
	Identities     InternalIdentityProvider
	// Reserved for future delivery. OTP requests currently store only; never invoked.
	Sender InternalOTPSender
}

type InternalAuthComponents struct {
	DriverHandler *handler.InternalAuthHandler
	Handler       *handler.InternalAuthHandler
	Middleware    func(http.Handler) http.Handler
}

func BuildInternalAuth(deps InternalAuthDependencies) (*InternalAuthComponents, error) {
	if deps.Pool == nil || deps.RequestOTP == nil || deps.OTPMatcher == nil || deps.Register == nil || deps.Identities == nil {
		return nil, errors.New("internal auth requires database, OTP and Keycloak registration dependencies")
	}
	if deps.Pool.Config().MaxConns < 2 {
		return nil, errors.New("internal auth requires at least two database pool connections")
	}
	authenticator, err := security.NewInternalAuthenticator(deps.InternalToken)
	if err != nil {
		return nil, err
	}
	users := postgres.NewUserRepository(deps.Pool)
	passengers := postgres.NewPassengerRepository(deps.Pool)
	resolve := func(ctx context.Context, phone string) (string, bool, error) {
		account, err := users.GetByVerifiedPhone(ctx, phone)
		if errors.Is(err, domain.ErrNotFound) {
			return "", false, nil
		}
		if err != nil {
			return "", false, err
		}
		if !account.IsActive() {
			return "", false, domain.ErrAccountSuspended
		}
		// Check the linked identity even if this user still needs a passenger profile.
		identity, err := deps.Identities.GetUserByID(ctx, account.KeycloakUserID)
		if err != nil {
			var apiErr *keycloak.APIError
			if errors.As(err, &apiErr) && apiErr.StatusCode == 404 {
				return "", false, domain.ErrForbidden
			}
			return "", false, err
		}
		if !identity.Enabled || identity.ID != account.KeycloakUserID {
			return "", false, domain.ErrForbidden
		}
		profile, err := passengers.GetByUserID(ctx, account.ID)
		if errors.Is(err, domain.ErrNotFound) {
			return "", false, nil
		}
		if err != nil {
			return "", false, err
		}
		if !profile.CanRequestRide() {
			return "", false, domain.ErrForbidden
		}
		// Repair profiles provisioned before Keycloak profile synchronization existed.
		if err := deps.Identities.SyncPassengerProfile(ctx, account); err != nil {
			return "", false, domain.AtStage("keycloak_profile_sync", err)
		}
		// Also repairs a previous successful DB commit followed by failed role mapping.
		if err := deps.Identities.AssignRealmRole(ctx, identity.ID, domain.IdentityRolePassenger); err != nil {
			return "", false, domain.AtStage("keycloak_role_assignment", err)
		}
		return identity.ID, true, nil
	}
	operations := handler.InternalAuthOperations{
		RequestOTP: func(ctx context.Context, phone string) (string, int, error) {
			issued, err := deps.RequestOTP.Execute(ctx, phone)
			if err != nil {
				return "", 0, err
			}
			// SMS remains disabled. Code logging is enabled only by explicit config.
			expires := int(math.Ceil(time.Until(issued.ExpiresAt).Seconds()))
			if expires <= 0 {
				return "", 0, domain.ErrOTPExpired
			}
			observability.LogOTPStored(ctx, issued.SessionID, issued.Code, issued.ExpiresAt, issued.MaxAttempts, deps.LogOTPCodes)
			return issued.SessionID, expires, nil
		},
		VerifyOTP: func(ctx context.Context, sessionID, code string) (handler.InternalVerification, error) {
			var result handler.InternalVerification
			var validationErr error
			err := postgres.WithTransaction(ctx, deps.Pool, func(db postgres.DBTX) error {
				tx, ok := db.(postgres.RegistrationDB)
				if !ok {
					return errors.New("verification requires a transaction")
				}
				// Execute uses one-time verification, not the public registration-resume path.
				verified, err := phoneverification.NewVerifyOTP(postgres.NewPhoneVerificationStore(tx), deps.OTPMatcher).Execute(ctx, phoneverification.VerifyInput{SessionID: sessionID, Code: code})
				if err != nil {
					if errors.Is(err, domain.ErrOTPInvalid) || errors.Is(err, domain.ErrOTPExpired) || errors.Is(err, domain.ErrOTPAttemptsExceeded) || errors.Is(err, domain.ErrOTPAlreadyUsed) {
						validationErr = err
						return nil
					}
					return err
				}
				id, found, err := resolve(ctx, verified.PhoneNumber)
				if err != nil {
					return err
				}
				if found {
					result.KeycloakID = id
					return nil
				}
				proof, err := postgres.NewRegistrationProofRepository(tx).Issue(ctx, verified)
				if err != nil {
					return err
				}
				result.RegistrationProof = proof
				return nil
			})
			if err != nil {
				return handler.InternalVerification{}, err
			}
			if validationErr != nil {
				return handler.InternalVerification{}, validationErr
			}
			return result, nil
		},
		RegisterPassenger: func(ctx context.Context, verified passenger.VerifiedPhoneIdentity, first, last string, email *string) (string, error) {
			// Eligibility can change between OTP verification and proof redemption.
			if id, found, err := resolve(ctx, verified.PhoneNumber); err != nil {
				return "", err
			} else if found {
				return id, nil
			}
			result, err := deps.Register.Execute(ctx, passenger.RegisterInput{VerifiedPhone: verified, FirstName: first, LastName: last, Email: email})
			if err != nil {
				return "", err
			}
			return result.User.KeycloakUserID, nil
		},
	}
	h, err := handler.NewInternalAuthHandler(operations, postgres.NewRegistrationProofRepository(deps.Pool))
	if err != nil {
		return nil, err
	}
	var driverHandler *handler.InternalAuthHandler
	if deps.DriverRegister != nil {
		driverHandler, err = buildDriverAuth(deps)
		if err != nil {
			return nil, err
		}
	}
	return &InternalAuthComponents{Handler: h, DriverHandler: driverHandler, Middleware: authenticator.Middleware}, nil
}

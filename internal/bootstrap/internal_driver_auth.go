package bootstrap

import (
	"context"
	"errors"
	"hopon-identity-service/internal/adapter/inbound/http/handler"
	"hopon-identity-service/internal/adapter/outbound/keycloak"
	"hopon-identity-service/internal/adapter/outbound/postgres"
	"hopon-identity-service/internal/domain"
	"hopon-identity-service/internal/platform/observability"
	"hopon-identity-service/internal/usecase/driver"
	"hopon-identity-service/internal/usecase/passenger"
	"hopon-identity-service/internal/usecase/phoneverification"
	"math"
	"time"
)

func buildDriverAuth(deps InternalAuthDependencies) (*handler.InternalAuthHandler, error) {
	users, drivers := postgres.NewUserRepository(deps.Pool), postgres.NewDriverRepository(deps.Pool)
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
		identity, err := deps.Identities.GetUserByID(ctx, account.KeycloakUserID)
		if err != nil {
			var upstream *keycloak.APIError
			if errors.As(err, &upstream) && upstream.StatusCode == 404 {
				return "", false, domain.ErrForbidden
			}
			return "", false, domain.AtStage("driver_login_identity", err)
		}
		if !identity.Enabled || identity.ID != account.KeycloakUserID {
			return "", false, domain.ErrForbidden
		}
		_, err = drivers.GetByUserID(ctx, account.ID)
		if errors.Is(err, domain.ErrNotFound) {
			return "", false, nil
		}
		if err != nil {
			return "", false, err
		}
		// All onboarding/review states can authenticate. Account suspension still blocks login.
		if err := deps.Identities.AssignRealmRole(ctx, identity.ID, domain.IdentityRoleDriver); err != nil {
			return "", false, domain.AtStage("driver_login_role", err)
		}
		return identity.ID, true, nil
	}
	operations := handler.InternalAuthOperations{
		RequestOTP: func(ctx context.Context, phone string) (string, int, error) {
			issued, err := deps.RequestOTP.ExecuteForPurpose(ctx, phone, domain.PhoneVerificationDriverRegistration)
			if err != nil {
				return "", 0, err
			}
			observability.LogOTPStored(ctx, issued.SessionID, issued.Code, issued.ExpiresAt, issued.MaxAttempts, deps.LogOTPCodes)
			return issued.SessionID, int(math.Ceil(time.Until(issued.ExpiresAt).Seconds())), nil
		},
		VerifyOTP: func(ctx context.Context, session, code string) (handler.InternalVerification, error) {
			var result handler.InternalVerification
			var validationErr error
			err := postgres.WithTransaction(ctx, deps.Pool, func(db postgres.DBTX) error {
				tx, ok := db.(postgres.RegistrationDB)
				if !ok {
					return errors.New("driver verification requires transaction")
				}
				verified, err := phoneverification.NewDriverVerifyOTP(postgres.NewPhoneVerificationStore(tx), deps.OTPMatcher).Execute(ctx, phoneverification.VerifyInput{SessionID: session, Code: code})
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
				result.RegistrationProof, err = postgres.NewDriverRegistrationProofRepository(tx).Issue(ctx, verified)
				return err
			})
			if err != nil {
				return result, err
			}
			return result, validationErr
		},
		RegisterPassenger: func(ctx context.Context, verified passenger.VerifiedPhoneIdentity, first, last string, email *string) (string, error) {
			// Always complete idempotent profile/role synchronization on proof retry;
			// an existing local profile may come from a partial previous attempt.
			result, err := deps.DriverRegister.Execute(ctx, driver.RegisterInput{VerifiedPhone: verified, FirstName: first, LastName: last, Email: email})
			return result.User.KeycloakUserID, err
		},
	}
	return handler.NewInternalDriverAuthHandler(operations, postgres.NewDriverRegistrationProofRepository(deps.Pool))
}

package passenger

import (
	"context"
	"errors"
	"fmt"
	"hopon-identity-service/internal/domain"
	"regexp"
	"time"
)

type RegisterInput struct {
	VerifiedPhone       VerifiedPhoneIdentity `json:"-"`
	FirstName, LastName string
	Email               *string
}

type Registration struct {
	User              domain.User
	Passenger         domain.PassengerProfile
	AlreadyRegistered bool
}

type Register struct {
	store      RegistrationStore
	identities RegistrationIdentityProvider
}

func NewRegister(store RegistrationStore, identities RegistrationIdentityProvider) *Register {
	return &Register{store: store, identities: identities}
}

var phonePattern = regexp.MustCompile(`^\+[1-9][0-9]{1,14}$`)

func (u *Register) Execute(ctx context.Context, input RegisterInput) (Registration, error) {
	first, last, email, err := domain.NormalizeProfile(input.FirstName, input.LastName, input.Email)
	if err != nil {
		return Registration{}, err
	}

	verified := input.VerifiedPhone

	now := time.Now()
	if verified.SessionID == "" || !phonePattern.MatchString(verified.PhoneNumber) || verified.VerifiedAt.IsZero() || !verified.VerifiedAt.Before(verified.ExpiresAt) || !now.Before(verified.ExpiresAt) {
		return Registration{}, domain.ErrPhoneNotVerified
	}

	provision, err := u.store.Reserve(ctx, verified.PhoneNumber)
	if err != nil {
		return Registration{}, domain.AtStage("registration_reserve", err)
	}
	var result Registration
	err = u.store.Within(ctx, provision.ID, func(repos RegistrationRepositories) error {
		if !time.Now().Before(verified.ExpiresAt) {
			return domain.ErrPhoneNotVerified
		}
		account, err := repos.Users.GetByVerifiedPhone(ctx, verified.PhoneNumber)
		if errors.Is(err, domain.ErrNotFound) {
			identity, err := u.identities.EnsureUser(ctx, provision.Username)
			if err != nil {
				return fmt.Errorf("provision identity: %w", err)
			}

			if identity.ID == "" || !identity.Enabled {
				return domain.ErrForbidden
			}

			if prior, lookupErr := repos.Users.GetByKeycloakID(ctx, identity.ID); lookupErr == nil {
				if !prior.IsActive() {
					return domain.ErrAccountSuspended
				}
				return domain.ErrForbidden
			} else if !errors.Is(lookupErr, domain.ErrNotFound) {
				return lookupErr
			}

			account, err = repos.Users.Create(ctx, domain.User{
				KeycloakUserID: identity.ID, PhoneNumber: &verified.PhoneNumber, PhoneVerifiedAt: &verified.VerifiedAt,
				FirstName: first, LastName: last, Email: email, Status: domain.UserStatusActive,
			})
			if err != nil {
				return err
			}
		} else if err != nil {
			return err
		}

		if !account.IsActive() {
			return domain.ErrAccountSuspended
		}

		profile, err := repos.Passengers.GetByUserID(ctx, account.ID)
		already := err == nil

		if errors.Is(err, domain.ErrNotFound) {
			profile, err = repos.Passengers.Create(ctx, domain.PassengerProfile{UserID: account.ID, Status: domain.PassengerStatusActive})
		}

		if err != nil {
			return err
		}

		if !profile.CanRequestRide() {
			return domain.ErrForbidden
		}

		result = Registration{User: account, Passenger: profile, AlreadyRegistered: already}
		return nil
	})

	if err != nil {
		return Registration{}, domain.AtStage("registration_database", err)
	}

	// Retryable after the database commit: do not issue a ticket with an incomplete Keycloak profile.
	if err := u.identities.SyncPassengerProfile(ctx, result.User); err != nil {
		return Registration{}, domain.AtStage("keycloak_profile_sync", fmt.Errorf("%w: %w", domain.ErrProvisioningPending, err))
	}

	if err := u.identities.AssignRealmRole(ctx, result.User.KeycloakUserID, domain.IdentityRolePassenger); err != nil {
		return Registration{}, domain.AtStage("keycloak_role_assignment", fmt.Errorf("%w: %w", domain.ErrProvisioningPending, err))
	}
	return result, nil
}

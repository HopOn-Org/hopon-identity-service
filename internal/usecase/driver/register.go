package driver

import (
	"context"
	"errors"
	"hopon-identity-service/internal/domain"
	"hopon-identity-service/internal/usecase/passenger"
	"hopon-identity-service/internal/usecase/user"
	"time"
)

type RegistrationRepositories struct {
	Users   user.UserRepository
	Drivers DriverRepository
}
type RegistrationStore interface {
	FindUser(context.Context, string) (domain.User, error)
	Reserve(context.Context, string) (passenger.Provision, error)
	Within(context.Context, string, func(RegistrationRepositories) error) error
}
type IdentityProvider interface {
	passenger.RegistrationIdentityProvider
	GetUserByID(context.Context, string) (domain.Identity, error)
}
type RegisterInput struct {
	VerifiedPhone       passenger.VerifiedPhoneIdentity
	FirstName, LastName string
	Email               *string
}
type Registration struct {
	User   domain.User
	Driver domain.DriverProfile
}
type Register struct {
	store      RegistrationStore
	identities IdentityProvider
}

func NewRegister(store RegistrationStore, identities IdentityProvider) *Register {
	return &Register{store: store, identities: identities}
}
func (u *Register) Execute(ctx context.Context, input RegisterInput) (Registration, error) {
	first, last, email, err := domain.NormalizeProfile(input.FirstName, input.LastName, input.Email)
	if err != nil {
		return Registration{}, err
	}
	v := input.VerifiedPhone
	if v.SessionID == "" || v.PhoneNumber == "" || v.VerifiedAt.IsZero() || !v.VerifiedAt.Before(v.ExpiresAt) || !time.Now().Before(v.ExpiresAt) {
		return Registration{}, domain.ErrPhoneNotVerified
	}
	provision, err := u.store.Reserve(ctx, v.PhoneNumber)
	if err != nil {
		return Registration{}, domain.AtStage("driver_reserve", err)
	}
	// Resolve/provision the external identity before taking the local row lock.
	account, err := u.store.FindUser(ctx, v.PhoneNumber)
	var identity domain.Identity
	if errors.Is(err, domain.ErrNotFound) {
		identity, err = u.identities.EnsureUser(ctx, provision.Username)
	} else if err == nil {
		if !account.IsActive() {
			return Registration{}, domain.ErrAccountSuspended
		}
		identity, err = u.identities.GetUserByID(ctx, account.KeycloakUserID)
	}
	if err != nil {
		return Registration{}, domain.AtStage("driver_identity", err)
	}
	if identity.ID == "" || !identity.Enabled {
		return Registration{}, domain.ErrForbidden
	}
	var result Registration
	err = u.store.Within(ctx, provision.ID, func(repos RegistrationRepositories) error {
		if !time.Now().Before(v.ExpiresAt) {
			return domain.ErrPhoneNotVerified
		}
		account, err := repos.Users.GetByVerifiedPhone(ctx, v.PhoneNumber)
		if errors.Is(err, domain.ErrNotFound) {
			if _, lookup := repos.Users.GetByKeycloakID(ctx, identity.ID); !errors.Is(lookup, domain.ErrNotFound) {
				if lookup != nil {
					return lookup
				}
				return domain.ErrForbidden
			}
			account, err = repos.Users.Create(ctx, domain.User{KeycloakUserID: identity.ID, PhoneNumber: &v.PhoneNumber, PhoneVerifiedAt: &v.VerifiedAt, FirstName: first, LastName: last, Email: email, Status: domain.UserStatusActive})
		}
		if err != nil {
			return err
		}
		if !account.IsActive() {
			return domain.ErrAccountSuspended
		}
		if account.KeycloakUserID != identity.ID {
			return domain.ErrForbidden
		}
		profile, err := repos.Drivers.GetByUserID(ctx, account.ID)
		if errors.Is(err, domain.ErrNotFound) {
			profile, err = repos.Drivers.Create(ctx, domain.DriverProfile{UserID: account.ID, VerificationStatus: domain.VerificationPending})
		}
		if err != nil {
			return err
		}
		result = Registration{User: account, Driver: profile}
		return nil
	})
	if err != nil {
		return Registration{}, domain.AtStage("driver_registration_database", err)
	}
	if err := u.identities.SyncPassengerProfile(ctx, result.User); err != nil {
		return Registration{}, domain.AtStage("driver_profile_sync", errors.Join(domain.ErrProvisioningPending, err))
	}
	// DRIVER grants onboarding access, never permission to accept rides.
	if err := u.identities.AssignRealmRole(ctx, result.User.KeycloakUserID, domain.IdentityRoleDriver); err != nil {
		return Registration{}, domain.AtStage("driver_role_assignment", errors.Join(domain.ErrProvisioningPending, err))
	}
	return result, nil
}

package passenger

import (
	"context"
	"hopon-identity-service/internal/domain"
	"hopon-identity-service/internal/usecase/user"
	"time"
)

type PassengerRepository interface {
	Create(context.Context, domain.PassengerProfile) (domain.PassengerProfile, error)
	GetByID(context.Context, string) (domain.PassengerProfile, error)
	Update(context.Context, domain.PassengerProfile) (domain.PassengerProfile, error)
	GetByUserID(context.Context, string) (domain.PassengerProfile, error)
}

type VerifiedPhoneIdentity struct {
	SessionID, PhoneNumber string
	VerifiedAt, ExpiresAt  time.Time
}

type Provision struct {
	ID, Username string
}

type RegistrationRepositories struct {
	Users      user.UserRepository
	Passengers PassengerRepository
}

type RegistrationStore interface {
	Reserve(context.Context, string) (Provision, error)
	Within(context.Context, string, func(RegistrationRepositories) error) error
}

type RegistrationIdentityProvider interface {
	SyncPassengerProfile(context.Context, domain.User) error
	EnsureUser(context.Context, string) (domain.Identity, error)
	AssignRealmRole(context.Context, string, domain.IdentityRole) error
}

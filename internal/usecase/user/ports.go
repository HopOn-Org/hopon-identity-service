package user

import (
	"context"

	"hopon-identity-service/internal/domain"
)

type IdentityProvider interface {
	CreateUser(context.Context) (domain.Identity, error)
	GetUserByID(context.Context, string) (domain.Identity, error)
	AssignRealmRole(context.Context, string, domain.IdentityRole) error
	DisableUser(context.Context, string) error
}

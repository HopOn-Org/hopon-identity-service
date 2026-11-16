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

type UserRepository interface {
	Create(context.Context, domain.User) (domain.User, error)
	GetByID(context.Context, string) (domain.User, error)
	Update(context.Context, domain.User) (domain.User, error)
	GetByKeycloakID(context.Context, string) (domain.User, error)
	SoftDelete(context.Context, string) error
	GetByVerifiedPhone(context.Context, string) (domain.User, error)
	UpdateProfile(context.Context, string, string, string, *string) (domain.User, error)
}

type AuditLogRepository interface {
	Create(context.Context, domain.IdentityAuditLog) (domain.IdentityAuditLog, error)
	GetByID(context.Context, string) (domain.IdentityAuditLog, error)
	ListByTargetUserID(context.Context, string, int, int) ([]domain.IdentityAuditLog, error)
}

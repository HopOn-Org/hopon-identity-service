package admin

import (
	"context"
	"hopon-identity-service/internal/domain"
)

type ListUsers struct{ identities IdentityLister }

func NewListUsers(i IdentityLister) *ListUsers { return &ListUsers{identities: i} }
func (u *ListUsers) Execute(ctx context.Context, limit, offset int) ([]User, error) {
	if limit < 1 || limit > 100 || offset < 0 {
		return nil, domain.ErrInvalidInput
	}
	// Keycloak owns ADMIN membership, including admins created outside this API.
	return u.identities.ListAdmins(ctx, limit, offset)
}

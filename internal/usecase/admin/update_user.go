package admin

import (
	"context"
	"github.com/google/uuid"
	"hopon-identity-service/internal/domain"
)

type UpdateInput struct {
	FirstName string            `json:"first_name"`
	LastName  string            `json:"last_name"`
	Status    domain.UserStatus `json:"status"`
}
type UpdateUser struct {
	identities IdentityUpdater
	users      ProfileUpdater
}

func NewUpdateUser(i IdentityUpdater, r ProfileUpdater) *UpdateUser {
	return &UpdateUser{identities: i, users: r}
}
func (u *UpdateUser) Execute(ctx context.Context, actor, id string, in UpdateInput) (User, error) {
	if _, err := uuid.Parse(id); err != nil {
		return User{}, domain.ErrInvalidInput
	}
	first, last, _, err := domain.NormalizeProfile(in.FirstName, in.LastName, nil)
	if err != nil || (in.Status != domain.UserStatusActive && in.Status != domain.UserStatusSuspended) {
		return User{}, domain.ErrInvalidInput
	}
	if actor == id && in.Status != domain.UserStatusActive {
		return User{}, domain.ErrForbidden
	}
	account, err := u.identities.GetAdmin(ctx, id)
	if err != nil {
		return User{}, err
	}
	if account.Email != "" {
		_, _, email, err := domain.NormalizeProfile(first, last, &account.Email)
		if err != nil {
			return User{}, err
		}
		account.Email = *email
	}
	account.FirstName, account.LastName, account.Status = first, last, in.Status
	// Disabling Keycloak first immediately blocks this admin API. Retrying a
	// failed update reconciles the two stores after an outage.
	if err = u.identities.UpdateAdmin(ctx, account); err != nil {
		return User{}, err
	}
	if err = u.users.Update(ctx, account.profile()); err != nil {
		return User{}, err
	}
	return account, nil
}

package user

import (
	"context"
	"hopon-identity-service/internal/domain"
)

type ProfileReader interface {
	GetByKeycloakID(context.Context, string) (domain.User, error)
}

type GetProfile struct{
	users ProfileReader
}

func NewGetProfile(users ProfileReader) *GetProfile {
	return &GetProfile{users: users}
}

func (u *GetProfile) Execute(ctx context.Context, subject string) (domain.User, error) {
	if subject == "" {
		return domain.User{}, domain.ErrUnauthorized
	}

	profile, err := u.users.GetByKeycloakID(ctx, subject)
	if err != nil {
		return domain.User{}, err
	}

	if !profile.IsActive() {
		return domain.User{}, domain.ErrAccountSuspended
	}

	return profile, nil
}

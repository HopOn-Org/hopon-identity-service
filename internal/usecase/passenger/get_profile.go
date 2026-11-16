package passenger

import (
	"context"
	"hopon-identity-service/internal/domain"
	"hopon-identity-service/internal/usecase/user"
)

type ProfileReader interface {
	GetByUserID(context.Context, string) (domain.PassengerProfile, error)
}
type GetProfile struct {
	users      *user.GetProfile
	passengers ProfileReader
}

func NewGetProfile(users user.ProfileReader, passengers ProfileReader) *GetProfile {
	return &GetProfile{users: user.NewGetProfile(users), passengers: passengers}
}

func (u *GetProfile) Execute(ctx context.Context, subject string) (domain.PassengerProfile, error) {
	account, err := u.users.Execute(ctx, subject)
	if err != nil {
		return domain.PassengerProfile{}, err
	}

	profile, err := u.passengers.GetByUserID(ctx, account.ID)
	if err != nil {
		return domain.PassengerProfile{}, err
	}

	if !profile.CanRequestRide() {
		return domain.PassengerProfile{}, domain.ErrForbidden
	}
	return profile, nil
}

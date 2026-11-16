package user

import (
	"context"
	"hopon-identity-service/internal/domain"
)

type ProfileWriter interface {
	UpdateProfile(context.Context, string, string, string, *string) (domain.User, error)
}

type UpdateProfileInput struct {
	FirstName, LastName string
	Email               *string
}

type UpdateProfile struct {
	get   *GetProfile
	users ProfileWriter
}

func NewUpdateProfile(reader ProfileReader, writer ProfileWriter) *UpdateProfile {
	return &UpdateProfile{get: NewGetProfile(reader), users: writer}
}

func (u *UpdateProfile) Execute(ctx context.Context, subject string, input UpdateProfileInput) (domain.User, error) {
	if _, err := u.get.Execute(ctx, subject); err != nil {
		return domain.User{}, err
	}
	first, last, email, err := domain.NormalizeProfile(input.FirstName, input.LastName, input.Email)
	if err != nil {
		return domain.User{}, err
	}

	return u.users.UpdateProfile(ctx, subject, first, last, email)
}

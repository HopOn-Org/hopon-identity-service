package admin

import (
	"context"
	"errors"
	"hopon-identity-service/internal/domain"
	"strings"
	"time"
	"unicode"
)

type CreateInput struct {
	Username  string `json:"username"`
	Password  string `json:"password"`
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
	Email     string `json:"email"`
}
type CreateUser struct {
	identities IdentityCreator
	users      ProfileCreator
}

func NewCreateUser(i IdentityCreator, r ProfileCreator) *CreateUser {
	return &CreateUser{identities: i, users: r}
}
func (u *CreateUser) Execute(ctx context.Context, in CreateInput) (User, error) {
	first, last, email, err := domain.NormalizeProfile(in.FirstName, in.LastName, &in.Email)
	if err != nil || strings.TrimSpace(in.Username) != in.Username || in.Username == "" || len(in.Username) > 100 || strings.ContainsFunc(in.Username, unicode.IsSpace) || strings.ContainsFunc(in.Username, unicode.IsControl) || strings.TrimSpace(in.Password) == "" || len(in.Password) > 1024 {
		return User{}, domain.ErrInvalidInput
	}
	in.FirstName, in.LastName, in.Email = first, last, *email
	account, err := u.identities.CreateAdmin(ctx, in)
	if err != nil {
		return User{}, err
	}
	profileCreated := false
	rollback := func(cause error) (User, error) {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		if deleteErr := u.identities.DeleteAdmin(cleanup, account.ID); deleteErr != nil {
			return User{}, errors.Join(cause, deleteErr)
		}
		if profileCreated {
			cause = errors.Join(cause, u.users.DeleteProvisioned(cleanup, account.ID))
		}
		return User{}, cause
	}
	// Keycloak stays disabled until the repository has inserted the local user.
	account.Status = domain.UserStatusActive
	if err = u.users.Create(ctx, account.profile()); err != nil {
		return rollback(err)
	}
	profileCreated = true
	if err = u.identities.UpdateAdmin(ctx, account); err != nil {
		return rollback(err)
	}
	return account, nil
}

package admin

import (
	"context"
	"hopon-identity-service/internal/domain"
)

type User struct {
	ID        string            `json:"keycloak_user_id"`
	Username  string            `json:"username"`
	FirstName string            `json:"first_name"`
	LastName  string            `json:"last_name"`
	Email     string            `json:"email"`
	Status    domain.UserStatus `json:"status"`
}

func (u User) profile() domain.User {
	var email *string
	if u.Email != "" {
		value := u.Email
		email = &value
	}
	return domain.User{KeycloakUserID: u.ID, FirstName: u.FirstName, LastName: u.LastName, Email: email, Status: u.Status}
}

type IdentityAuthorizer interface {
	AuthorizeAdmin(context.Context, string, bool) error
}
type IdentityLister interface {
	ListAdmins(context.Context, int, int) ([]User, error)
}
type IdentityCreator interface {
	CreateAdmin(context.Context, CreateInput) (User, error)
	UpdateAdmin(context.Context, User) error
	DeleteAdmin(context.Context, string) error
}
type IdentityUpdater interface {
	GetAdmin(context.Context, string) (User, error)
	UpdateAdmin(context.Context, User) error
}
type ProfileCreator interface {
	Create(context.Context, domain.User) error
	DeleteProvisioned(context.Context, string) error
}
type ProfileUpdater interface {
	Update(context.Context, domain.User) error
}

// UserRepository persists application profiles. Credentials and realm roles
// remain the responsibility of the Keycloak adapter.
type UserRepository interface {
	ProfileCreator
	ProfileUpdater
}

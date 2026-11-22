package domain

import "time"

type UserStatus string

const (
	UserStatusActive      UserStatus = "ACTIVE"
	UserStatusSuspended   UserStatus = "SUSPENDED"
	UserStatusDeactivated UserStatus = "DEACTIVATED"
)

type User struct {
	ID                     string
	KeycloakUserID         string
	PhoneNumber            *string
	PhoneVerifiedAt        *time.Time
	FirstName              string
	LastName               string
	Email                  *string
	ProfilePhotoURL        *string
	ProfilePhotoStorageKey *string
	Status                 UserStatus
	CreatedAt              time.Time
	UpdatedAt              time.Time
	DeletedAt              *time.Time
}

func (u User) IsActive() bool {
	return u.Status == UserStatusActive && u.DeletedAt == nil
}

func (u User) IsPhoneVerified() bool {
	return u.PhoneNumber != nil && u.PhoneVerifiedAt != nil
}

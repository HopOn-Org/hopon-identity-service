package user

import (
	"context"
	"errors"
	"hopon-identity-service/internal/domain"
	"testing"
)

type profileStore struct {
	value   domain.User
	subject string
	writes  int
}

func (s *profileStore) GetByKeycloakID(_ context.Context, subject string) (domain.User, error) {
	s.subject = subject
	if subject != s.value.KeycloakUserID {
		return domain.User{}, domain.ErrNotFound
	}
	return s.value, nil
}
func (s *profileStore) UpdateProfile(_ context.Context, subject, first, last string, email *string) (domain.User, error) {
	s.subject = subject
	s.writes++
	s.value.FirstName = first
	s.value.LastName = last
	s.value.Email = email
	return s.value, nil
}
func TestProfileUsesSubjectAndUpdatesOnlyEditableFields(t *testing.T) {
	phone := "+94771234567"
	store := &profileStore{value: domain.User{ID: "internal-id", KeycloakUserID: "verified-sub", PhoneNumber: &phone, Status: domain.UserStatusActive}}
	get := NewGetProfile(store)
	if _, err := get.Execute(context.Background(), ""); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatal("empty subject accepted")
	}
	if _, err := get.Execute(context.Background(), "other-sub"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatal("other subject returned profile")
	}
	email := " TEST@Example.com "
	result, err := NewUpdateProfile(store, store).Execute(context.Background(), "verified-sub", UpdateProfileInput{FirstName: " First ", LastName: " Last ", Email: &email})
	if err != nil {
		t.Fatal(err)
	}
	if result.ID != "internal-id" || result.KeycloakUserID != "verified-sub" || *result.PhoneNumber != phone || result.FirstName != "First" || result.LastName != "Last" || *result.Email != "test@example.com" {
		t.Fatal("editable update changed identity or failed normalization")
	}
	bad := "Name <bad@example.com>"
	for _, input := range []UpdateProfileInput{{FirstName: "", LastName: "Last"}, {FirstName: "First", LastName: "Last", Email: &bad}} {
		if _, err := NewUpdateProfile(store, store).Execute(context.Background(), "verified-sub", input); !errors.Is(err, domain.ErrInvalidInput) {
			t.Fatal("invalid profile accepted")
		}
	}
	if store.writes != 1 {
		t.Fatal("invalid input reached persistence")
	}
	store.value.Status = domain.UserStatusSuspended
	if _, err := NewUpdateProfile(store, store).Execute(context.Background(), "verified-sub", UpdateProfileInput{FirstName: "First", LastName: "Last"}); !errors.Is(err, domain.ErrAccountSuspended) {
		t.Fatal("suspended profile updated")
	}
}

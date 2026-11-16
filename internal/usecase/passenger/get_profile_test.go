package passenger

import (
	"context"
	"errors"
	"hopon-identity-service/internal/domain"
	"testing"
)

type subjectReader struct{}

func (subjectReader) GetByKeycloakID(_ context.Context, s string) (domain.User, error) {
	if s != "verified-sub" {
		return domain.User{}, domain.ErrNotFound
	}
	return domain.User{ID: "local-id", Status: domain.UserStatusActive}, nil
}

type passengerReader struct{ status domain.PassengerStatus }

func (p passengerReader) GetByUserID(_ context.Context, id string) (domain.PassengerProfile, error) {
	if id != "local-id" {
		return domain.PassengerProfile{}, errors.New("wrong lookup ID")
	}
	return domain.PassengerProfile{ID: "passenger", UserID: id, Status: p.status}, nil
}
func TestGetPassengerProfileByAuthenticatedSubject(t *testing.T) {
	profile, err := NewGetProfile(subjectReader{}, passengerReader{domain.PassengerStatusActive}).Execute(context.Background(), "verified-sub")
	if err != nil || profile.UserID != "local-id" {
		t.Fatalf("profile lookup failed: %v", err)
	}
	if _, err := NewGetProfile(subjectReader{}, passengerReader{domain.PassengerStatusSuspended}).Execute(context.Background(), "verified-sub"); !errors.Is(err, domain.ErrForbidden) {
		t.Fatal("suspended passenger allowed")
	}
}

package integration

import (
	"context"
	"errors"
	"hopon-identity-service/internal/adapter/outbound/postgres"
	"hopon-identity-service/internal/domain"
	"testing"
)

func TestAdminUserRepositoryPersistence(t *testing.T) {
	pool := internalAuthTestPool(t)
	ctx := context.Background()
	admins := postgres.NewAdminUserRepository(pool)
	users := postgres.NewUserRepository(pool)
	email := "admin@example.com"
	profile := domain.User{KeycloakUserID: randomID(t), FirstName: "First", LastName: "Admin", Email: &email, Status: domain.UserStatusActive}
	if err := admins.Create(ctx, profile); err != nil {
		t.Fatal(err)
	}
	saved, err := users.GetByKeycloakID(ctx, profile.KeycloakUserID)
	if err != nil || saved.FirstName != "First" || saved.Email == nil || *saved.Email != email || saved.Status != domain.UserStatusActive {
		t.Fatalf("insert not persisted: %+v, %v", saved, err)
	}
	// Duplicate creation must not overwrite an existing account.
	duplicate := profile
	duplicate.FirstName = "Overwrite"
	if err := admins.Create(ctx, duplicate); !errors.Is(err, domain.ErrAlreadyExists) {
		t.Fatalf("duplicate error=%v", err)
	}
	if _, err := users.UpdatePhoto(ctx, profile.KeycloakUserID, nil, "https://example.com/photo.png", "photo.png"); err != nil {
		t.Fatal(err)
	}
	profile.FirstName, profile.LastName, profile.Status = "Updated", "Name", domain.UserStatusSuspended
	otherEmail := "changed@example.com"
	profile.Email = &otherEmail
	if err := admins.Update(ctx, profile); err != nil {
		t.Fatal(err)
	}
	saved, err = users.GetByKeycloakID(ctx, profile.KeycloakUserID)
	if err != nil || saved.FirstName != "Updated" || saved.LastName != "Name" || saved.Status != domain.UserStatusSuspended || saved.Email == nil || *saved.Email != email || saved.ProfilePhotoURL == nil || *saved.ProfilePhotoURL != "https://example.com/photo.png" {
		t.Fatalf("update lost profile data: %+v, %v", saved, err)
	}
	// An admin created outside this API can acquire a linked local profile.
	legacy := domain.User{KeycloakUserID: randomID(t), FirstName: "Legacy", LastName: "Admin", Status: domain.UserStatusActive}
	if err := admins.Update(ctx, legacy); err != nil {
		t.Fatal(err)
	}
	if _, err := users.GetByKeycloakID(ctx, legacy.KeycloakUserID); err != nil {
		t.Fatal(err)
	}
	if err := admins.DeleteProvisioned(ctx, legacy.KeycloakUserID); err != nil {
		t.Fatal(err)
	}
	if _, err := users.GetByKeycloakID(ctx, legacy.KeycloakUserID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("rollback profile remains: %v", err)
	}
	if _, err := users.GetByKeycloakID(ctx, profile.KeycloakUserID); err != nil {
		t.Fatal("cleanup affected another admin")
	}
	if err := users.SoftDelete(ctx, saved.ID); err != nil {
		t.Fatal(err)
	}
	if err := admins.Update(ctx, profile); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("soft deleted admin restored: %v", err)
	}
}

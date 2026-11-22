package integration

import (
	"context"
	"errors"
	"testing"

	"hopon-identity-service/internal/adapter/outbound/postgres"
	"hopon-identity-service/internal/domain"
)

func TestUserPhotoDatabaseReplacement(t *testing.T) {
	pool := internalAuthTestPool(t)
	ctx := context.Background()
	repo := postgres.NewUserRepository(pool)
	account, err := repo.Create(ctx, domain.User{KeycloakUserID: randomID(t), FirstName: "First", LastName: "Last", Status: domain.UserStatusActive})
	if err != nil {
		t.Fatal(err)
	}
	if account.ProfilePhotoURL != nil || account.ProfilePhotoStorageKey != nil {
		t.Fatal("new user unexpectedly has a photo")
	}
	first, err := repo.UpdatePhoto(ctx, account.KeycloakUserID, nil, "https://example.com/first.png", "first.png")
	if err != nil || first.ProfilePhotoURL == nil || *first.ProfilePhotoURL != "https://example.com/first.png" {
		t.Fatalf("initial photo update failed: %v", err)
	}
	_, err = repo.UpdatePhoto(ctx, account.KeycloakUserID, nil, "https://example.com/stale.png", "stale.png")
	if !errors.Is(err, domain.ErrNotFound) {
		t.Fatal("stale concurrent upload was not rejected")
	}
	second, err := repo.UpdatePhoto(ctx, account.KeycloakUserID, first.ProfilePhotoStorageKey, "https://example.com/second.png", "second.png")
	if err != nil || second.ProfilePhotoStorageKey == nil || *second.ProfilePhotoStorageKey != "second.png" {
		t.Fatalf("replacement failed: %v", err)
	}
	updated, err := repo.UpdateProfile(ctx, account.KeycloakUserID, "Changed", "Name", nil)
	if err != nil || updated.ProfilePhotoURL == nil || *updated.ProfilePhotoURL != "https://example.com/second.png" {
		t.Fatal("name update lost the photo")
	}
	other, err := repo.Create(ctx, domain.User{KeycloakUserID: randomID(t), Status: domain.UserStatusActive})
	if err != nil {
		t.Fatal(err)
	}
	_, err = repo.UpdatePhoto(ctx, other.KeycloakUserID, second.ProfilePhotoStorageKey, "https://example.com/wrong.png", "wrong.png")
	if !errors.Is(err, domain.ErrNotFound) {
		t.Fatal("photo replacement was not scoped to its owner")
	}
	if _, err := repo.ClearPhoto(ctx, other.KeycloakUserID, *second.ProfilePhotoStorageKey); !errors.Is(err, domain.ErrNotFound) {
		t.Fatal("photo removal was not scoped to its owner")
	}
	if _, err := repo.ClearPhoto(ctx, account.KeycloakUserID, "first.png"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatal("stale deletion cleared a newer photo")
	}
	cleared, err := repo.ClearPhoto(ctx, account.KeycloakUserID, *second.ProfilePhotoStorageKey)
	if err != nil || cleared.ProfilePhotoURL != nil || cleared.ProfilePhotoStorageKey != nil {
		t.Fatalf("photo removal failed: %v", err)
	}
	second, err = repo.UpdatePhoto(ctx, account.KeycloakUserID, nil, "https://example.com/restored.png", "restored.png")
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.SoftDelete(ctx, account.ID); err != nil {
		t.Fatal(err)
	}
	_, err = repo.UpdatePhoto(ctx, account.KeycloakUserID, second.ProfilePhotoStorageKey, "https://example.com/deleted.png", "deleted.png")
	if !errors.Is(err, domain.ErrNotFound) {
		t.Fatal("deleted user accepted a photo")
	}
}

package user

import (
	"context"
	"errors"
	"testing"

	"hopon-identity-service/internal/domain"
)

func (r *photoRepoFake) ClearPhoto(_ context.Context, subject, key string) (domain.User, error) {
	r.writes++
	if subject != r.account.KeycloakUserID || r.account.ProfilePhotoStorageKey == nil || key != *r.account.ProfilePhotoStorageKey {
		panic("incorrect photo owner or key")
	}
	if r.err != nil {
		return domain.User{}, r.err
	}
	r.account.ProfilePhotoURL, r.account.ProfilePhotoStorageKey = nil, nil
	return r.account, nil
}

type photoDeleterFake struct {
	keys []string
	err  error
}

func (s *photoDeleterFake) Delete(_ context.Context, key string) error {
	s.keys = append(s.keys, key)
	return s.err
}

func TestRemovePhoto(t *testing.T) {
	for _, tc := range []struct {
		name                    string
		noPhoto                 bool
		status                  domain.UserStatus
		dbErr, storageErr, want error
	}{
		{name: "remove", status: domain.UserStatusActive},
		{name: "already absent", noPhoto: true, status: domain.UserStatusActive},
		{name: "suspended", status: domain.UserStatusSuspended, want: domain.ErrAccountSuspended},
		{name: "storage failure", status: domain.UserStatusActive, storageErr: errors.New("unavailable"), want: ErrPhotoStorage},
		{name: "concurrent replacement", status: domain.UserStatusActive, dbErr: domain.ErrNotFound, want: ErrPhotoConflict},
		{name: "database failure", status: domain.UserStatusActive, dbErr: context.DeadlineExceeded, want: context.DeadlineExceeded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			key, link := "profile-photos/local/photo.png", "https://example.com/photo.png"
			repo := &photoRepoFake{account: domain.User{ID: "local", KeycloakUserID: "subject", Status: tc.status, ProfilePhotoURL: &link, ProfilePhotoStorageKey: &key}, err: tc.dbErr}
			if tc.noPhoto {
				repo.account.ProfilePhotoURL, repo.account.ProfilePhotoStorageKey = nil, nil
			}
			storage := &photoDeleterFake{err: tc.storageErr}
			remover := NewRemovePhoto(repo, storage)
			result, err := remover.Execute(context.Background(), "subject")
			if !errors.Is(err, tc.want) {
				t.Fatalf("unexpected error: %v", err)
			}
			if (tc.noPhoto || tc.status != domain.UserStatusActive) && (len(storage.keys) != 0 || repo.writes != 0) {
				t.Fatal("unnecessary delete or database write")
			}
			if tc.storageErr != nil && (repo.writes != 0 || repo.account.ProfilePhotoStorageKey == nil) {
				t.Fatal("storage failure lost retry reference")
			}
			if tc.want == nil {
				if result.ProfilePhotoURL != nil || result.ProfilePhotoStorageKey != nil {
					t.Fatal("photo fields not cleared")
				}
				if _, err := remover.Execute(context.Background(), "subject"); err != nil {
					t.Fatal("repeated removal failed")
				}
			}
			if len(storage.keys) > 0 && (len(storage.keys) != 1 || storage.keys[0] != key) {
				t.Fatal("deleted an incorrect object")
			}
		})
	}
}

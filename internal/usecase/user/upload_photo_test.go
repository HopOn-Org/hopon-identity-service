package user

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"testing"

	"hopon-identity-service/internal/domain"
)

type photoRepoFake struct {
	account domain.User
	err     error
	writes  int
}

func (r *photoRepoFake) GetByKeycloakID(context.Context, string) (domain.User, error) {
	return r.account, nil
}
func (r *photoRepoFake) UpdatePhoto(_ context.Context, subject string, previous *string, link, key string) (domain.User, error) {
	r.writes++
	if subject != r.account.KeycloakUserID || previous != r.account.ProfilePhotoStorageKey {
		panic("incorrect update owner or previous key")
	}
	if r.err != nil {
		return domain.User{}, r.err
	}
	r.account.ProfilePhotoURL, r.account.ProfilePhotoStorageKey = &link, &key
	return r.account, nil
}

type photoStorageFake struct {
	key, mime string
	data      []byte
	deleted   []string
	err       error
}

func (s *photoStorageFake) Upload(_ context.Context, key, mime string, data []byte) (string, error) {
	s.key, s.mime, s.data = key, mime, data
	return "https://storage.googleapis.com/test/" + key, s.err
}
func (s *photoStorageFake) Delete(_ context.Context, key string) error {
	s.deleted = append(s.deleted, key)
	return nil
}

func testPhoto(t *testing.T) []byte {
	t.Helper()
	var data bytes.Buffer
	if err := png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	return data.Bytes()
}

func TestUploadPhotoReplacementAndFailure(t *testing.T) {
	for _, tc := range []struct {
		name                     string
		dbErr, storeErr, wantErr error
		wantDeleted              string
	}{
		{name: "replace", wantDeleted: "old"},
		{name: "concurrent replacement", dbErr: domain.ErrNotFound, wantErr: ErrPhotoConflict, wantDeleted: "new"},
		{name: "uncertain commit retains object", dbErr: errors.New("connection lost"), wantErr: errors.New("connection lost")},
		{name: "storage failure", storeErr: errors.New("GCS unavailable"), wantErr: ErrPhotoStorage},
	} {
		t.Run(tc.name, func(t *testing.T) {
			old := "profile-photos/local/old.png"
			repo := &photoRepoFake{account: domain.User{ID: "local", KeycloakUserID: "subject", Status: domain.UserStatusActive, ProfilePhotoStorageKey: &old}, err: tc.dbErr}
			storage := &photoStorageFake{err: tc.storeErr}
			input := append(testPhoto(t), []byte("private metadata")...)
			result, err := NewUploadPhoto(repo, storage).Execute(context.Background(), "subject", input)
			if (err == nil) != (tc.wantErr == nil) || (err != nil && err.Error() != tc.wantErr.Error()) {
				t.Fatalf("unexpected error: %v", err)
			}
			if tc.storeErr != nil && repo.writes != 0 {
				t.Fatal("database updated after failed upload")
			}
			if tc.wantDeleted == "" && len(storage.deleted) != 0 {
				t.Fatal("deleted object after uncertain database outcome")
			}
			if tc.wantDeleted == "old" && (len(storage.deleted) != 1 || storage.deleted[0] != old || result.ProfilePhotoURL == nil) {
				t.Fatal("replacement did not retain new photo and delete old one")
			}
			if tc.wantDeleted == "new" && (len(storage.deleted) != 1 || storage.deleted[0] != storage.key) {
				t.Fatal("concurrent upload did not clean up losing object")
			}
			if storage.mime != "image/png" || bytes.Contains(storage.data, []byte("private metadata")) {
				t.Fatal("image was not sanitized")
			}
		})
	}
}

func TestUploadPhotoRejectsInvalidImagesAndAccounts(t *testing.T) {
	var oversizedDimensions bytes.Buffer
	if err := png.Encode(&oversizedDimensions, image.NewGray(image.Rect(0, 0, 4097, 1))); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		data   []byte
		status domain.UserStatus
		want   error
	}{
		{"empty", nil, domain.UserStatusActive, domain.ErrInvalidInput},
		{"fake image", []byte("<svg></svg>"), domain.UserStatusActive, domain.ErrInvalidInput},
		{"too large", make([]byte, MaxPhotoBytes+1), domain.UserStatusActive, ErrPhotoTooLarge},
		{"dimensions", oversizedDimensions.Bytes(), domain.UserStatusActive, domain.ErrInvalidInput},
		{"suspended", testPhoto(t), domain.UserStatusSuspended, domain.ErrAccountSuspended},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := &photoRepoFake{account: domain.User{Status: tc.status}}
			storage := &photoStorageFake{}
			_, err := NewUploadPhoto(repo, storage).Execute(context.Background(), "subject", tc.data)
			if !errors.Is(err, tc.want) {
				t.Fatalf("unexpected error: %v", err)
			}
			if storage.key != "" || repo.writes != 0 {
				t.Fatal("invalid request changed storage or database")
			}
		})
	}
}

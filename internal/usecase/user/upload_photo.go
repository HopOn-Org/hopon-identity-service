package user

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"log/slog"
	"time"

	"hopon-identity-service/internal/domain"
)

const MaxPhotoBytes = 5 << 20

var (
	ErrPhotoTooLarge = errors.New("photo exceeds 5 MiB")
	ErrPhotoStorage  = errors.New("photo storage unavailable")
	ErrPhotoConflict = errors.New("profile photo changed; retry upload")
)

type PhotoRepository interface {
	ProfileReader
	UpdatePhoto(context.Context, string, *string, string, string) (domain.User, error)
}

type PhotoStorage interface {
	Upload(context.Context, string, string, []byte) (string, error)
	Delete(context.Context, string) error
}

type UploadPhoto struct {
	users   PhotoRepository
	storage PhotoStorage
}

func NewUploadPhoto(users PhotoRepository, storage PhotoStorage) *UploadPhoto {
	return &UploadPhoto{users: users, storage: storage}
}

func (u *UploadPhoto) Execute(ctx context.Context, subject string, data []byte) (domain.User, error) {
	account, err := NewGetProfile(u.users).Execute(ctx, subject)
	if err != nil {
		return domain.User{}, err
	}
	if len(data) > MaxPhotoBytes {
		return domain.User{}, ErrPhotoTooLarge
	}
	info, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || (format != "jpeg" && format != "png") || info.Width < 1 || info.Height < 1 || info.Width > 4096 || info.Height > 4096 {
		return domain.User{}, domain.ErrInvalidInput
	}
	decoded, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return domain.User{}, domain.ErrInvalidInput
	}
	// Re-encode to remove metadata and trailing non-image content.
	var clean bytes.Buffer
	contentType, extension := "image/jpeg", ".jpg"
	if format == "png" {
		contentType, extension = "image/png", ".png"
		err = png.Encode(&clean, decoded)
	} else {
		err = jpeg.Encode(&clean, decoded, &jpeg.Options{Quality: 90})
	}
	if err != nil {
		return domain.User{}, domain.ErrInvalidInput
	}
	if clean.Len() > MaxPhotoBytes {
		return domain.User{}, ErrPhotoTooLarge
	}
	key := "profile-photos/" + account.ID + "/" + rand.Text() + extension
	uploadCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	photoURL, err := u.storage.Upload(uploadCtx, key, contentType, clean.Bytes())
	if err != nil {
		return domain.User{}, ErrPhotoStorage
	}
	updated, err := u.users.UpdatePhoto(ctx, subject, account.ProfilePhotoStorageKey, photoURL, key)
	if err != nil {
		// Only delete when the database definitively rejected the update. A network
		// failure can hide a committed update; retaining an orphan is safer than
		// deleting a photo that the database may already reference.
		if errors.Is(err, domain.ErrNotFound) {
			u.cleanup(key)
			return domain.User{}, ErrPhotoConflict
		}
		slog.Warn("Photo database update failed; uploaded object retained for reconciliation", "object_key", key)
		return domain.User{}, err
	}
	if account.ProfilePhotoStorageKey != nil {
		u.cleanup(*account.ProfilePhotoStorageKey)
	}
	return updated, nil
}

func (u *UploadPhoto) cleanup(key string) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := u.storage.Delete(ctx, key); err != nil {
		slog.Warn("Profile photo cleanup failed", "object_key", key)
	}
}

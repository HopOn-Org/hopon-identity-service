package user

import (
	"context"
	"errors"
	"time"

	"hopon-identity-service/internal/domain"
)

type PhotoRemoverRepository interface {
	ProfileReader
	ClearPhoto(context.Context, string, string) (domain.User, error)
}

type PhotoDeleter interface {
	Delete(context.Context, string) error
}

type RemovePhoto struct {
	users   PhotoRemoverRepository
	storage PhotoDeleter
}

func NewRemovePhoto(users PhotoRemoverRepository, storage PhotoDeleter) *RemovePhoto {
	return &RemovePhoto{users: users, storage: storage}
}

func (u *RemovePhoto) Execute(ctx context.Context, subject string) (domain.User, error) {
	account, err := NewGetProfile(u.users).Execute(ctx, subject)
	if err != nil {
		return domain.User{}, err
	}
	if account.ProfilePhotoStorageKey == nil {
		return account, nil
	}
	// Keep the reference until GCS confirms deletion so a failed request can be
	// retried. Missing objects count as deleted. Never accept a client object key.
	deleteCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := u.storage.Delete(deleteCtx, *account.ProfilePhotoStorageKey); err != nil {
		return domain.User{}, ErrPhotoStorage
	}
	updated, err := u.users.ClearPhoto(ctx, subject, *account.ProfilePhotoStorageKey)
	if errors.Is(err, domain.ErrNotFound) {
		return domain.User{}, ErrPhotoConflict
	}
	return updated, err
}

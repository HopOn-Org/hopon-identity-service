package postgres

import (
	"context"
	"hopon-identity-service/internal/domain"
	port "hopon-identity-service/internal/usecase/user"
)

var _ port.UserRepository = (*UserRepository)(nil)

type UserRepository struct{ db DBTX }

func NewUserRepository(db DBTX) *UserRepository { return &UserRepository{db: db} }

const userColumns = `id::text, keycloak_user_id::text, phone_number, phone_verified_at, COALESCE(first_name, ''), COALESCE(last_name, ''), email, status, created_at, updated_at, deleted_at, profile_photo_url, profile_photo_storage_key`

func scanUser(row rowScanner) (domain.User, error) {
	var value domain.User
	err := row.Scan(&value.ID, &value.KeycloakUserID, &value.PhoneNumber, &value.PhoneVerifiedAt, &value.FirstName, &value.LastName, &value.Email, &value.Status, &value.CreatedAt, &value.UpdatedAt, &value.DeletedAt, &value.ProfilePhotoURL, &value.ProfilePhotoStorageKey)
	return value, mapError(err)
}

func (r *UserRepository) Create(ctx context.Context, value domain.User) (domain.User, error) {
	return scanUser(r.db.QueryRow(ctx, `INSERT INTO users (keycloak_user_id, phone_number, phone_verified_at, first_name, last_name, email, status) VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING `+userColumns, value.KeycloakUserID, value.PhoneNumber, value.PhoneVerifiedAt, value.FirstName, value.LastName, value.Email, value.Status))
}

func (r *UserRepository) GetByID(ctx context.Context, id string) (domain.User, error) {
	return scanUser(r.db.QueryRow(ctx, `SELECT `+userColumns+` FROM users WHERE id=$1 AND deleted_at IS NULL`, id))
}

func (r *UserRepository) GetByKeycloakID(ctx context.Context, value string) (domain.User, error) {
	return scanUser(r.db.QueryRow(ctx, `SELECT `+userColumns+` FROM users WHERE keycloak_user_id=$1 AND deleted_at IS NULL`, value))
}

func (r *UserRepository) Update(ctx context.Context, value domain.User) (domain.User, error) {
	return scanUser(r.db.QueryRow(ctx, `UPDATE users SET phone_number=$2, phone_verified_at=$3, first_name=$4, last_name=$5, email=$6, status=$7, updated_at=clock_timestamp() WHERE id=$1 AND deleted_at IS NULL RETURNING `+userColumns, value.ID, value.PhoneNumber, value.PhoneVerifiedAt, value.FirstName, value.LastName, value.Email, value.Status))
}

func (r *UserRepository) GetByVerifiedPhone(ctx context.Context, phone string) (domain.User, error) {
	return scanUser(r.db.QueryRow(ctx, `SELECT `+userColumns+` FROM users WHERE phone_number=$1 AND phone_verified_at IS NOT NULL AND deleted_at IS NULL`, phone))
}

func (r *UserRepository) UpdateProfile(ctx context.Context, subject, first, last string, email *string) (domain.User, error) {
	return scanUser(r.db.QueryRow(ctx, `UPDATE users SET first_name=$2, last_name=$3, email=$4, updated_at=clock_timestamp()
 WHERE keycloak_user_id=$1 AND deleted_at IS NULL AND status='ACTIVE' RETURNING `+userColumns, subject, first, last, email))
}

func (r *UserRepository) SoftDelete(ctx context.Context, id string) error {
	tag, err := r.db.Exec(ctx, `UPDATE users SET deleted_at=clock_timestamp(), updated_at=clock_timestamp(), status='DEACTIVATED' WHERE id=$1 AND deleted_at IS NULL`, id)
	if err != nil {
		return mapError(err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// Compare the previous key so concurrent uploads cannot delete the winning photo.
func (r *UserRepository) UpdatePhoto(ctx context.Context, subject string, previous *string, photoURL, key string) (domain.User, error) {
	return scanUser(r.db.QueryRow(ctx, `UPDATE users SET profile_photo_url=$3, profile_photo_storage_key=$4, updated_at=clock_timestamp()
 WHERE keycloak_user_id=$1 AND profile_photo_storage_key IS NOT DISTINCT FROM $2::text
 AND deleted_at IS NULL AND status='ACTIVE' RETURNING `+userColumns, subject, previous, photoURL, key))
}

// Clear only the photo we deleted; a concurrent upload must remain intact.
func (r *UserRepository) ClearPhoto(ctx context.Context, subject, previous string) (domain.User, error) {
	return scanUser(r.db.QueryRow(ctx, `UPDATE users SET profile_photo_url=NULL,profile_photo_storage_key=NULL,updated_at=clock_timestamp()
 WHERE keycloak_user_id=$1 AND profile_photo_storage_key=$2
 AND deleted_at IS NULL AND status='ACTIVE' RETURNING `+userColumns, subject, previous))
}

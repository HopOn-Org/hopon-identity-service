package postgres

import (
	"context"
	"hopon-identity-service/internal/domain"
	"hopon-identity-service/internal/usecase/admin"
)

var _ admin.UserRepository = (*AdminUserRepository)(nil)

type AdminUserRepository struct{ db DBTX }

func NewAdminUserRepository(db DBTX) *AdminUserRepository { return &AdminUserRepository{db: db} }

func (r *AdminUserRepository) Create(ctx context.Context, u domain.User) error {
	_, err := NewUserRepository(r.db).Create(ctx, u)
	return err
}

// Update preserves an existing profile's email, phone, photo and other fields.
// It also links legacy Keycloak admins that have no application profile yet.
func (r *AdminUserRepository) Update(ctx context.Context, u domain.User) error {
	result, err := r.db.Exec(ctx, `INSERT INTO users (keycloak_user_id,first_name,last_name,email,status)
 VALUES ($1,$2,$3,$4,$5)
 ON CONFLICT (keycloak_user_id) DO UPDATE SET first_name=EXCLUDED.first_name,
 last_name=EXCLUDED.last_name,status=EXCLUDED.status,updated_at=clock_timestamp()
 WHERE users.deleted_at IS NULL`, u.KeycloakUserID, u.FirstName, u.LastName, u.Email, u.Status)
	if err != nil {
		return mapError(err)
	}
	if result.RowsAffected() != 1 {
		return domain.ErrNotFound
	}
	return nil
}

// DeleteProvisioned is used only to compensate creation of a new identity.
// Existing users are never deleted by the admin edit endpoint.
func (r *AdminUserRepository) DeleteProvisioned(ctx context.Context, keycloakID string) error {
	_, err := r.db.Exec(ctx, `DELETE FROM users WHERE keycloak_user_id=$1`, keycloakID)
	return mapError(err)
}

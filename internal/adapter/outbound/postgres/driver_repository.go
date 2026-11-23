package postgres

import (
	"context"
	"hopon-identity-service/internal/domain"
	port "hopon-identity-service/internal/usecase/driver"
)

var _ port.DriverRepository = (*DriverRepository)(nil)

type DriverRepository struct{ db DBTX }

// NewDriverRepository accepts a pgx pool, connection, or transaction.
func NewDriverRepository(db DBTX) *DriverRepository { return &DriverRepository{db: db} }

const driverColumns = `id::text, user_id::text, license_number, license_expiry, verification_status, reviewed_by::text, reviewed_at, rejection_reason, created_at, updated_at, submitted_at`

func scanDriver(row rowScanner) (domain.DriverProfile, error) {
	var value domain.DriverProfile
	err := row.Scan(&value.ID, &value.UserID, &value.LicenseNumber, &value.LicenseExpiry, &value.VerificationStatus, &value.ReviewedBy, &value.ReviewedAt, &value.RejectionReason, &value.CreatedAt, &value.UpdatedAt, &value.SubmittedAt)
	return value, mapError(err)
}

func (r *DriverRepository) Create(ctx context.Context, value domain.DriverProfile) (domain.DriverProfile, error) {
	return scanDriver(r.db.QueryRow(ctx, `INSERT INTO driver_profiles (user_id, license_number, license_expiry, verification_status, reviewed_by, reviewed_at, rejection_reason) VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING `+driverColumns, value.UserID, value.LicenseNumber, value.LicenseExpiry, value.VerificationStatus, value.ReviewedBy, value.ReviewedAt, value.RejectionReason))
}

func (r *DriverRepository) GetByID(ctx context.Context, id string) (domain.DriverProfile, error) {
	return scanDriver(r.db.QueryRow(ctx, `SELECT `+driverColumns+` FROM driver_profiles WHERE id=$1`, id))
}

func (r *DriverRepository) GetByUserID(ctx context.Context, value string) (domain.DriverProfile, error) {
	return scanDriver(r.db.QueryRow(ctx, `SELECT `+driverColumns+` FROM driver_profiles WHERE user_id=$1`, value))
}

func (r *DriverRepository) Update(ctx context.Context, value domain.DriverProfile) (domain.DriverProfile, error) {
	return scanDriver(r.db.QueryRow(ctx, `UPDATE driver_profiles SET license_number=$2, license_expiry=$3, verification_status=$4, reviewed_by=$5, reviewed_at=$6, rejection_reason=$7, updated_at=clock_timestamp() WHERE id=$1 RETURNING `+driverColumns, value.ID, value.LicenseNumber, value.LicenseExpiry, value.VerificationStatus, value.ReviewedBy, value.ReviewedAt, value.RejectionReason))
}

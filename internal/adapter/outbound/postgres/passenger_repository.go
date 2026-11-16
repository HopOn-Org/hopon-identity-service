package postgres

import (
	"context"
	"hopon-identity-service/internal/domain"
	port "hopon-identity-service/internal/usecase/passenger"
)

var _ port.PassengerRepository = (*PassengerRepository)(nil)

type PassengerRepository struct{ db DBTX }

// NewPassengerRepository accepts a pgx pool, connection, or transaction.
func NewPassengerRepository(db DBTX) *PassengerRepository { return &PassengerRepository{db: db} }

const passengerColumns = `id::text, user_id::text, status, created_at, updated_at`

func scanPassenger(row rowScanner) (domain.PassengerProfile, error) {
	var value domain.PassengerProfile
	err := row.Scan(&value.ID, &value.UserID, &value.Status, &value.CreatedAt, &value.UpdatedAt)
	return value, mapError(err)
}

func (r *PassengerRepository) Create(ctx context.Context, value domain.PassengerProfile) (domain.PassengerProfile, error) {
	return scanPassenger(r.db.QueryRow(ctx, `INSERT INTO passenger_profiles (user_id, status) VALUES ($1, $2) RETURNING `+passengerColumns, value.UserID, value.Status))
}

func (r *PassengerRepository) GetByID(ctx context.Context, id string) (domain.PassengerProfile, error) {
	return scanPassenger(r.db.QueryRow(ctx, `SELECT `+passengerColumns+` FROM passenger_profiles WHERE id=$1`, id))
}

func (r *PassengerRepository) GetByUserID(ctx context.Context, value string) (domain.PassengerProfile, error) {
	return scanPassenger(r.db.QueryRow(ctx, `SELECT `+passengerColumns+` FROM passenger_profiles WHERE user_id=$1`, value))
}

func (r *PassengerRepository) Update(ctx context.Context, value domain.PassengerProfile) (domain.PassengerProfile, error) {
	return scanPassenger(r.db.QueryRow(ctx, `UPDATE passenger_profiles SET status=$2, updated_at=clock_timestamp() WHERE id=$1 RETURNING `+passengerColumns, value.ID, value.Status))
}

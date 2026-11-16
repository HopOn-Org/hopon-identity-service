package postgres

import (
	"context"
	"hopon-identity-service/internal/usecase/passenger"
)

type RegistrationDB interface {
	DBTX
	Beginner
}

type PassengerRegistrationStore struct{
	db RegistrationDB
}

var _ passenger.RegistrationStore = (*PassengerRegistrationStore)(nil)

func NewPassengerRegistrationStore(db RegistrationDB) *PassengerRegistrationStore {
	return &PassengerRegistrationStore{db: db}
}

func (s *PassengerRegistrationStore) Reserve(ctx context.Context, phone string) (passenger.Provision, error) {
	var p passenger.Provision
	err := s.db.QueryRow(ctx, `INSERT INTO passenger_provisions (phone_number) VALUES ($1)
 ON CONFLICT (phone_number) DO UPDATE SET phone_number=EXCLUDED.phone_number RETURNING id::text, username`, phone).Scan(&p.ID, &p.Username)
	return p, mapError(err)
}

func (s *PassengerRegistrationStore) Within(ctx context.Context, id string, fn func(passenger.RegistrationRepositories) error) error {
	return WithTransaction(ctx, s.db, func(db DBTX) error {
		var locked string
		if err := db.QueryRow(ctx, `SELECT id::text FROM passenger_provisions WHERE id=$1 FOR UPDATE`, id).Scan(&locked); err != nil {
			return mapError(err)
		}
		return fn(passenger.RegistrationRepositories{Users: NewUserRepository(db), Passengers: NewPassengerRepository(db)})
	})
}

package postgres

import (
	"context"
	"hopon-identity-service/internal/domain"
	"hopon-identity-service/internal/usecase/driver"
	"hopon-identity-service/internal/usecase/passenger"
)

type DriverRegistrationStore struct{ db RegistrationDB }

func NewDriverRegistrationStore(db RegistrationDB) *DriverRegistrationStore {
	return &DriverRegistrationStore{db: db}
}
func (s *DriverRegistrationStore) FindUser(ctx context.Context, phone string) (domain.User, error) {
	return NewUserRepository(s.db).GetByVerifiedPhone(ctx, phone)
}
func (s *DriverRegistrationStore) Reserve(ctx context.Context, phone string) (passenger.Provision, error) {
	return NewPassengerRegistrationStore(s.db).Reserve(ctx, phone)
}
func (s *DriverRegistrationStore) Within(ctx context.Context, id string, fn func(driver.RegistrationRepositories) error) error {
	return WithTransaction(ctx, s.db, func(db DBTX) error {
		var locked string
		if err := db.QueryRow(ctx, `SELECT id::text FROM passenger_provisions WHERE id=$1 FOR UPDATE`, id).Scan(&locked); err != nil {
			return mapError(err)
		}
		return fn(driver.RegistrationRepositories{Users: NewUserRepository(db), Drivers: NewDriverRepository(db)})
	})
}

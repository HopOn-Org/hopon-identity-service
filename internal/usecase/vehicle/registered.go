package vehicle

import (
	"context"
	"hopon-identity-service/internal/domain"
)

type RegisteredDriver struct {
	ID        string `json:"id"`
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
}
type RegisteredVehicle struct {
	ID                 string                    `json:"id"`
	RegistrationNumber string                    `json:"registration_number"`
	VehicleTypeID      int                       `json:"vehicle_type_id"`
	VehicleType        string                    `json:"vehicle_type"`
	VehicleTypeName    string                    `json:"vehicle_type_name"`
	Make               string                    `json:"make"`
	Model              string                    `json:"model"`
	ManufactureYear    *int16                    `json:"manufacture_year"`
	Color              *string                   `json:"color"`
	VerificationStatus domain.VerificationStatus `json:"verification_status"`
	Driver             RegisteredDriver          `json:"driver"`
}
type RegisteredVehicleRepository interface {
	ListRegistered(context.Context, string, domain.VerificationStatus, int, int) ([]RegisteredVehicle, error)
}
type ListRegistered struct{ repository RegisteredVehicleRepository }

func NewListRegistered(repository RegisteredVehicleRepository) *ListRegistered {
	return &ListRegistered{repository}
}
func (s *ListRegistered) Execute(ctx context.Context, subject string, status domain.VerificationStatus, limit, offset int) ([]RegisteredVehicle, error) {
	if subject == "" {
		return nil, domain.ErrUnauthorized
	}
	if (status != "" && !status.IsValid()) || limit < 1 || limit > 100 || offset < 0 {
		return nil, domain.ErrInvalidInput
	}
	return s.repository.ListRegistered(ctx, subject, status, limit, offset)
}

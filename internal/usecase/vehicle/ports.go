package vehicle

import (
	"context"
	"hopon-identity-service/internal/domain"
)

type VehicleRepository interface {
	Create(context.Context, domain.Vehicle) (domain.Vehicle, error)
	GetByID(context.Context, string) (domain.Vehicle, error)
	Update(context.Context, domain.Vehicle) (domain.Vehicle, error)
	GetByRegistrationNumber(context.Context, string) (domain.Vehicle, error)
	ListByDriverID(context.Context, string, int, int) ([]domain.Vehicle, error)
}

type VehicleDocumentRepository interface {
	Create(context.Context, domain.VehicleDocument) (domain.VehicleDocument, error)
	GetByID(context.Context, string) (domain.VehicleDocument, error)
	Update(context.Context, domain.VehicleDocument) (domain.VehicleDocument, error)
	ListByVehicleID(context.Context, string, int, int) ([]domain.VehicleDocument, error)
}

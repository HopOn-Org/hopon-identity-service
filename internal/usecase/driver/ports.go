package driver

import (
	"context"
	"hopon-identity-service/internal/domain"
)

type DriverRepository interface {
	Create(context.Context, domain.DriverProfile) (domain.DriverProfile, error)
	GetByID(context.Context, string) (domain.DriverProfile, error)
	Update(context.Context, domain.DriverProfile) (domain.DriverProfile, error)
	GetByUserID(context.Context, string) (domain.DriverProfile, error)
}

type DriverDocumentRepository interface {
	Create(context.Context, domain.DriverDocument) (domain.DriverDocument, error)
	GetByID(context.Context, string) (domain.DriverDocument, error)
	Update(context.Context, domain.DriverDocument) (domain.DriverDocument, error)
	ListByDriverID(context.Context, string, int, int) ([]domain.DriverDocument, error)
}

package postgres

import (
	"context"
	"hopon-identity-service/internal/domain"
	port "hopon-identity-service/internal/usecase/vehicle"
)

var _ port.VehicleRepository = (*VehicleRepository)(nil)

type VehicleRepository struct{ db DBTX }

// NewVehicleRepository accepts a pgx pool, connection, or transaction.
func NewVehicleRepository(db DBTX) *VehicleRepository { return &VehicleRepository{db: db} }

const vehicleColumns = `id::text, driver_id::text, registration_number, (SELECT code FROM vehicles WHERE vehicles.id = driver_vehicle.vehicle_type_id), make, model, manufacture_year, color, verification_status, created_at, updated_at, reviewed_by::text, reviewed_at, rejection_reason`

func scanVehicle(row rowScanner) (domain.Vehicle, error) {
	var value domain.Vehicle
	err := row.Scan(&value.ID, &value.DriverID, &value.RegistrationNumber, &value.VehicleType, &value.Make, &value.Model, &value.ManufactureYear, &value.Color, &value.VerificationStatus, &value.CreatedAt, &value.UpdatedAt, &value.ReviewedBy, &value.ReviewedAt, &value.RejectionReason)
	return value, mapError(err)
}

func (r *VehicleRepository) Create(ctx context.Context, value domain.Vehicle) (domain.Vehicle, error) {
	return scanVehicle(r.db.QueryRow(ctx, `INSERT INTO driver_vehicle (driver_id, registration_number, vehicle_type_id, make, model, manufacture_year, color, verification_status) VALUES ($1, $2, (SELECT id FROM vehicles WHERE code=$3), $4, $5, $6, $7, $8) RETURNING `+vehicleColumns, value.DriverID, value.RegistrationNumber, value.VehicleType, value.Make, value.Model, value.ManufactureYear, value.Color, value.VerificationStatus))
}

func (r *VehicleRepository) GetByID(ctx context.Context, id string) (domain.Vehicle, error) {
	return scanVehicle(r.db.QueryRow(ctx, `SELECT `+vehicleColumns+` FROM driver_vehicle WHERE id=$1`, id))
}

func (r *VehicleRepository) GetByRegistrationNumber(ctx context.Context, value string) (domain.Vehicle, error) {
	return scanVehicle(r.db.QueryRow(ctx, `SELECT `+vehicleColumns+` FROM driver_vehicle WHERE registration_number=$1`, value))
}

func (r *VehicleRepository) Update(ctx context.Context, value domain.Vehicle) (domain.Vehicle, error) {
	return scanVehicle(r.db.QueryRow(ctx, `UPDATE driver_vehicle SET registration_number=$2, vehicle_type_id=(SELECT id FROM vehicles WHERE code=$3), make=$4, model=$5, manufacture_year=$6, color=$7, verification_status=$8, updated_at=clock_timestamp() WHERE id=$1 RETURNING `+vehicleColumns, value.ID, value.RegistrationNumber, value.VehicleType, value.Make, value.Model, value.ManufactureYear, value.Color, value.VerificationStatus))
}

func (r *VehicleRepository) ListByDriverID(ctx context.Context, id string, limit, offset int) ([]domain.Vehicle, error) {
	if limit < 1 || limit > 100 || offset < 0 {
		return nil, domain.ErrInvalidInput
	}
	rows, err := r.db.Query(ctx, `SELECT `+vehicleColumns+` FROM driver_vehicle WHERE driver_id=$1 ORDER BY created_at, id LIMIT $2 OFFSET $3`, id, limit, offset)
	if err != nil {
		return nil, mapError(err)
	}
	defer rows.Close()
	values := make([]domain.Vehicle, 0)
	for rows.Next() {
		value, err := scanVehicle(rows)
		if err != nil {
			return nil, err
		}
		values = append(values, value)
	}
	return values, mapError(rows.Err())
}

package postgres

import (
	"context"
	"hopon-identity-service/internal/domain"
	"hopon-identity-service/internal/usecase/vehicle"
)

var _ vehicle.RegisteredVehicleRepository = (*VehicleRepository)(nil)

func (r *VehicleRepository) ListRegistered(ctx context.Context, subject string, status domain.VerificationStatus, limit, offset int) ([]vehicle.RegisteredVehicle, error) {
	actor, err := NewUserRepository(r.db).GetByKeycloakID(ctx, subject)
	if err != nil {
		return nil, err
	}
	if !actor.IsActive() {
		return nil, domain.ErrAccountSuspended
	}
	rows, err := r.db.Query(ctx, `SELECT dv.id::text, dv.registration_number, t.id, t.code, t.name,
 dv.make, dv.model, dv.manufacture_year, dv.color, dv.verification_status,
 d.id::text, u.first_name, u.last_name
 FROM driver_vehicle dv
 JOIN vehicles t ON t.id=dv.vehicle_type_id
 JOIN driver_profiles d ON d.id=dv.driver_id
 JOIN users u ON u.id=d.user_id
 WHERE ($1='' OR dv.verification_status=$1)
 ORDER BY dv.created_at DESC, dv.id LIMIT $2 OFFSET $3`, status, limit, offset)
	if err != nil {
		return nil, mapError(err)
	}
	defer rows.Close()
	result := []vehicle.RegisteredVehicle{}
	for rows.Next() {
		var v vehicle.RegisteredVehicle
		if err := rows.Scan(&v.ID, &v.RegistrationNumber, &v.VehicleTypeID, &v.VehicleType, &v.VehicleTypeName, &v.Make, &v.Model, &v.ManufactureYear, &v.Color, &v.VerificationStatus, &v.Driver.ID, &v.Driver.FirstName, &v.Driver.LastName); err != nil {
			return nil, mapError(err)
		}
		result = append(result, v)
	}
	return result, mapError(rows.Err())
}

package postgres

import (
	"context"
	"hopon-identity-service/internal/domain"
	"hopon-identity-service/internal/usecase/driver"
	"reflect"
)

type DriverWorkflowStore struct{ db RegistrationDB }

func NewDriverWorkflowStore(db RegistrationDB) *DriverWorkflowStore {
	return &DriverWorkflowStore{db: db}
}

func loadDriverApplication(ctx context.Context, db DBTX, subject, id string, admin, lock bool) (driver.Application, string, error) {
	var a driver.Application
	actor := ""
	if subject != "" {
		account, err := NewUserRepository(db).GetByKeycloakID(ctx, subject)
		if err != nil {
			return a, actor, err
		}
		if !account.IsActive() {
			return a, actor, domain.ErrAccountSuspended
		}
		actor = account.ID
	}
	if !admin && actor == "" {
		return a, actor, domain.ErrUnauthorized
	}
	var err error
	if admin {
		a.Driver, err = NewDriverRepository(db).GetByID(ctx, id)
	} else {
		a.Driver, err = NewDriverRepository(db).GetByUserID(ctx, actor)
	}
	if err != nil {
		return a, actor, err
	}
	if lock {
		a.Driver, err = scanDriver(db.QueryRow(ctx, `SELECT `+driverColumns+` FROM driver_profiles WHERE id=$1 FOR UPDATE`, a.Driver.ID))
		if err != nil {
			return a, actor, err
		}
	}
	a.User, err = NewUserRepository(db).GetByID(ctx, a.Driver.UserID)
	if err != nil {
		return a, actor, err
	}
	a.Documents, err = NewDriverDocumentRepository(db).ListByDriverID(ctx, a.Driver.ID, 100, 0)
	if err != nil {
		return a, actor, err
	}
	vehicles, err := NewVehicleRepository(db).ListByDriverID(ctx, a.Driver.ID, 100, 0)
	if err != nil {
		return a, actor, err
	}
	a.Vehicles = make([]driver.VehicleApplication, 0, len(vehicles))
	for _, v := range vehicles {
		docs, err := NewVehicleDocumentRepository(db).ListByVehicleID(ctx, v.ID, 100, 0)
		if err != nil {
			return a, actor, err
		}
		a.Vehicles = append(a.Vehicles, driver.VehicleApplication{Vehicle: v, Documents: docs})
	}
	return a, actor, nil
}

func (s *DriverWorkflowStore) View(ctx context.Context, subject, id string, admin bool) (driver.Application, error) {
	var a driver.Application
	err := WithTransaction(ctx, s.db, func(db DBTX) error {
		if _, err := db.Exec(ctx, `SET TRANSACTION ISOLATION LEVEL REPEATABLE READ, READ ONLY`); err != nil {
			return mapError(err)
		}
		var err error
		a, _, err = loadDriverApplication(ctx, db, subject, id, admin, false)
		return err
	})
	return a, err
}

func (s *DriverWorkflowStore) Mutate(ctx context.Context, subject, id string, admin bool, fn func(*driver.Application, string) error) (driver.Application, error) {
	var a driver.Application
	if subject == "" {
		return a, domain.ErrUnauthorized
	}
	err := WithTransaction(ctx, s.db, func(db DBTX) error {
		var actor string
		var err error
		a, actor, err = loadDriverApplication(ctx, db, subject, id, admin, true)
		if err != nil {
			return err
		}
		// Preserve a deep copy to persist only changed rows and timestamps.
		before := a
		before.Documents = append([]domain.DriverDocument(nil), a.Documents...)
		before.Vehicles = append([]driver.VehicleApplication(nil), a.Vehicles...)
		for i := range before.Vehicles {
			before.Vehicles[i].Documents = append([]domain.VehicleDocument(nil), a.Vehicles[i].Documents...)
		}
		if err := fn(&a, actor); err != nil {
			return err
		}
		if !reflect.DeepEqual(a.Driver, before.Driver) {
			a.Driver, err = scanDriver(db.QueryRow(ctx, `UPDATE driver_profiles SET license_number=$2,license_expiry=$3,verification_status=$4,reviewed_by=$5,reviewed_at=$6,rejection_reason=$7,submitted_at=$8,updated_at=clock_timestamp() WHERE id=$1 RETURNING `+driverColumns, a.Driver.ID, a.Driver.LicenseNumber, a.Driver.LicenseExpiry, a.Driver.VerificationStatus, a.Driver.ReviewedBy, a.Driver.ReviewedAt, a.Driver.RejectionReason, a.Driver.SubmittedAt))
			if err != nil {
				return err
			}
		}
		oldDocs := map[string]domain.DriverDocument{}
		for _, d := range before.Documents {
			oldDocs[d.ID] = d
		}
		for i, d := range a.Documents {
			if old, ok := oldDocs[d.ID]; ok && reflect.DeepEqual(old, d) {
				continue
			}
			a.Documents[i], err = scanDriverDocument(db.QueryRow(ctx, `INSERT INTO driver_documents(id,driver_id,document_type,storage_key,verification_status,expires_at,reviewed_by,reviewed_at,rejection_reason) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)
 ON CONFLICT(id) DO UPDATE SET storage_key=EXCLUDED.storage_key,verification_status=EXCLUDED.verification_status,expires_at=EXCLUDED.expires_at,reviewed_by=EXCLUDED.reviewed_by,reviewed_at=EXCLUDED.reviewed_at,rejection_reason=EXCLUDED.rejection_reason,updated_at=clock_timestamp() RETURNING `+driverdocumentColumns, d.ID, a.Driver.ID, d.DocumentType, d.StorageKey, d.VerificationStatus, d.ExpiresAt, d.ReviewedBy, d.ReviewedAt, d.RejectionReason))
			if err != nil {
				return err
			}
		}
		oldVehicles := map[string]driver.VehicleApplication{}
		for _, v := range before.Vehicles {
			oldVehicles[v.Vehicle.ID] = v
		}
		for i, v := range a.Vehicles {
			old, found := oldVehicles[v.Vehicle.ID]
			if !found || !reflect.DeepEqual(old.Vehicle, v.Vehicle) {
				x := v.Vehicle
				a.Vehicles[i].Vehicle, err = scanVehicle(db.QueryRow(ctx, `INSERT INTO driver_vehicle(id,driver_id,registration_number,vehicle_type_id,make,model,manufacture_year,color,verification_status,reviewed_by,reviewed_at,rejection_reason) VALUES($1,$2,$3,(SELECT id FROM vehicles WHERE code=$4),$5,$6,$7,$8,$9,$10,$11,$12)
 ON CONFLICT(id) DO UPDATE SET registration_number=EXCLUDED.registration_number,vehicle_type_id=EXCLUDED.vehicle_type_id,make=EXCLUDED.make,model=EXCLUDED.model,manufacture_year=EXCLUDED.manufacture_year,color=EXCLUDED.color,verification_status=EXCLUDED.verification_status,reviewed_by=EXCLUDED.reviewed_by,reviewed_at=EXCLUDED.reviewed_at,rejection_reason=EXCLUDED.rejection_reason,updated_at=clock_timestamp() RETURNING `+vehicleColumns, x.ID, a.Driver.ID, x.RegistrationNumber, x.VehicleType, x.Make, x.Model, x.ManufactureYear, x.Color, x.VerificationStatus, x.ReviewedBy, x.ReviewedAt, x.RejectionReason))
				if err != nil {
					return err
				}
			}
			oldVehicleDocs := map[string]domain.VehicleDocument{}
			for _, d := range old.Documents {
				oldVehicleDocs[d.ID] = d
			}
			for j, d := range v.Documents {
				if old, ok := oldVehicleDocs[d.ID]; ok && reflect.DeepEqual(old, d) {
					continue
				}
				a.Vehicles[i].Documents[j], err = scanVehicleDocument(db.QueryRow(ctx, `INSERT INTO vehicle_documents(id,vehicle_id,document_type,storage_key,verification_status,expires_at,reviewed_by,reviewed_at,rejection_reason) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)
 ON CONFLICT(id) DO UPDATE SET storage_key=EXCLUDED.storage_key,verification_status=EXCLUDED.verification_status,expires_at=EXCLUDED.expires_at,reviewed_by=EXCLUDED.reviewed_by,reviewed_at=EXCLUDED.reviewed_at,rejection_reason=EXCLUDED.rejection_reason,updated_at=clock_timestamp() RETURNING `+vehicledocumentColumns, d.ID, v.Vehicle.ID, d.DocumentType, d.StorageKey, d.VerificationStatus, d.ExpiresAt, d.ReviewedBy, d.ReviewedAt, d.RejectionReason))
				if err != nil {
					return err
				}
			}
		}
		for _, event := range a.Events {
			event.ActorUserID = &actor
			event.TargetUserID = &a.User.ID
			if _, err := NewAuditLogRepository(db).Create(ctx, event); err != nil {
				return err
			}
		}
		return nil
	})
	return a, err
}

func (s *DriverWorkflowStore) List(ctx context.Context, subject string, status domain.VerificationStatus, limit, offset int) ([]driver.ListedDriver, error) {
	actor, err := NewUserRepository(s.db).GetByKeycloakID(ctx, subject)
	if err != nil {
		return nil, err
	}
	if !actor.IsActive() {
		return nil, domain.ErrAccountSuspended
	}
	rows, err := s.db.Query(ctx, `SELECT d.id::text, d.user_id::text, d.license_number, d.license_expiry, d.verification_status, d.reviewed_by::text, d.reviewed_at, d.rejection_reason, d.created_at, d.updated_at, d.submitted_at, u.first_name, u.last_name FROM driver_profiles d JOIN users u ON u.id=d.user_id WHERE ($1='' OR d.verification_status=$1) AND ($1<>'PENDING' OR d.submitted_at IS NOT NULL) ORDER BY d.submitted_at,d.id LIMIT $2 OFFSET $3`, status, limit, offset)
	if err != nil {
		return nil, mapError(err)
	}
	defer rows.Close()
	result := []driver.ListedDriver{}
	for rows.Next() {
		var v driver.ListedDriver
		err := rows.Scan(&v.ID, &v.UserID, &v.LicenseNumber, &v.LicenseExpiry, &v.VerificationStatus, &v.ReviewedBy, &v.ReviewedAt, &v.RejectionReason, &v.CreatedAt, &v.UpdatedAt, &v.SubmittedAt, &v.FirstName, &v.LastName)
		if err != nil {
			return nil, mapError(err)
		}
		result = append(result, v)
	}
	return result, mapError(rows.Err())
}

package postgres

import (
	"context"
	"hopon-identity-service/internal/domain"
	port "hopon-identity-service/internal/usecase/vehicle"
)

var _ port.VehicleDocumentRepository = (*VehicleDocumentRepository)(nil)

type VehicleDocumentRepository struct{ db DBTX }

// NewVehicleDocumentRepository accepts a pgx pool, connection, or transaction.
func NewVehicleDocumentRepository(db DBTX) *VehicleDocumentRepository {
	return &VehicleDocumentRepository{db: db}
}

const vehicledocumentColumns = `id::text, vehicle_id::text, document_type, storage_key, verification_status, expires_at, reviewed_by::text, reviewed_at, created_at, updated_at, rejection_reason`

func scanVehicleDocument(row rowScanner) (domain.VehicleDocument, error) {
	var value domain.VehicleDocument
	err := row.Scan(&value.ID, &value.VehicleID, &value.DocumentType, &value.StorageKey, &value.VerificationStatus, &value.ExpiresAt, &value.ReviewedBy, &value.ReviewedAt, &value.CreatedAt, &value.UpdatedAt, &value.RejectionReason)
	return value, mapError(err)
}

func (r *VehicleDocumentRepository) Create(ctx context.Context, value domain.VehicleDocument) (domain.VehicleDocument, error) {
	return scanVehicleDocument(r.db.QueryRow(ctx, `INSERT INTO vehicle_documents (vehicle_id, document_type, storage_key, verification_status, expires_at, reviewed_by, reviewed_at) VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING `+vehicledocumentColumns, value.VehicleID, value.DocumentType, value.StorageKey, value.VerificationStatus, value.ExpiresAt, value.ReviewedBy, value.ReviewedAt))
}

func (r *VehicleDocumentRepository) GetByID(ctx context.Context, id string) (domain.VehicleDocument, error) {
	return scanVehicleDocument(r.db.QueryRow(ctx, `SELECT `+vehicledocumentColumns+` FROM vehicle_documents WHERE id=$1`, id))
}

func (r *VehicleDocumentRepository) Update(ctx context.Context, value domain.VehicleDocument) (domain.VehicleDocument, error) {
	return scanVehicleDocument(r.db.QueryRow(ctx, `UPDATE vehicle_documents SET verification_status=$2, expires_at=$3, reviewed_by=$4, reviewed_at=$5, updated_at=clock_timestamp() WHERE id=$1 RETURNING `+vehicledocumentColumns, value.ID, value.VerificationStatus, value.ExpiresAt, value.ReviewedBy, value.ReviewedAt))
}

func (r *VehicleDocumentRepository) ListByVehicleID(ctx context.Context, id string, limit, offset int) ([]domain.VehicleDocument, error) {
	if limit < 1 || limit > 100 || offset < 0 {
		return nil, domain.ErrInvalidInput
	}
	rows, err := r.db.Query(ctx, `SELECT `+vehicledocumentColumns+` FROM vehicle_documents WHERE vehicle_id=$1 ORDER BY created_at, id LIMIT $2 OFFSET $3`, id, limit, offset)
	if err != nil {
		return nil, mapError(err)
	}
	defer rows.Close()
	values := make([]domain.VehicleDocument, 0)
	for rows.Next() {
		value, err := scanVehicleDocument(rows)
		if err != nil {
			return nil, err
		}
		values = append(values, value)
	}
	return values, mapError(rows.Err())
}

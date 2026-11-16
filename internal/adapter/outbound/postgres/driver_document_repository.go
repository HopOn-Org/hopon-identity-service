package postgres

import (
	"context"
	"hopon-identity-service/internal/domain"
	port "hopon-identity-service/internal/usecase/driver"
)

var _ port.DriverDocumentRepository = (*DriverDocumentRepository)(nil)

type DriverDocumentRepository struct{ db DBTX }

// NewDriverDocumentRepository accepts a pgx pool, connection, or transaction.
func NewDriverDocumentRepository(db DBTX) *DriverDocumentRepository {
	return &DriverDocumentRepository{db: db}
}

const driverdocumentColumns = `id::text, driver_id::text, document_type, storage_key, verification_status, expires_at, reviewed_by::text, reviewed_at, rejection_reason, created_at, updated_at`

func scanDriverDocument(row rowScanner) (domain.DriverDocument, error) {
	var value domain.DriverDocument
	err := row.Scan(&value.ID, &value.DriverID, &value.DocumentType, &value.StorageKey, &value.VerificationStatus, &value.ExpiresAt, &value.ReviewedBy, &value.ReviewedAt, &value.RejectionReason, &value.CreatedAt, &value.UpdatedAt)
	return value, mapError(err)
}

func (r *DriverDocumentRepository) Create(ctx context.Context, value domain.DriverDocument) (domain.DriverDocument, error) {
	return scanDriverDocument(r.db.QueryRow(ctx, `INSERT INTO driver_documents (driver_id, document_type, storage_key, verification_status, expires_at, reviewed_by, reviewed_at, rejection_reason) VALUES ($1, $2, $3, $4, $5, $6, $7, $8) RETURNING `+driverdocumentColumns, value.DriverID, value.DocumentType, value.StorageKey, value.VerificationStatus, value.ExpiresAt, value.ReviewedBy, value.ReviewedAt, value.RejectionReason))
}

func (r *DriverDocumentRepository) GetByID(ctx context.Context, id string) (domain.DriverDocument, error) {
	return scanDriverDocument(r.db.QueryRow(ctx, `SELECT `+driverdocumentColumns+` FROM driver_documents WHERE id=$1`, id))
}

func (r *DriverDocumentRepository) Update(ctx context.Context, value domain.DriverDocument) (domain.DriverDocument, error) {
	return scanDriverDocument(r.db.QueryRow(ctx, `UPDATE driver_documents SET verification_status=$2, expires_at=$3, reviewed_by=$4, reviewed_at=$5, rejection_reason=$6, updated_at=clock_timestamp() WHERE id=$1 RETURNING `+driverdocumentColumns, value.ID, value.VerificationStatus, value.ExpiresAt, value.ReviewedBy, value.ReviewedAt, value.RejectionReason))
}

func (r *DriverDocumentRepository) ListByDriverID(ctx context.Context, id string, limit, offset int) ([]domain.DriverDocument, error) {
	if limit < 1 || limit > 100 || offset < 0 {
		return nil, domain.ErrInvalidInput
	}
	rows, err := r.db.Query(ctx, `SELECT `+driverdocumentColumns+` FROM driver_documents WHERE driver_id=$1 ORDER BY created_at, id LIMIT $2 OFFSET $3`, id, limit, offset)
	if err != nil {
		return nil, mapError(err)
	}
	defer rows.Close()
	values := make([]domain.DriverDocument, 0)
	for rows.Next() {
		value, err := scanDriverDocument(rows)
		if err != nil {
			return nil, err
		}
		values = append(values, value)
	}
	return values, mapError(rows.Err())
}

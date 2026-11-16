package postgres

import (
	"context"
	"hopon-identity-service/internal/domain"
	port "hopon-identity-service/internal/usecase/user"
)

var _ port.AuditLogRepository = (*AuditLogRepository)(nil)

type AuditLogRepository struct{ db DBTX }

// NewAuditLogRepository accepts a pgx pool, connection, or transaction.
func NewAuditLogRepository(db DBTX) *AuditLogRepository { return &AuditLogRepository{db: db} }

const auditlogColumns = `id::text, actor_user_id::text, target_user_id::text, entity_type, entity_id::text, action, old_values, new_values, reason, created_at`

func scanAuditLog(row rowScanner) (domain.IdentityAuditLog, error) {
	var value domain.IdentityAuditLog
	err := row.Scan(&value.ID, &value.ActorUserID, &value.TargetUserID, &value.EntityType, &value.EntityID, &value.Action, &value.OldValues, &value.NewValues, &value.Reason, &value.CreatedAt)
	return value, mapError(err)
}

func (r *AuditLogRepository) Create(ctx context.Context, value domain.IdentityAuditLog) (domain.IdentityAuditLog, error) {
	return scanAuditLog(r.db.QueryRow(ctx, `INSERT INTO identity_audit_logs (actor_user_id, target_user_id, entity_type, entity_id, action, old_values, new_values, reason) VALUES ($1, $2, $3, $4, $5, $6, $7, $8) RETURNING `+auditlogColumns, value.ActorUserID, value.TargetUserID, value.EntityType, value.EntityID, value.Action, value.OldValues, value.NewValues, value.Reason))
}

func (r *AuditLogRepository) GetByID(ctx context.Context, id string) (domain.IdentityAuditLog, error) {
	return scanAuditLog(r.db.QueryRow(ctx, `SELECT `+auditlogColumns+` FROM identity_audit_logs WHERE id=$1`, id))
}

func (r *AuditLogRepository) ListByTargetUserID(ctx context.Context, id string, limit, offset int) ([]domain.IdentityAuditLog, error) {
	if limit < 1 || limit > 100 || offset < 0 {
		return nil, domain.ErrInvalidInput
	}
	rows, err := r.db.Query(ctx, `SELECT `+auditlogColumns+` FROM identity_audit_logs WHERE target_user_id=$1 ORDER BY created_at, id LIMIT $2 OFFSET $3`, id, limit, offset)
	if err != nil {
		return nil, mapError(err)
	}
	defer rows.Close()
	values := make([]domain.IdentityAuditLog, 0)
	for rows.Next() {
		value, err := scanAuditLog(rows)
		if err != nil {
			return nil, err
		}
		values = append(values, value)
	}
	return values, mapError(rows.Err())
}

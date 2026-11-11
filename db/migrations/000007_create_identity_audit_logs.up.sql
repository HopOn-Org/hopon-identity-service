CREATE TABLE identity_audit_logs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    actor_user_id UUID REFERENCES users (id),
    target_user_id UUID REFERENCES users (id),
    entity_type VARCHAR(50) NOT NULL,
    entity_id UUID,
    action VARCHAR(100) NOT NULL,
    old_values JSONB,
    new_values JSONB,
    reason TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

COMMENT ON TABLE identity_audit_logs IS
    'Append-only audit records. Redact values before insertion; never record OTPs, credentials or sensitive document contents. Grant access only to authorized roles.';

CREATE INDEX identity_audit_logs_actor_user_id_idx ON identity_audit_logs (actor_user_id);
CREATE INDEX identity_audit_logs_target_user_id_idx ON identity_audit_logs (target_user_id);
CREATE INDEX identity_audit_logs_entity_idx ON identity_audit_logs (entity_type, entity_id);
CREATE INDEX identity_audit_logs_created_at_idx ON identity_audit_logs (created_at);

CREATE FUNCTION prevent_identity_audit_log_mutation()
RETURNS TRIGGER
LANGUAGE plpgsql
AS $$
BEGIN
    RAISE EXCEPTION 'identity_audit_logs is append-only';
END;
$$;

CREATE TRIGGER identity_audit_logs_append_only
    BEFORE UPDATE OR DELETE OR TRUNCATE ON identity_audit_logs
    FOR EACH STATEMENT EXECUTE FUNCTION prevent_identity_audit_log_mutation();

REVOKE ALL ON TABLE identity_audit_logs FROM PUBLIC;

CREATE TABLE driver_documents (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    driver_id UUID NOT NULL REFERENCES driver_profiles (id),
    document_type VARCHAR(50) NOT NULL,
    storage_key TEXT NOT NULL,
    verification_status VARCHAR(20) NOT NULL
        CHECK (verification_status IN ('PENDING', 'APPROVED', 'REJECTED', 'SUSPENDED', 'EXPIRED')),
    expires_at DATE,
    reviewed_by UUID REFERENCES users (id),
    reviewed_at TIMESTAMPTZ,
    rejection_reason TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX driver_documents_driver_id_idx ON driver_documents (driver_id);
CREATE INDEX driver_documents_reviewed_by_idx ON driver_documents (reviewed_by);

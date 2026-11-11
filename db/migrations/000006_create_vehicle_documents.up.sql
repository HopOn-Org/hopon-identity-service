CREATE TABLE vehicle_documents (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    vehicle_id UUID NOT NULL REFERENCES vehicles (id),
    document_type VARCHAR(50) NOT NULL,
    storage_key TEXT NOT NULL,
    verification_status VARCHAR(20) NOT NULL
        CHECK (verification_status IN ('PENDING', 'APPROVED', 'REJECTED', 'SUSPENDED', 'EXPIRED')),
    expires_at DATE,
    reviewed_by UUID REFERENCES users (id),
    reviewed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX vehicle_documents_vehicle_id_idx ON vehicle_documents (vehicle_id);
CREATE INDEX vehicle_documents_reviewed_by_idx ON vehicle_documents (reviewed_by);

CREATE TABLE auth_registration_proofs (
    proof_hash BYTEA PRIMARY KEY CHECK (octet_length(proof_hash) = 32),
    otp_session_id UUID NOT NULL UNIQUE REFERENCES user_phone_verifications (id),
    phone_number VARCHAR(16) NOT NULL CHECK (phone_number ~ '^\+[1-9][0-9]{1,14}$'),
    client_id TEXT NOT NULL CHECK (client_id = 'hopon-passenger-app'),
    verified_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    expires_at TIMESTAMPTZ NOT NULL,
    consumed_at TIMESTAMPTZ,
    CONSTRAINT auth_proof_valid_expiry CHECK (expires_at > created_at)
);

CREATE INDEX idx_auth_registration_proofs_expires_at ON auth_registration_proofs (expires_at);

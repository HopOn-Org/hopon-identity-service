ALTER TABLE auth_registration_proofs
    ADD COLUMN claim_token TEXT,
    ADD COLUMN claim_expires_at TIMESTAMPTZ,
    ADD CONSTRAINT auth_proof_claim_pair CHECK (
        (claim_token IS NULL) = (claim_expires_at IS NULL)
    );

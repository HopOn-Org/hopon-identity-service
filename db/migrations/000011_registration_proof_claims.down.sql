ALTER TABLE auth_registration_proofs
    DROP CONSTRAINT auth_proof_claim_pair,
    DROP COLUMN claim_expires_at,
    DROP COLUMN claim_token;

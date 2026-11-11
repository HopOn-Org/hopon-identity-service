CREATE TABLE user_phone_verifications (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID REFERENCES users (id),
    phone_number VARCHAR(16) NOT NULL
        CHECK (phone_number ~ '^\+[1-9][0-9]{1,14}$'),
    purpose VARCHAR(30) NOT NULL
        CHECK (purpose IN ('REGISTRATION', 'PHONE_CHANGE', 'PHONE_VERIFICATION')),
    otp_verifier TEXT NOT NULL,
    attempt_count SMALLINT NOT NULL DEFAULT 0,
    max_attempts SMALLINT NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    consumed_at TIMESTAMPTZ,
    verified_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT user_phone_verifications_attempt_limits
        CHECK (max_attempts > 0 AND attempt_count BETWEEN 0 AND max_attempts)
);

COMMENT ON COLUMN user_phone_verifications.otp_verifier IS
    'Server-secret HMAC verifier only; never store plaintext OTPs.';

CREATE INDEX user_phone_verifications_user_id_idx ON user_phone_verifications (user_id);
CREATE INDEX user_phone_verifications_active_phone_idx
    ON user_phone_verifications (phone_number, purpose, created_at DESC)
    WHERE consumed_at IS NULL;
CREATE INDEX user_phone_verifications_expires_at_idx ON user_phone_verifications (expires_at);

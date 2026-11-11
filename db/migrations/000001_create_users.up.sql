CREATE TABLE users (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    keycloak_user_id UUID NOT NULL UNIQUE,
    phone_number VARCHAR(16),
    phone_verified_at TIMESTAMPTZ,
    first_name VARCHAR(100),
    last_name VARCHAR(100),
    email VARCHAR(254),
    status VARCHAR(20) NOT NULL
        CHECK (status IN ('ACTIVE', 'SUSPENDED', 'DEACTIVATED')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at TIMESTAMPTZ,
    CONSTRAINT users_phone_number_e164
        CHECK (phone_number IS NULL OR phone_number ~ '^\+[1-9][0-9]{1,14}$'),
    CONSTRAINT users_phone_verification_requires_number
        CHECK (phone_verified_at IS NULL OR phone_number IS NOT NULL),
    CONSTRAINT users_email_normalized
        CHECK (email IS NULL OR (email = lower(email) AND email = btrim(email)))
);

CREATE UNIQUE INDEX users_verified_phone_number_unique
    ON users (phone_number)
    WHERE phone_verified_at IS NOT NULL AND deleted_at IS NULL;

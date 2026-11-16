-- Durable opaque identity usernames survive retries, process restarts and
-- uncertain Keycloak responses. This is separate from the atomic profile write.
CREATE TABLE passenger_provisions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    phone_number VARCHAR(16) NOT NULL UNIQUE
        CHECK (phone_number ~ '^\+[1-9][0-9]{1,14}$'),
    username VARCHAR(64) NOT NULL UNIQUE
        DEFAULT ('hopon_' || replace(gen_random_uuid()::text, '-', '')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

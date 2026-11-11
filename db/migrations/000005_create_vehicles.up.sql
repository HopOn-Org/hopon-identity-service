CREATE TABLE vehicles (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    driver_id UUID NOT NULL REFERENCES driver_profiles (id),
    registration_number VARCHAR(30) NOT NULL UNIQUE,
    vehicle_type VARCHAR(30) NOT NULL
        CHECK (vehicle_type IN ('CAR', 'TUK_TUK', 'MOTORBIKE', 'VAN')),
    make VARCHAR(100) NOT NULL,
    model VARCHAR(100) NOT NULL,
    manufacture_year SMALLINT,
    color VARCHAR(50),
    verification_status VARCHAR(20) NOT NULL
        CHECK (verification_status IN ('PENDING', 'APPROVED', 'REJECTED', 'SUSPENDED', 'EXPIRED')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT vehicles_registration_number_normalized
        CHECK (registration_number <> '' AND registration_number =
            upper(regexp_replace(registration_number, '[[:space:]-]+', '', 'g')))
);

COMMENT ON COLUMN vehicles.registration_number IS
    'Canonical uppercase registration number without whitespace or hyphens.';

CREATE INDEX vehicles_driver_id_idx ON vehicles (driver_id);
